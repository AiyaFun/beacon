#!/usr/bin/env bash
# 零中断部署切换（纯 Go 后端架构）。
#
# 配合 upstream beacon_go 或系统反代：
#   部署时把新版本先起在 go_b(:3072)，等它健康了再重建主实例 go(:3071)。
#   新实例健康检查不通过 → 直接中止，3071 上的线上实例不受影响。
#
# 用法（服务器工程根目录）：bash scripts/deploy-swap.sh
set -u

export BEACON_GO_BIND="${BEACON_GO_BIND:-127.0.0.1}"
PROBE_HOST="$BEACON_GO_BIND"
if [ "$PROBE_HOST" = "0.0.0.0" ]; then
  PROBE_HOST="127.0.0.1"
fi
export BEACON_GO_HOST_PORT="${BEACON_GO_HOST_PORT:-3071}"     # 主实例（go）
PORT_A="$BEACON_GO_HOST_PORT"
export BEACON_GO_HOST_PORT_B="${BEACON_GO_HOST_PORT_B:-3072}" # 临时实例（go_b）
PORT_B="$BEACON_GO_HOST_PORT_B"
READY_TIMEOUT="${BEACON_READY_TIMEOUT:-90}"

say()  { printf '%s\n' "$*"; }
die()  { printf '⛔ 部署中止：%s\n' "$*"; exit 1; }

cd "$(dirname "$0")/.." || die "进不了工程根目录"

# 等某个端口上的实例变健康。/api/health 或 /healthz 只在 DB 连通时回 200。
wait_ready() {
  local port="$1" name="$2" waited=0
  while [ "$waited" -lt "$READY_TIMEOUT" ]; do
    if curl -sf -o /dev/null --max-time 3 "http://${PROBE_HOST}:${port}/healthz"; then
      say "✅ ${name}(:${port}) 已就绪（等待 ${waited}s）"
      return 0
    fi
    sleep 2; waited=$((waited + 2))
  done
  return 1
}

cleanup_b() {
  docker compose --profile bluegreen rm -sf go_b >/dev/null 2>&1 || true
}

say "―― 1/5 构建 Go 后端镜像"
docker compose build go || die "镜像构建失败，线上仍是旧版本，未受任何影响。"

say "―― 2/5 用新镜像拉起临时实例 go_b(:${PORT_B})"
cleanup_b
docker compose --profile bluegreen up -d go_b || { cleanup_b; die "go_b 启动失败，线上未受影响。"; }

say "―― 3/5 健康检查临时实例（不通过就中止，绝不动线上）"
if ! wait_ready "$PORT_B" "go_b"; then
  say "新版本 ${READY_TIMEOUT}s 内没能就绪，最后 20 行日志："
  docker compose --profile bluegreen logs go_b --tail 20 2>&1 | tail -20
  cleanup_b
  die "新版本起不来。线上仍是旧版本，用户无感知。修好再来。"
fi

say "―― 4/5 重建主实例 go(:${PORT_A})"
if ! docker compose up -d --no-deps go; then
  cleanup_b
  die "主实例重建失败。检查 docker compose logs go。"
fi
if ! wait_ready "$PORT_A" "go"; then
  say "主实例没能就绪，最后 20 行日志："
  docker compose logs go --tail 20 2>&1 | tail -20
  say "⚠️ 临时实例 go_b 保持运行，可作兜底。"
  say "⚠️ 修复 go 后手动收尾：docker compose --profile bluegreen rm -sf go_b"
  die "主实例不健康，已保留兜底实例，未造成停服。"
fi

say "―― 5/5 撤下临时实例，重启后台 Worker"
cleanup_b
docker compose up -d --no-deps go-worker || say "⚠️ go-worker 重启失败（不影响主站，单独查 docker compose logs go-worker）"

say ""
say "✅ 零中断部署完成：稳态回到「只有 go(:${PORT_A}) 与 go-worker 在跑」"
docker compose ps --format 'table {{.Name}}\t{{.Status}}'
