#!/usr/bin/env bash
# 烽火台一键生产部署脚本（Astro 静态前端 + 纯 Go 后端架构）
# 用法：
#   bash scripts/deploy.sh           # 全量部署（构建前端 + 同步静态文件 + 同步 Go 后端 + 重建容器 + 线上探活）
#   bash scripts/deploy.sh --web     # 仅部署前端（构建并同步 web/dist）
#   bash scripts/deploy.sh --go      # 仅部署后端（同步 backend-go 并重建 go 容器）
#   bash scripts/deploy.sh --check   # 仅检查公网健康与探活

set -euo pipefail

BUILD_HOST="${BEACON_DEPLOY_HOST:-43.142.154.151}"   # yc-sh-w1 (Docker 镜像构建机)
WEB_HOST="${BEACON_WEB_HOST:-124.223.140.31}"        # yc-sh-cp2 (OpenResty 入口 + 静态站)
K3S_HOST="${BEACON_K3S_HOST:-150.158.149.241}"       # yc-sh-cp1 (k3s beacon-go / beacon-worker 固定出口 IP)
SERVER_USER="${BEACON_DEPLOY_USER:-root}"
SSH_KEY="${BEACON_SSH_KEY:-$HOME/.ssh/id_ed25519_tencent_deploy}"
REMOTE_PATH="/var/www/beacon"
REMOTE_WEB_PATH="/var/lib/iyunci/edge/var-www/beacon-web"
DOMAIN="https://beacon.iyunci.cn"

SSH_CMD="ssh"
if [ -f "$SSH_KEY" ]; then
  SSH_CMD="ssh -i $SSH_KEY"
fi

say()  { printf '\033[1;34m[Deploy]\033[0m %s\n' "$*"; }
ok()   { printf '\033[1;32m[Success]\033[0m %s\n' "$*"; }
die()  { printf '\033[1;31m[Error]\033[0m %s\n' "$*"; exit 1; }

MODE="${1:-all}"

cd "$(dirname "$0")/.." || die "无法进入项目根目录"

# ── 仅探活检查 ──────────────────────────────────────────────
if [ "$MODE" = "--check" ]; then
  say "探活公网服务..."
  curl -fsS "$DOMAIN/healthz" || die "探活失败"
  ok "公网服务健康正常"
  exit 0
fi

# ── 前端构建与部署 ──────────────────────────────────────────
if [ "$MODE" = "all" ] || [ "$MODE" = "--web" ]; then
  say "1. 检查前端入口机连通性 ($SERVER_USER@$WEB_HOST)..."
  $SSH_CMD -o ConnectTimeout=5 -o BatchMode=yes "$SERVER_USER@$WEB_HOST" "echo 'SSH connected'" >/dev/null || die "无法连接前端入口机 $WEB_HOST"

  say "2. 本地构建 Astro + React 19 静态前端..."
  npm --prefix web run build || die "前端构建失败"

  say "3. 同步前端静态资源到入口机 $WEB_HOST:$REMOTE_WEB_PATH..."
  $SSH_CMD "$SERVER_USER@$WEB_HOST" "mkdir -p $REMOTE_WEB_PATH"
  rsync -avz --delete \
    --exclude 'downloads/*.dmg' \
    --exclude 'downloads/*.exe' \
    --exclude 'downloads/*.tar.gz' \
    --exclude 'downloads/*.zip' \
    -e "$SSH_CMD" web/dist/ "$SERVER_USER@$WEB_HOST:$REMOTE_WEB_PATH/"

  say "3.1 同步浏览器采集助手插件离线包..."
  $SSH_CMD "$SERVER_USER@$WEB_HOST" "mkdir -p $REMOTE_WEB_PATH/downloads"
  if [ -f web/public/downloads/beacon-collector-latest.zip ]; then
    rsync -avz -e "$SSH_CMD" web/public/downloads/beacon-collector* "$SERVER_USER@$WEB_HOST:$REMOTE_WEB_PATH/downloads/"
  fi
  $SSH_CMD "$SERVER_USER@$WEB_HOST" "
    if id www-data >/dev/null 2>&1; then chown -R www-data:www-data $REMOTE_WEB_PATH
    elif id www >/dev/null 2>&1; then chown -R www:www $REMOTE_WEB_PATH
    elif id nginx >/dev/null 2>&1; then chown -R nginx:nginx $REMOTE_WEB_PATH
    fi
    chmod -R 755 $REMOTE_WEB_PATH
  "
  ok "前端部署完成 ($WEB_HOST)"
fi

# ── 后端代码同步、镜像构建与 k3s 滚动更新 ────────────────────
if [ "$MODE" = "all" ] || [ "$MODE" = "--go" ]; then
  say "4. 检查构建机 ($BUILD_HOST) 与 k3s 生产机 ($K3S_HOST) 连通性..."
  $SSH_CMD -o ConnectTimeout=5 -o BatchMode=yes "$SERVER_USER@$BUILD_HOST" "echo ok" >/dev/null || die "无法连接构建机 $BUILD_HOST"
  $SSH_CMD -o ConnectTimeout=5 -o BatchMode=yes "$SERVER_USER@$K3S_HOST" "echo ok" >/dev/null || die "无法连接 k3s 生产机 $K3S_HOST"

  say "4.1 同步 Go 后端源码与构建上下文资产到构建机 $BUILD_HOST:$REMOTE_PATH..."
  rsync -avz --delete \
    --exclude '.DS_Store' \
    --exclude '/worker' \
    --exclude '/beacon-*' \
    --exclude '*.test' \
    -e "$SSH_CMD" \
    backend-go/ "$SERVER_USER@$BUILD_HOST:$REMOTE_PATH/backend-go/"

  # backend-go/Dockerfile 构建上下文需要 extension/content、extension/tools 与 downloads.manifest.json
  $SSH_CMD "$SERVER_USER@$BUILD_HOST" "mkdir -p $REMOTE_PATH/extension/content $REMOTE_PATH/extension/tools $REMOTE_PATH/public/downloads"
  rsync -avz --delete -e "$SSH_CMD" extension/content/ "$SERVER_USER@$BUILD_HOST:$REMOTE_PATH/extension/content/"
  rsync -avz --delete -e "$SSH_CMD" extension/tools/ "$SERVER_USER@$BUILD_HOST:$REMOTE_PATH/extension/tools/"
  if [ -f public/downloads/downloads.manifest.json ]; then
    rsync -avz -e "$SSH_CMD" public/downloads/downloads.manifest.json "$SERVER_USER@$BUILD_HOST:$REMOTE_PATH/public/downloads/"
  fi

  say "5. 同步编排与部署配置文件..."
  rsync -avz -e "$SSH_CMD" docker-compose.yml "$SERVER_USER@$BUILD_HOST:$REMOTE_PATH/"
  rsync -avz --exclude 'private' --exclude 'certs' --exclude 'acme-webroot' -e "$SSH_CMD" deploy/ "$SERVER_USER@$BUILD_HOST:$REMOTE_PATH/deploy/"

  IMAGE_TAG="${BEACON_IMAGE_TAG:-$(date +%Y%m%d-%H%M%S)}"
  say "6. 构建镜像 beacon-go:$IMAGE_TAG 并导入 k3s 节点 ($K3S_HOST)..."
  $SSH_CMD "$SERVER_USER@$BUILD_HOST" "
    cd $REMOTE_PATH
    docker compose build go
    docker tag beacon-go:latest beacon-go:$IMAGE_TAG
  "
  $SSH_CMD "$SERVER_USER@$BUILD_HOST" "docker save beacon-go:$IMAGE_TAG | gzip" \
    | $SSH_CMD "$SERVER_USER@$K3S_HOST" "gunzip | k3s ctr images import -"

  say "6.1 滚动更新 k3s beacon-go 与 beacon-worker..."
  $SSH_CMD "$SERVER_USER@$K3S_HOST" "
    kubectl -n beacon set image deployment/beacon-go go=docker.io/library/beacon-go:$IMAGE_TAG
    kubectl -n beacon set image deployment/beacon-worker worker=docker.io/library/beacon-go:$IMAGE_TAG
    kubectl -n beacon rollout status deployment/beacon-go --timeout=120s
    kubectl -n beacon rollout status deployment/beacon-worker --timeout=120s
  "
  ok "后端 k3s 滚动部署完成 (beacon-go:$IMAGE_TAG)"
fi

# ── 线上端到端探活 ───────────────────────────────────────────
say "7. 执行线上端到端自动化探活..."
sleep 2

STATUS_HEALTH=$(curl -s -o /dev/null -w "%{http_code}" "$DOMAIN/healthz" || echo "failed")
STATUS_TOPICS=$(curl -s -o /dev/null -w "%{http_code}" "$DOMAIN/topics" || echo "failed")
STATUS_TOOLKIT=$(curl -s -o /dev/null -w "%{http_code}" "$DOMAIN/toolkit" || echo "failed")
STATUS_AUTH=$(curl -s -o /dev/null -w "%{http_code}" "$DOMAIN/api/app/auth/info" || echo "failed")
STATUS_V1=$(curl -s -o /dev/null -w "%{http_code}" "$DOMAIN/api/v1/runs" || echo "failed")
STATUS_PEEK=$(curl -s -o /dev/null -w "%{http_code}" "$DOMAIN/api/publish/tasks/peek" || echo "failed")

say "探活结果: /healthz=$STATUS_HEALTH, /topics=$STATUS_TOPICS, /toolkit=$STATUS_TOOLKIT, /api/app/auth/info=$STATUS_AUTH, /api/v1/runs=$STATUS_V1, /api/publish/tasks/peek=$STATUS_PEEK"

if [ "$STATUS_HEALTH" = "200" ] && [ "$STATUS_TOPICS" = "200" ] && [ "$STATUS_TOOLKIT" = "200" ] && [ "$STATUS_AUTH" = "200" ] && [ "$STATUS_V1" = "401" ] && [ "$STATUS_PEEK" = "401" ]; then
  ok "🎉 全量部署成功！站点正常运行在: $DOMAIN"
else
  die "线上探活异常，请排查容器日志"
fi
