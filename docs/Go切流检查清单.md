# Go 切流检查清单（代码侧，未启用）

更新：2026-10-18。状态：仅代码与模板准备，未部署、未改线上 nginx、未开任何开关。

## NEXT_PUBLIC_BEACON_GO_API 启用前检查

- [ ] Go 容器 `/api/ingest/version` 200（`deploy/beacon-go/verify-go-api.sh` 全过）
- [ ] 同库只读回放 `cmd/replay -mode=check` 计数无异常（租约过期堆积为 0 或已解释）
- [ ] 前端双路组件清单已核：settings/go-api.ts、ApiTokenCard、VersionCompare、SkillPanel、Rewriter 等均「Go 优先、失败回退 Server Action」，回退路径有测试或手工点验记录
- [ ] 互斥闸默认关确认：`BEACON_GO_WORKER_ENABLED`、`BEACON_CONNECTOR_ENABLED`、`BEACON_PUBLISHER_ENABLED` 在 Go 与 TS 两侧不得同开（开 Go 前先停 TS 对应进程）
- [ ] 回滚演练：注释 nginx include 后 reload，`/api/ingest/version` 回 Next 口径（见灰度 conf 头部）

## /api/app/* 分流启用前检查（模板：deploy/beacon-go/beacon-go-app-gray.conf.template）

- [ ] /api/app/* 的 GET 契约已逐域回放对比（同库只读 check + 契约测试全绿）
- [ ] 写方法仍回落 Next（模板只切 GET/HEAD），写切流另行立项批准
- [ ] 会话 cookie 域与 Go 的 BEACON_MASTER_KEY/环境（BEACON_ENV）与 Next 一致（不写值，只核对配置名齐全）

## 回退验证

1. `BASE=https://beacon.iyunci.cn sh deploy/beacon-go/verify-go-api.sh` 记录状态码。
2. 回滚后重跑同一脚本，确认无 502/503 长尾；页面 `/` 200。
3. 前端回退：去掉 `NEXT_PUBLIC_BEACON_GO_API` 重新构建即全走 Server Action（双路组件已内建回退）。

## 自检记录（2026-10-18 23:3x 北京时间，离线/只读）

- 模板一致性：已启用灰度 `beacon-go-gray.conf` 切 `/api/ingest/`、`/api/v1/` 的 GET/HEAD 到 beacon_go(3071)，写方法 418 回落 `@beacon_go_next`(Next)；未启用模板 `beacon-go-app-gray.conf.template` 同口径切 `/api/app/` GET/HEAD，依赖同一 `@beacon_go_next`（模板内已注明须同站点共存），头与超时口径一致（60s、X-Forwarded-* 全套）。
- verify-go-api.sh 只读干跑（BASE=https://beacon.iyunci.cn，仅 GET）：/api/ingest/version -> 200、/api/v1/runs -> 404、/api/ingest/competitor -> 401，脚本 exit=0。未切任何流量。
- 未验项：/api/app/* 启用前契约逐域回放、回滚演练实操——均需运维窗口与单独批准，本清单保持未启用状态。
