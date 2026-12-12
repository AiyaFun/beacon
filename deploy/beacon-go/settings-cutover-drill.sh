#!/usr/bin/env bash
# settings 三页切流演练脚本（轮6 备好，未获真人逐卡点检前不得执行 apply）。
# 用法：
#   ./settings-cutover-drill.sh check     # 只读预检（不改任何东西）
#   ./settings-cutover-drill.sh apply     # 备份→写入 /settings 三页 Go 分流→nginx -t→reload→探活
#   ./settings-cutover-drill.sh rollback  # 用最近一次备份还原站点 conf→reload→探活（回 Next）
# 铁律：apply 前必须已完成逐卡人工点检并留记录；本脚本不做点检、不碰会话签发。
set -euo pipefail

SITE_CONF=/www/server/panel/vhost/nginx/beacon.iyunci.cn.conf
PAGES_INCLUDE='include /www/server/panel/vhost/nginx/beacon-go-gray/beacon-go-pages.conf;'
SNIPPET=/var/www/beacon/deploy/beacon-go/settings-locations.snippet.conf
PUB=https://beacon.iyunci.cn

check() {
  echo "[check] 站点 conf: $SITE_CONF"
  test -f "$SITE_CONF" && echo "  ok 存在"
  grep -n 'beacon-go-pages.conf' "$SITE_CONF" | head -2 || echo "  !! 未找到 pages include"
  test -f "$SNIPPET" && echo "[check] 分流片段已就位: $SNIPPET"
  curl -s -o /dev/null -w "[check] Go 样板 /app-spa/settings: %{http_code}\n" http://127.0.0.1:3071/app-spa/settings
  curl -s -o /dev/null -w "[check] Next 现行 /settings(未登录应 307/200): %{http_code}\n" "$PUB/settings" || true
  echo "[check] 只读预检完成，未改任何配置。"
}

apply() {
  TS=$(date +%Y%m%d%H%M)
  BK=/root/beacon-backup-${TS}-settings-cutover
  mkdir -p "$BK"
  cp "$SITE_CONF" "$BK/site.conf.bak"
  cp /www/server/panel/vhost/nginx/beacon-go-gray/beacon-go-pages.conf "$BK/pages.conf.bak" 2>/dev/null || true
  echo "$BK" > /root/.beacon-settings-cutover-last
  echo "[apply] 回滚点: $BK"
  # 把 settings 三页分流片段并入 pages include 文件（回滚=还原该文件）
  cat "$SNIPPET" >> /www/server/panel/vhost/nginx/beacon-go-gray/beacon-go-pages.conf
  nginx -t && nginx -s reload
  sleep 1
  curl -s -o /dev/null -w "[apply] /settings -> %{http_code} %{size_download}B\n" "$PUB/settings"
  curl -s -o /dev/null -w "[apply] /settings/keys -> %{http_code}\n" "$PUB/settings/keys"
  curl -s -o /dev/null -w "[apply] /settings/account -> %{http_code}\n" "$PUB/settings/account"
  echo "[apply] 已切流。回滚: $0 rollback"
}

rollback() {
  BK=$(cat /root/.beacon-settings-cutover-last 2>/dev/null || echo "")
  if [ -z "$BK" ] || [ ! -f "$BK/pages.conf.bak" ]; then
    echo "[rollback] 找不到回滚点（/root/.beacon-settings-cutover-last），改走整站还原:" >&2
    echo "  注释 $SITE_CONF 中 include beacon-go-pages.conf 一行后 nginx -t && nginx -s reload" >&2
    exit 1
  fi
  cp "$BK/pages.conf.bak" /www/server/panel/vhost/nginx/beacon-go-gray/beacon-go-pages.conf
  nginx -t && nginx -s reload
  sleep 1
  curl -s -o /dev/null -w "[rollback] /settings -> %{http_code} %{size_download}B（应回 Next 字节量级）\n" "$PUB/settings"
  echo "[rollback] 已回 Next（备份保留在 $BK，未删）。"
}

case "${1:-check}" in
  check) check ;;
  apply) apply ;;
  rollback) rollback ;;
  *) echo "用法: $0 {check|apply|rollback}" >&2; exit 2 ;;
esac
