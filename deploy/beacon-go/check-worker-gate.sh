#!/bin/sh
# 只读检查：重建/重启 go-worker 后必须验的开关与调度登记（轮20，防轮19 开关丢失复发）。
# 只读：不重启、不改配置、不打印任何密钥值（只看 BEACON_GO_WORKER_ENABLED 这一个非密钥开关）。
# 用法：在服务器 /var/www/beacon 下执行 sh deploy/beacon-go/check-worker-gate.sh
# 退出码：0 全过；1 任一不过（调度未开/登记数异常/ERROR 出现/iLink 误启）。
set -u
C=beacon-go-worker-1
fail=0

v=$(docker inspect "$C" --format '{{range .Config.Env}}{{println .}}{{end}}' 2>/dev/null | sed -n 's/^BEACON_GO_WORKER_ENABLED=//p')
if [ "$v" = "1" ]; then
  echo "OK  BEACON_GO_WORKER_ENABLED=1（容器实值）"
else
  echo "FAIL BEACON_GO_WORKER_ENABLED 未开启（容器实值为空或非1）——重建时多半丢了一次性变量，先查 compose .env 持久口径"
  fail=1
fi

n=$(docker logs "$C" 2>&1 | grep -c '定时已登记')
if [ "$n" -ge 16 ]; then
  echo "OK  定时已登记 $n 条（应 >=16）"
else
  echo "FAIL 定时已登记只有 $n 条（应 >=16）"
  fail=1
fi

if docker logs "$C" 2>&1 | grep 'weekly_review' | tail -1 | grep -q 'schedulerEnabled.:true'; then
  echo "OK  schedulerEnabled=true"
else
  echo "FAIL schedulerEnabled 非 true"
  fail=1
fi

errs=$(docker logs "$C" 2>&1 | grep -c 'level":"ERROR' || true)
if [ "$errs" = "0" ]; then
  echo "OK  worker 日志 ERROR 0"
else
  echo "FAIL worker 日志 ERROR $errs 条，先看 docker logs $C"
  fail=1
fi

if docker logs "$C" 2>&1 | grep -q '收信监督者（Go）已启动'; then
  echo "FAIL iLink poller 已启动——未走切换口径时不应开（防与 Next 监督者双拉）"
  fail=1
else
  echo "OK  iLink poller 未启动（BEACON_ILINK_POLLER_ENABLED 保持关）"
fi

exit $fail
