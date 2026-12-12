#!/bin/sh
# Go API 回退验证（只读，不部署、不改配置）：对目标站点跑只读探活并报告状态码。
# 用法：BASE=https://beacon.iyunci.cn sh deploy/beacon-go/verify-go-api.sh
# 期望（灰度只读阶段）：/api/ingest/version=200、/api/v1/* 未授权=401、/ 与 /api/app/* 由 Next 承接（非 502）。
# 任一探活 502/503 即说明上游异常，应按 beacon-go-gray.conf 头部注释回滚 include。
set -u
BASE="${BASE:-http://127.0.0.1:3071}"
fail=0
check() {
  code=$(curl -s -o /dev/null -w '%{http_code}' --max-time 10 "$BASE$1" || echo 000)
  echo "$1 -> $code (expect $2)"
  case " $2 " in *" $code "*) ;; *) fail=1 ;; esac
}
check /api/ingest/version "200"
check /api/v1/runs "401 404"
check /api/ingest/competitor "401 200"
echo "verify done, fail=$fail"
exit $fail
