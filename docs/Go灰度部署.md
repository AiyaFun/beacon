# Beacon Go 灰度部署记录

> 部署时间：2026-10-18 17:49–18:04（Asia/Kuala_Lumpur，UTC+8）。终态：**停在 Go 灰度**（未回滚）。
> 一句话定位：这套 Go 灰度服务的是 **Beacon 后端 Go 化**（`backend-go` 已迁 API 的只读面灰度），与 **Astro 公开站分流** 无关——`web-public/` Astro 73 页未跟踪文件本批未动、未部署，公开站页面仍由 Next 承接。

## 补了哪些文件

| 文件 | 说明 |
|---|---|
| `backend-go/Dockerfile` | 多阶段：`golang:1.26-alpine` 静态编译（`CGO_ENABLED=0 -mod=vendor`）→ `alpine:3.20` 运行；不带任何密钥/`.env` 文件；烤 `extension/content`+`tools` 与 `public/downloads/downloads.manifest.json`（与 Next 同源） |
| `backend-go/vendor/` | `go mod vendor` 提交依赖（仅 pgx 等，约 7.9MB）：服务器构建不联网拉模块。首版构建曾卡在 `proxy.golang.org` 超时，改 vendor 后离线构建通过 |
| `docker-compose.yml`（`go` 服务） | `image: beacon-go:latest`，`env_file: .env.production` 同名变量注入（只在文档/配置里列变量名，值不进仓库），显式 `BEACON_ENV=prod`、`BEACON_GO_PORT=3071`，只绑 `127.0.0.1:3071`，依赖 redis healthy |
| `deploy/beacon-go/0.beacon-go-upstream.conf` | 宝塔 http 级 upstream 副本（服务器在 `/www/server/panel/vhost/nginx/0.beacon-go-upstream.conf`） |
| `deploy/beacon-go/beacon-go-gray.conf` | 宝塔 server 级分流 location 副本（服务器在 `/www/server/panel/vhost/nginx/beacon-go-gray/beacon-go-gray.conf`） |
| `docs/Go灰度部署.md` | 本文 |

服务器现成变量只核名与有/无（值未打印、未入日志/文档）：`DATABASE_URL`、`BEACON_MASTER_KEY`、`REDIS_URL`、`BEACON_HEALTH_TOKEN`、LLM 默认渠道与微信支付变量均 present；`BEACON_INGEST_TOKEN` absent（ingest 鉴权走库内令牌，与环境变量无关）。

## 构建与容器

- 构建方式：服务器 `/var/www/beacon` 执行 `docker compose build go`（构建上下文为仓库根）。镜像 `beacon-go:latest`（ID `f22545596662`，22.9MB）。
- 起容器：`docker compose up -d go`。容器 `beacon-go-1`：`Up (healthy)`，`127.0.0.1:3071->3071`。3071 与 8100/8101/8787 均不冲突，部署前已确认空闲。
- 本地冒烟（Mac 内存 store，:3079）：`/api/health` 200、`/api/ingest/version` 200、competitor/list 无令牌 401、`/api/v1/runs` 404（见下形态说明），与服务器真实库结果一致。

## 宝塔分流（独立 include，不改主配置其他段）

- 新增 http 级：`/www/server/panel/vhost/nginx/0.beacon-go-upstream.conf`（`upstream beacon_go → 127.0.0.1:3071`）。
- 新增分流文件：`/www/server/panel/vhost/nginx/beacon-go-gray/beacon-go-gray.conf`，只含 location。
- 主配置 `beacon.iyunci.cn.conf` 仅在 443 server 的 `location /` 前加了 **一行 include**，其他段未改；改前备份 `beacon.iyunci.cn.conf.bak-go-gray-20261018180338`（概要 md5 已记录，不含密钥，nginx 配置本无密钥值）。
- 分流规则：`^~ /api/ingest/`、`^~ /api/v1/` 只把 **GET/HEAD** 代理到 Go；非 GET/HEAD 由 `return 418 + error_page` 内部回落 `@beacon_go_next`（Next `beacon_web` 8100/8101），写路径不切。`nginx -t` 通过后 reload。

### 回滚（一键，已实际演练）

```bash
# 注释站点配置里这一行：
#   include /www/server/panel/vhost/nginx/beacon-go-gray/beacon-go-gray.conf;
nginx -t && nginx -s reload
```

演练结果（2026-10-18 18:03 Asia/Kuala_Lumpur）：注释并 reload 后 `/api/ingest/version` 响应字段顺序恢复 Next 口径（`{"ok":...` 开头），`/` 200；恢复 include 并 reload 后回到 Go 口径（`{"latest":...` 开头）。演练成功，终态停在 Go 灰度。

## 部署后探活（2026-10-18 18:04 Asia/Kuala_Lumpur）

| 路径 | 公网状态码 | 承接 | 说明 |
|---|---|---|---|
| `/` | 200 | Next | 页面未切 |
| `/pricing` | 200 | Next | 页面未切 |
| `/api/health` | 200 | Next | 本批未切此路径；Go 直连 `127.0.0.1:3071/api/health` 另测 200 |
| `/api/ingest/version` | 200 | **Go** | version/sha256/zip/sizeKB 与 Next 逐字一致（构建时以运行中 Next 容器的 `downloads.manifest.json` 为准烤入）；已知差异：`storeUrl` Go 侧为空、Next 有商店链接 |
| `/api/ingest/competitor/list` | 401 | **Go** | 未带采集令牌的预期结果（令牌在库内、无法也不应取明文来测）；Go 直连同为 401 |
| `/api/v1/runs` | 404 | **Go** | 生产为 saas 形态，`apiEnabled()=false`，Next 与 Go 同口径 404，不是故障 |
| 写路径抽查 `POST /api/v1/runs`、`POST /api/ingest/competitor` | 404 / 401 | Next | 响应为 Next 口径，证明非 GET 已回落 Next，未扩大切流 |

Go 容器日志（部署后观察窗）：`ERROR` 级 0 条，仅一条 listening INFO；查看时已过滤含密钥/令牌字样的行、未打印任何密钥值。

## 没切的与 504/501 闸门（保持）

- **未切**：全部页面（`/`、`/pricing` 等）、`/api/health`、所有写路径（POST/PUT/DELETE 等回落 Next）、`/api/app/*` 等其余 API。
- **闸门继续由 Next 承接或 Go 明确 501**：出图、真发送、长连接、浏览器驱动等已标 `not_migrated` 项，在 Go 侧返回 501、不假成功。
- **前端双路开关 `NEXT_PUBLIC_BEACON_GO_API` 本批未启用**：它是 Next 构建时变量，启用需重建并蓝绿重部署 Next，且当前 nginx 未切 `/api/app/*` 的 POST 面，启用后也没有实际通路；留到下一批与 `/api/app` 分流一起做，届时验证「配 Go 优先、失败回退 Server Action」。

## 注意事项

- 重建 Go 镜像前，先保证构建上下文里的 `public/downloads/downloads.manifest.json` 与线上 Next 一致（本批以 `docker cp beacon-web-1:/app/public/downloads/downloads.manifest.json` 为准同步到服务器构建上下文）；否则 `ingest/version` 的 sha 会与 Next 实际下发的 zip 对不上。
- 服务器 `.env.production` 由 compose `env_file` 注入，变量名与 Next 共用；仓库与本文档只记变量名，不记值。

## 研发分流结论（一句话）

这套 Go 灰度只服务 Beacon 后端 Go 化与 Astro 公开站分流两线中的 **Beacon 后端 Go 化** 一线（已迁只读 API 先灰度、页面与 Astro 公开站仍走 Next 现状）。

## 第二次部署（批1–批6 代码上线，2026-10-19 00:01–00:10 北京时间 UTC+8）

- 部署前（mini）：gofmt 无输出、go vet 通过、go build 通过、`go test -count=1 ./...` 全绿（20 包 ok、PASS 194）；主线提交 `92e2ddb`（含二号拣入 `c667d46`）。未跟踪的 Astro/docs 文件未参与部署。
- 部署方式（既有方法，未发明新路径）：rsync `backend-go/` 到服务器 `/var/www/beacon/backend-go/`（同步前已备份到服务器 `/root/backend-go-bak-202610190005`）；按文档以运行中 Next 的 `downloads.manifest.json` 同步构建上下文；服务器 `docker compose build go` 构建新镜像 `beacon-go:latest`（ID `a7e2ddc51dec`，旧 `f22545596662`），`docker compose up -d go` 更新。既有形态不变：只绑 `127.0.0.1:3071`、`env_file: .env.production` 注入（只核变量名，不记值；开关类 `BEACON_GO_WORKER_ENABLED/BEACON_CONNECTOR_ENABLED/BEACON_PUBLISHER_ENABLED` 保持默认关，未强行打开真渠道闸门）。
- 服务器本机探活：`/api/health` 200、`/api/ingest/version` 200（latest 1.2.21、sha 与切前一致）、`/api/ingest/competitor/list` 401、`/api/v1/runs` 404；容器 `beacon-go-1` healthy；部署后日志 ERROR 0 条。
- 公网探活（与切前 Next/Go 同口径对比，无回归）：`/` 200 Next、`/pricing` 200 Next、`/api/health` 200（Next 承接）、`/api/ingest/version` 200 Go（`{"latest":...` 特征）、`/api/ingest/competitor/list` 401 Go、`/api/v1/runs` 404 Go、`/api/app/notifications` 307 Next（未切）。`verify-go-api.sh` exit=0。
- 新切项：**无**。原因：`docs/Go切流检查清单.md` 中 `/api/app/*` 的启用前检查仍未逐项判定就绪（逐域契约回放、回滚演练实操未验），且直连对比发现未登录时 Go 回 401 JSON、Next 回 307 登录跳转，未登录口径不一致，切了会改变前端行为；按清单口径保持未切。`NEXT_PUBLIC_BEACON_GO_API` 同理保持关（清单未明确可开、且需重建 Next，本次不启用）。
- 回滚：未触发故障回滚；既有回滚方法复核通过（站点配置 include 在第 51 行、备份 `beacon.iyunci.cn.conf.bak-go-gray-20261018180338` 在位、`nginx -t` 成功）。代码级回退另有服务器备份目录可还原 backend-go 后重构建。
- 未上线清单及原因：`/api/app/*` GET/HEAD（清单未判定就绪+未登录口径不一致）、全部页面（仍 Next，本次不切）、所有写路径（回落 Next）、`NEXT_PUBLIC_BEACON_GO_API`（未启用，见上）、真渠道类开关 connector/publisher/worker/删除/本机执行（保持默认关，待测试应用/测试号/测试商户联调）。

## 硬切记录（2026-10-19 00:10–00:25 北京时间 UTC+8，aiya 指示硬切，Node 保留）

- 切前备份（硬前提，已完成）：服务器目录 `/root/beacon-backup-202610190012-hardcut/`（含 nginx 站点与 upstream/include、docker-compose.yml、容器 inspect、三镜像 docker save 共约 1.2G；镜像另打标签 `beacon-web:bak-202610190012-hardcut`、`beacon-go:bak-202610190012-hardcut`）；一键回滚脚本 `/root/beacon-backup-202610190012-hardcut/rollback.sh`（恢复 nginx 到切前+停新分流，语法自检通过）。未覆盖 18:03 的 `.bak-go-gray` 与 00:05 的 backend-go 备份。备份只记路径/名称不记密钥值。
- 切了哪些面（00:16 reload 生效）：①`/api/app/` 全方法→Go（模板回同步为 `deploy/beacon-go/beacon-go-hardcut.conf`，站点新增一行 include）；②`/api/ingest/`、`/api/v1/` 改全方法→Go（原灰度文件去掉 GET/HEAD 限制）；③`/api/publish/`、`/api/pay/notify`（精确）、`/api/internal/pay/refund`（精确）、`/api/bot/`、SSE 四条精确路径 `/api/chat/stream`、`/api/studio/draft/stream`、`/api/cover/generate`、`/api/video/analyze` →Go（SSE 关 buffering、300s）。
- 探活（00:16–00:19，公网+本机）：`/`、`/pricing`、`/login` 200 Next；`/api/health` 200（保持 Next，清单未判定切 Go）；ingest version 200 Go、competitor POST（带 JSON）401 Go；v1 runs POST 404 Go（saas 形态口径）；/api/app notifications 未登录 401 Go JSON（按指示接受新口径）、settings/api-tokens POST 401 Go；pay/notify 401 Go（签名序列号不匹配=验签闸在位）；bot feishu badkey 404 Go unknown app；SSE 三条未登录 401 Go；publish/tasks 401 Go；internal refund 401 Go。容器：beacon-go-1 healthy、beacon-web/worker 照常；Go 日志 ERROR 0；Next 日志近 15 分钟无新增异常类型。
- 发现既有问题（非本次引入）：公网空体 POST 会触发宝塔 free_waf 的 lua 错误回 500（Next 的 POST /login 同样），带正常 JSON 体则全部正常；切前即存在，建议后续单独修 WAF 规则，本次不扩大处理。
- 回滚演练（真实，已做）：注释 hardcut include 后 reload，`/api/app/notifications` 回 Next 特征 307；恢复 include 后回 Go 401。故障回滚未触发（无切后异常需回滚）。
- 前端双路结论：**本批不开** `NEXT_PUBLIC_BEACON_GO_API`。理由：它是 Next 构建时变量，服务器 compose/Dockerfile 无该构建接线、.env.production 无此名，开它必须改构建接线并蓝绿重建 Next（含 worker），风险显著高于收益；且 /api/app 已由 nginx 切 Go，浏览器直调 REST 已进 Go，双路组件暂走 Server Action（Next 进程内）不影响页面可用。建议在下一次正常 Next 部署窗口随构建注入该变量（值设站点同源）后抽查一条组件链路再开。
- 未切清单及原因：全部页面（Go 不承接页面渲染，形态边界）、`/api/health`（清单未判定，保持 Next）、未列名的其余 API 前缀（保持 Next）、NEXT_PUBLIC 双路（见上）、真渠道开关 worker/connector/publisher/删除/本机执行（默认关，待测试渠道联调）。
- 观察期建议：**先观察 72 小时（至 2026-10-22 00:25 北京时间）**，覆盖 3 个完整业务日与每日定时高峰；观察项为 Go 日志 ERROR 数、/api/app 与 SSE 的 5xx 率、支付回调成功笔数对账、bot webhook 验签失败计数。无异常再由 aiya 确认是否移除 Node；本次绝不移除 Node 与旧镜像。

## （四十）纯 Go 化收尾：服务器盘点与 worker 切换前置（2026-10-19 00:27–00:35 北京时间）

### 盘点表（第0步，只读）
| 项 | 服务器现状（43.142.154.151，/var/www/beacon） | 仓库对应 |
|---|---|---|
| web | beacon-web-1（Next，33h+，页面与 /api/health 承接，保留不算后端未完成） | Next |
| worker | beacon-worker-1（TS `tsx worker.ts`，33h+，**仍在跑**） | worker.ts ↔ backend-go/cmd/worker |
| go | beacon-go-1（`/app/beacon-go serve`，127.0.0.1:3071，healthy，硬切已生效） | backend-go/cmd/server |
| connector | 服务器无此进程（saas 入站走 webhook，已硬切 Go） | connector.ts ↔ cmd/connector（整机版才启） |
| publisher | 服务器无此进程（本机/整机侧运行形态） | publisher.ts ↔ cmd/publisher |
| MCP | 服务器无常驻进程（stdio 薄代理，整机版按需拉起） | mcp-server.ts ↔ cmd/mcp |
| redis/proxy | beacon-redis-1 healthy；proxy/certbot 在 compose | — |

TS worker 队列只读核查：BullMQ `beacon-jobs` wait=0/active=0/delayed=16/repeat=16；`beacon-agent` 全 0。**不擅自清队列**：停 TS 后 repeat/delayed 留存待回滚；Go 承接面是 DB 中 queued 的 AgentRun（TickAgentRuns 提拔+Kick），不消费 BullMQ 以防双跑/重复消费。

TS worker 近 7 天 JobRun 真跑清单（只读查生产库）：ingest_hot ok 319、cluster_topics ok 320、push_daily_brief ok 960、reconcile_orders ok 959、run_scheduled_agents ok 960、backfill_metrics ok 27、crawl_competitors ok 80，其余日级 job 均 ok；AgentRun done 19/failed 8/cancelled 4（无 queued 积压）。

### 步1 worker：已组装，未切换（防回归）
- 已做：`api.WorkerRunner()`（按 run 动态解析租户渠道的 Completer/Tools + CallsUsed）与 `StartScheduledForWorker`（task 类定时起跑，workflow 类如实报未接）抽自 server 同一份 `agentBackendFor` 组装口径，cmd/worker 已组装 Runner/StartScheduled（提交 `27cba88`）；镜像加 `/app/beacon-worker`、`/app/beacon-mcp` 二进制，compose 新增 `go-worker` 服务（默认不带 BEACON_GO_WORKER_ENABLED，提交 `ab8074b`）。
- 已部署验证：2026-10-19 00:29–00:30 北京时间构建新镜像（sha256:08561842…）并重启 beacon-go-1（health 200）；`docker compose up -d go-worker` 以 disabled 启动验证通过（16 个调度登记、schedulerEnabled=false、仅 DB 维护），随后已 `docker compose stop go-worker` 恢复切前状态。TS worker 全程未停。
- **未执行独占切换的原因**：Go worker 其余 11 个通道（ingest_hot/cluster_topics/crawl_competitors/daily_recommend/push_daily_brief/replenish_evergreen/backfill_metrics/optimize_memory/generate_reviews/weekly_review/sweep_local_recipes）尚未组装真实现，而 TS 侧这些 job 正在生产真跑（见上表）。此时停 TS 换 Go 会让热榜采集/聚类/日报推送直接变成闸门失败，属真实回归，违反「不为点亮而切」。切换前置条件：逐个把这 11 个通道按 TS lib/jobs/handlers.ts 管线组装进 cmd/worker（或明确退役某个 job 并记录），再按「停 TS worker→确认停稳→BEACON_GO_WORKER_ENABLED=1 起 go-worker→探活 JobRun 新增/ERROR 数」独占切换。
- 回滚点：服务器备份 `/root/beacon-backup-202610190028-worker/`（切前 compose+backend-go 源码+镜像标签 beacon-go:bak-202610190028-worker）。本次未触发回滚（未切换）；go-worker 已停，TS 承接不变。

### 步2 connector：不适用（服务器 saas 形态）
服务器侧本无 connector 长连接，入站走 webhook 且已硬切 Go。Go cmd/connector 代码已就绪（批5），整机版部署时再启；不在服务器新开长连接。状态：不适用/已记录。

### 步3 publisher：不适用（不在服务器跑）
服务器侧无 publisher 进程，其运行位置为本机/整机桌面侧。Go cmd/publisher 已以 BEACON_PUBLISHER_ENABLED 闸门承接领取/回执（rod 连 BEACON_CDP_URL）；服务器 prod env 中 BEACON_PUBLISHER_ENABLED、BEACON_CDP_URL 均未配置，不强行搬上服务器。后续整机侧切换时按同闸门口径单独执行。

### 步4 MCP：冒烟通过，入口切换建议
使用方为整机版 MCP 客户端（Claude Desktop 等）以 stdio 拉起薄代理转发 /api/v1，服务器无常驻 MCP。Go cmd/mcp（镜像内 /app/beacon-mcp）本地 stdio 冒烟通过（2026-10-19：initialize 返回 protocolVersion 2024-11-05、tools/list 返回 7 工具）。入口指向 Go 版属整机侧客户端配置变更，留待整机部署窗口执行；saas 服务器侧不适用。

### 步5 渠道侧只读核查
- bot PlatformSender：服务器 beacon-go-1 启动已 AssembleBotSender 组装（凭据未就位回未迁错误，不假发）；prod env 未见 BEACON_BOT_TEST_SEND，保持闸门不发。
- 支付（只读）：PaymentOrder created 5/paid 2（与硬切前一致，无新增异常）；Go 日志近 20 分钟 ERROR 0；未发起退款/下单。查单 job 在 Go worker 的组装已就绪（buildSyncOrder），但 worker 未切换前仍由 TS 承接查单。
- SSE/LLM：已在用渠道的最小真调用已于上一轮完成（非流式/流式/draft-stream 均 200），本轮未重复消耗。

### 步6 闸门计数
notMigrated 计数（`grep -rn notMigrated backend-go/internal --include='*.go'` 非测试）：38 处，与上一轮持平（构成为 store 防御回退约 30 处 + LLM 无渠道类 + bot 引擎类 + inline 转存类，生产不触发或写明配置名）。本轮无净变化：worker 组装消除了 jobs 侧 Runner/StartScheduled 两处 nil 闸，但计数口径在 api 包内，两者不互抵。仍等真渠道的配置名：BEACON_IMAGE_LLM_API_KEY/BASE_URL/MODEL、BEACON_BOT_TEST_SEND、BEACON_PUBLISHER_ENABLED、BEACON_CDP_URL、BEACON_RSSHUB_BASE_URL（prod 未配，现 TS 用 BEACON_DAILYHOT_BASE_URL/BEACON_60S_BASE_URL 在跑）、BEACON_REPLAY_COPY_URL、BEACON_GO_WORKER_ENABLED（切换时才开）。

### 结论
后端未全承接，**不写「后端已纯 Go」**。仍保留 Node 承接的后端项：①TS worker（11 通道未组装，见步1前置条件）；②页面 Next 渲染（形态边界，保留）。Node 备份保留位置：服务器 /root/beacon-backup-202610190012-hardcut/（一键回滚 rollback.sh）与 /root/beacon-backup-202610190028-worker/；aiya 确认前不移除任何 Node 服务/镜像/备份。

## （四十一）worker 11 通道组装与独占切换（2026-10-19 00:32–00:57 北京时间）

### 11 通道组装（逐通道真实现，提交链）
- 数据面：新增 `store.JobChannels`（PG/内存双实现，提交 `a3c8753`）：账号/工作区/热榜/簇/竞对/回流/记忆/集成/选题/复盘/采集器判定。
- ingest_hot（`ba24ca5`）：DailyHot 主（douyin/weibo/bilibili/zhihu/baidu/toutiao 路由）→ 60s 备逐源熔断；upsert 保留 peak/lifecycle（computeLifecycle 同 TS 窗口表）；真源恢复清同源 Mock。与 TS 差异：全失败时不写 isMock 示例条目（不写假数据），detail 报降级源数。
- cluster_topics（同上提交）：词形 leader 聚类（归一化+2-gram 余弦、阈值 0.42、拉丁标题跳过）+ 敏感词库全量移植（词表+2 条数字模式，版本口径同 TS 2026.07.30）+ 跨源≥2 成簇、敏感簇不出摘要。与 TS 差异：TS 配真 embedder 走语义聚类（0.82），Go 本轮词形口径、detail 标 mode=lexical；embedder 切换待 BEACON_EMBED_* 联调。
- crawl_competitors（`becb16a`）：TikHub（douyin/xiaohongshu）/YouTube 官方/TwitterAPI/NewRank 适配器按 key 组装（B 站刻意无服务端适配器，同 TS 注释口径）；单工作区失败隔离；服务端够不着且插件可采的转派 BrowserTask（每轮每区封顶 3、需采集器令牌）。
- backfill_metrics（同上）：里程碑 D+1..D+7/D+14/D+30 + 12h grace；同账号合并一次适配器调用；无数据源如实记账不写快照。与 TS 差异：回流后的 learnFromPerformance/evaluateAndAlert 旁路未随本通道（detail 已标注口径差中的回流本体一致）。
- daily_recommend（同上）：逐活跃账号（排除演示工作区、automation dailyRecommend 闸）→ 租户 LLM 生成 6 条落 TopicIdea + 站内晨报通知（复用已硬切 topics 生成口径；TS 的粗排/精排六维管线未逐行移植，分数为 LLM 口径，卡面 mocked 标记如实）。
- push_daily_brief（同上）：isPushDue（北京时间 10 分钟左开右闭窗口）+ pushEvents 订阅 + 只答不推渠道跳过；到点按工作区取 recommended 选题组晨报。与 TS 差异：Go 本轮只走 webhookUrl 通道，inboundKey 应用型机器人出站记失败计数（正式群未做任何测试发送，本轮观察窗口内恰无到点机器人）。
- replenish_evergreen（同上）：水位线储备<3 才补、单次≤4、无赛道词不产出、排除已有标题。与 TS 差异：TS 用 8 条确定性模板标题逐条精排，Go 用 LLM 按常青向生成（模板公式表已移植备用）。
- optimize_memory（同上）：去重合并（同 account/type/归一内容，hitCount 求和、confidence 取最大）/生效（hit≥2 或 conf≥0.7）/遗忘（45 天+单次+低置信+recency 到底，active=false 不删）三条与 TS 同口径，纯确定性无 LLM。与 TS 差异：搁置草稿信号、技能建议、向量补算、learning_summary 推送未随本通道。
- generate_reviews（同上）：发布 7–21 天+topicId+快照≥2+无既有复盘才生成，LLM 结构化落 ReviewReport。与 TS 差异：曲线形态/同窗基线/决策链确定性分析未逐项移植，内容为指标事实块+LLM 结论。
- weekly_review（同上）：逐活跃账号、本周期已有不重生成；周事实（发布数/总播/均播/环比）代码算、结论走 LLM，落 ReviewReport(kind=weekly, ISO 周)。
- sweep_local_recipes（同上）：saas 无 BEACON_CDP_URL 时跳过（同 TS 本形态跳过）。与 TS 差异：TS 跳过时不建 JobRun，Go Scheduler 会记一条 detail=跳过。
- 组装与验证：cmd/worker 已接全部 11 通道（`43d1047`）；新增 Scheduler.RunOnce 手动单次触发（`RunOnce` 提交，记 JobRun、不受 Enabled 闸约束）。全绿口径：gofmt/vet/build + `go test ./...`（干净 env；注意 mini 持久 shell 曾残留 prod env 致 5 个无渠道测试误红，已清除并以 env -i 复跑确认全绿，此为环境污染非代码问题）。

### 独占切换（防双跑顺序）
- 回滚点：新增 `/root/beacon-backup-202610190040-workerswitch/`（切前 compose + 镜像标签 beacon-go:bak-202610190040-workerswitch）；旧点 `/root/beacon-backup-202610190028-worker/` 与硬切点保留。
- 时间线（北京时间）：00:44 构建新镜像并重启 beacon-go-1（health ok）；00:44 `docker compose stop worker` 停 TS worker（SIGTERM 优雅退出，其最后 JobRun 为 00:40）；00:45 Go 以 RunOnce 单次验 tick_agent_runs（全 0）、ingest_hot（插入 150 条，降级源 4）、cluster_topics（聚类 151 个，敏感 15，跳过拉丁 12）；00:45 以 BEACON_GO_WORKER_ENABLED=1 起 beacon-go-worker-1（16 个调度登记、schedulerEnabled=true）。
- 探活（切换后约 12 分钟，覆盖 00:45/00:50/00:55 三跳）：调度执行 ran=1/4/1；JobRun 新增全 ok 无重复——ingest_hot ×2（单次+定时）、tick_agent_runs ×3、push_daily_brief ×1（本跳无到点的机器人，未向正式群发送）、reconcile_orders ×1（待支付 0 单，查单为只读）、run_scheduled_agents ×1（扫 0 条）、cluster_topics/sweep ×1（单次验证）；Go worker 日志 ERROR 0。
- 双跑防护：TS 先停稳再启 Go；BullMQ repeat/delayed 留存未清（无消费者）；Go 不消费 BullMQ、承接面为 DB AgentRun 巡检+自研 Scheduler。
- 回滚是否触发：未触发。回滚法：停 go-worker → BEACON_GO_WORKER_ENABLED 不置位 → `docker compose start worker` 恢复 TS（镜像/备份未动）。
- TS 基线对照：ingest 插入量级与 TS 近 7 天每轮量级一致；reconcile/run_scheduled/push 的空转 detail 与 TS 同形态。LLM 类日级 job（daily_recommend 05:00 等）本观察窗未到点，其真跑结果待首个业务日回看，失败会如实记 JobRun failed（渠道在服务器 prod 已配 BEACON_DEFAULT_LLM_* 同名项，只列名）。

## （四十二）运行时 Node 残留面收尾：health/残留前缀/MCP 桌面侧/pricing（2026-10-19 00:58–01:07 北京时间）

### /api/health 切 Go
- 切前对比：Next 与 Go 公开口径同为 `{status, ts}`（200，异常 503 degraded），详情同为 BEACON_HEALTH_TOKEN 头闸；Go 详情已补 scheduler/llm/hotSource 三字段与 Next 同名（提交在 health 字段补齐一笔）。差异仅 checks 内 scheduler 值语义（go-worker，如实）。
- 切换：hardcut conf 新增 `location = /api/health`（模板回同步仓库）；切前 conf 备份在 `/root/beacon-backup-202610190040-workerswitch/hardcut-before-health.conf`。探活：公网 200 `{status:ok}`。回滚：删该 location 或还原备份 conf 后 reload。未触发回滚。

### 硬切未覆盖 API 前缀盘点（Next app/api 共 44 条独立路由 vs Go 189 路由）
- 本轮已切（均 Go 已实现且探活同口径）：`/api/pay/refund-notify`（切前 Next/Go 空体响应逐字一致 401「签名证书序列号不匹配」，Go 有全链测试 TestRefundNotifyFullChain）、`/api/track`（新实现：事件白名单 11 项、2KB 上限、IP 60/min、路径归一，落 FunnelEvent）、`/api/runs/active`（新实现：agent/workflow/publish/browser 四类归一+waiting 优先，与 TS listRuns 口径对齐；collect 类恒 done 不进 active 故未收）、`/api/media/{id}`（新实现：工作区鉴权+加密字节解密+private no-store，与 TS 唯一出图路径同口径）。提交 `00d4854`，分流在 hardcut 模板；探活：track 204、runs/media 未登录 401（Go 口径）、refund 401 一致。
- 未切清单及原因：`/account/export`（PIPL 全量导出包构建 lib/account/export 未迁 Go，属数据导出域待专项）；`/auth/*` 7 条（feishu/wechat/weibo/oa/local 的 OAuth 回调与 magic 登录， tied 到 Next 会话签发链，后台迁移最后一域，见《页面Go承接方案.md》逐域顺序第 9 步）；`/browser-op/relay`（页面中继的 OpSession 状态面 Go 未建模（BrowserOpSession 表 Go 无 store），待 browser-op 域专项）。
- 页面与 /api/health 之外其余未列名路径仍 Next（页面渲染，形态见页面方案）。

### MCP / connector / publisher 桌面侧（具体切换点）
- MCP：服务器无常驻；mini（本机）Claude Desktop 配置 `~/Library/Application Support/Claude/claude_desktop_config.json` 中**无 mcpServers 段**（Beacon MCP 当前未在本机配置），mini 上无 connector/publisher/mcp 进程、无 beacon LaunchAgents。故本轮无可切换的现行 TS 入口。切换点（整机版启用时）：在该配置的 mcpServers.beacon 里把 command 从 `npx tsx .../mcp-server.ts` 改为 Go 二进制（`backend-go/cmd/mcp` 构建产物或镜像内 /app/beacon-mcp），env 只需 BEACON_API_URL/BEACON_API_TOKEN 两名（值不入仓库）；回滚即改回 tsx 行。Go 版已冒烟：本机现构建 stdio initialize（2024-11-05）+ tools/list（7 工具）通过。因现行未配置且涉及 Claude 客户端配置（既有禁区），本轮未写入该配置，留整机部署窗口执行。
- connector/publisher：服务器与 mini 本机均未在跑 TS 版（saas 走 webhook/publisher 在整机桌面形态）。Go 承接形态：connector=整机侧以 cmd/connector 二进制（镜像内未含，本轮镜像含 server/worker/mcp；整机部署时补构建）+ 集成凭据闸门；publisher=整机侧 cmd/publisher + BEACON_PUBLISHER_ENABLED + BEACON_CDP_URL 双闸。本轮不强行在任何机器新开长连接（防双跑与正式号约束）。

### 公开页 /pricing 切 Astro 静态
- 等价核实：Astro 版与 Next 版同 title、同数据源（features.ts）三档价格与功能对照齐，纯静态单文件（5681 字节，无外部资源引用）；差异为页头导航项与重复 CTA 文案（营销文案层面，不影响价格事实）。
- 切换：新增 `deploy/beacon-go/beacon-go-pages.conf`（= /pricing 与 = /pricing/ 两条，alias 服务器 /var/www/beacon-public/pricing/index.html），站点 conf 第 53 行 include（切前站点备份 `/root/beacon-backup-202610190040-workerswitch/site-before-pages.conf`）。探活 200 且字节数 5681。
- 回滚演练（真实，已做）：注释 pages include → reload → 回 Next（161975 字节）；恢复 include → 回静态（5681 字节）。故障回滚未触发。
- 其余公开页未等价未切（逐项见《页面Go承接方案.md》：/、/desktop、/extension、/overview 部分等价；/hotlists、/topics-today、/login 缺失；法务骨架缺全文；data-request 表单待 Go；/setup 不迁）。

### 后台样板（settings）状态
- 方案已选 C（双路掏空）→ A（SPA 化），逐域顺序与验收/回滚已成文（《页面Go承接方案.md》，提交 ff5b2ac）。
- 本轮已验证数据面样板基础：settings 双路组件所调 Go 端点（/api/app/settings/api-tokens、/api/app/notifications、/api/app/members、/api/app/billing）线上均由 Go 承接（未登录 401 Go 口径、handler 在位）。
- **未执行**的部分：构建时注入 NEXT_PUBLIC_BEACON_GO_API 并蓝绿重建 Next 的样板翻转——需 Next 部署窗口（deploy-gate + deploy-swap），本轮凌晨时段不做高风险重建；回滚设计为「重建去掉变量即回 Server Action」。此项明确留下一续派，条件与验收标准已写进方案文档。

### 本轮探活汇总
- beacon-go-1 healthy；beacon-go-worker-1 在跑（schedulerEnabled=true；期间为修探针误报重启一次，调度登记正常）；beacon-worker-1（TS）保持 Stopped；beacon-web-1 在跑（页面 Next，除 /pricing 静态外）；go 与 go-worker 近 30 分钟日志 ERROR 0。

## （四十三）收尾轮3：残留 API 两条 + 法务 4 页 + 公开页第二批（2026-10-19 01:08–01:27 北京时间）
授权口径：boss 三道指令在位（23:57 直接上线、00:09 硬切保留备份、00:33 Node 全换），本轮 nginx 分流与服务切换均在授权内，逐域「切一个停一个、留回滚点」；两条红线守住——**未碰 Claude 客户端配置**（MCP 切换点只记录不写入）、**未用正式号/正式商户做真渠道试错**（无正式群发消息、无正式商户下单/退款；reconcile 只读查单为既有生产行为）。

### /api/account/export 切 Go（01:08–01:14）
- 提交：6c87c51（实现）+ e92770a（分流模板）。store.ExportStore 逐表显式列组装导出包（meta/counts/inventory 同 TS 口径），handler 含会话→can(data.export)→Sec-Fetch-Site 同源闸→租户 10 次/小时限流→双文件名 JSON 附件。
- 铁律测试：导出包不得出现 apiKeyEnc/secretsEnc/passwordHash/embedding/ingestToken 等凭证键（account_export_test.go 守），全量 `go test -count=1 ./...` 干净环境全绿。
- 部署：rsync→build go→up -d go；hardcut 新增 `location = /api/account/export`（120s）。探活：公网未登录 401 回 Go 口径 `{"error":"未登录","ok":false}`（Next 为无 ok 字段口径，据此確認走 Go），health 正常。回滚点：hardcut 改前备份沿用站点备份法，未触发回滚。

### /api/browser-op/relay 切 Go（01:14–01:18）
- 提交：9b98b7e（实现）+ 2d0f7ce（分流）。store.OpSessionStore 对位 TS 不变量：同人只一条活会话（start 置旧 superseded）、pushStep 不排队（pending 非空/超 40 步/会话不活均拒绝且文案同口径）、takeStep 取走即清、putResult 置 awaitConfirm、isAlive=180 秒内有心跳。relay handler 对位 401/403/404/409/413 全分支；agenttools.operate_browser 改走中继路（首步须 navigate+有插件令牌才开会话、45 秒轮询、needConfirm 明确停手不替用户点、页面内容裹 PAGE_CONTENT_IS_DATA），本机执行器旧路保留为未组装中继时的回落。
- 测试：Memory 全回路 navigate→take→put→工具拿到 ok、非 https/非法 ref 拒绝。部署同法；探活未登录 401 Go 口径。未触发回滚。

### 法务 4 页 + data-removal 接口切（01:18–01:22）
- 提交：74e0c65（Go 接口）+ fa0916f（Astro 页面）+ 7ba3d88（分流）。privacy/terms/payment 全文从 Next 线上渲染逐段抽取（src/data/legal/*.html），与线上文本样本比对 0 缺失，LEGAL_VERSION 2026.09.7 同源未另写数字。
- data-request：表单改调 Go `POST /api/legal/data-removal`（校验/三类 kind 白名单/平台白名单/handle 归一含 ParseCompetitorURL 移植/site 主机名归一/pending 去重/IP 5 次每小时，逐条对位 TS Server Action，落 DataRemovalRequest）；英文分支按 beacon_lang cookie 页内切换（对位 getServerLang）。探活：四页 200 且字节与 dist 逐一相等（39429/11479/7872/11809），removal 非法提交回业务错误文案，health 正常。
- 回滚点：/root/beacon-backup-202610190120-legal/（切前 pages+hardcut conf）。回滚演练已做：注释 pages include 后 privacy 回 Next 222511B、恢复回静态 39429B。未触发故障回滚。

### 公开页第二批 /overview、/desktop、/extension 切 Astro（01:22–01:26）
- 正文逐段搬自 Next 渲染（DOM 抽取 public-shell 正文、去页眉页脚），样本比对仅页脚文案差异（Astro Base 自有页脚）。desktop/extension 的动态值不写死：页内脚本按 /downloads 三份清单刷新版本/sha/大小/下载链接（与 Next 同一事实源）。
- 提交：Astro 页面提交 + deploy 分流提交（号见 git log 本节同批）。回滚点：/root/beacon-backup-202610190124-pages2/。探活三页 200 字节与 dist 相等（15878/19467/19893）；回滚演练已做（overview 回 Next 157103B ↔ 静态 15878B）。残留差异（页眉简版导航、登录态入口、desktop 的 Windows 构建卡为快照）逐项记在《页面Go承接方案.md》一表。

### 未切清单（本轮明确不硬切）
- `/`：缺登录态分流（游客 vs 登录用户跳转），静态直出会冲登录入口；前置见页面方案。
- `/hotlists`、`/topics-today`：Astro 缺页，需新建并核 Go 数据口径。
- `/login` 与 `/auth/*` 8 条：只更新迁移前置清单（页面方案四：cookie 名/属性/90 天滑动续期、AuthSession 明文 token 同格式、OAuth state cookie 防 CSRF、magic 一次性 5 分钟、provider 同批切），**未动代码**。
- `/setup`：保留 Next（装机向导）。

### worker 回看（01:26）
- 双容器近 24h 日志 ERROR/panic 计数：beacon-go-1 = 0、beacon-go-worker-1 = 0；worker 调度跳动正常（ran=1/4 交替，日志时间戳 UTC 17:25Z = 北京 01:25）。
- 生产库只读查 JobRun 近 3 小时：ingest_hot ok 5、cluster_topics ok 2、push_daily_brief ok 4、reconcile_orders ok 4、run_scheduled_agents ok 4、tick_agent_runs ok 6、sweep_local_recipes ok 1，全部 ok；近 24h failed = 0 条。零重复执行迹象（计数与 cron 节奏吻合）。
- **待回看**：05:00 daily_recommend、05:20 replenish_evergreen、05:30 optimize_memory 等日级 job 在本轮时点（01:27）尚未到执行窗，未跑不算失败；建议 2026-10-19 05:40（北京时间）后回看首个业务日这批 JobRun 是否全 ok，并顺看 generate_reviews/weekly_review 的周级窗口。

### 顺手事项
- tmpcheck 只读查库工具用后已删（cmd/tmpcheck 不留仓库）；JobRun 时间列为 startedAt（无 createdAt），首查报错后按 schema 修正，未写任何数据。

## （四十四）收尾轮4：动态公开页 Go SSR、首页分流、settings 样板（2026-10-19 01:29–01:45 北京时间）
授权与红线同轮3：三道指令在位、逐域切一个验一个留回滚点；未碰 Claude 配置、未用正式号/正式商户试错；/login 与 /auth/* 本轮未动代码。

### /hotlists、/topics-today 切 Go SSR（01:29–01:36）
- 形态判定：两页 TS 侧 force-dynamic（每请求查库、热榜 30 分钟一更），静态 Astro 必然过期，故 Go 按请求实时渲染（internal/api/public_pages.go + store.PublicHotItems/PublicTopClusters + calendar_data.go 日历表移植）。
- 等价核对（切前 Go 直连与 Next 公网对照）：每源真实总数 douyin 148、weibo 431、bilibili 189、zhihu 300、baidu 352、toutiao 326、youtube 5 逐一相等；话题簇标题 8/8 相同；新鲜度同为「刚刚」；每源前 60 条、默认前 10、展开全部、真实总数文案、ItemList JSON-LD（isMock 过滤、跨源轮转、≤30 条）同口径；topics 常青 8 条、日历节点重阳 0 天/双11 24 天与 Next 相同（天数按 TS 的 UTC 日期口径，首版差 1 天已修并有测试守，提交 3c1c2c6）。
- 切换：pages conf 新增两条 proxy location（回滚点 /root/beacon-backup-202610190135-dynpages/）；探活 /hotlists 200/187822B、/topics-today 200/17228B；回滚演练已做（hotlists 回 Next 291699B ↔ Go 187822B）。
- 残留差异（如实）：登录用户的结合分析/重新采集/⚡️分析是在线 LLM 动作未随迁，登录态显示入口提示卡；英文分支未随迁（TS i18n dict），两页为中文；页眉为简版导航（同已切公开页）。

### 首页 / 切静态 + 会话分流（01:37–01:40）
- 分流：nginx 在 location = / 按 $cookie_beacon_session 分——无 cookie 出 Astro 静态 Landing（正文逐段搬自 Next 渲染，landing_view 埋点同口径走 Go /api/track）；带 cookie 一律 proxy 回 Next（工作台在 / 渲染，静态不碰登录态）。
- 验证：无 cookie 200/14906B（静态）；带 cookie（校验用假 token，只验路由不验会话）200/177479B（Next）；回滚演练已做（回 Next 177522B ↔ 静态 14906B）。假 cookie 落 Next 后按现行口径出 Landing，与切前失效 cookie 行为一致。有效会话的端到端需真会话，本轮不 mint（不碰会话签发），以路由级证据为准并已在页面方案写明。
- 踩坑：首版 alias 与 if 组合致静态侧 500，改 root+try_files 修复（fix 提交），复验双路 200。回滚点 /root/beacon-backup-202610190139-home/。
- 残留：游客体验按钮静态页跳 /login（同款按钮在该页，功能在多一跳；会话签发属 auth 域）；英文 Landing 未随迁；截图仍走 /_next/image（摘 Next 前改直链）。

### 后台首域 settings：样板基础设施落地（未切流量）
- 提交 ab41188（feat）+ 91dab01（deploy）：Go 新增 GET /api/app/me（会话探活）与 GET /app-spa/settings（embed 静态壳、noindex）；样板实现守卫跳登录、四读面渲染、api-token 签发/吊销、错误口径透传。线上：壳 200/6861B、/api/app/me 未登录 401 Go 口径、/settings 仍 Next 307（未动）。
- 未切原因与逐卡缺口（Automation/Providers/Bots/Ingest/Publish/ChatGPT/Shell/Password/Account/OaBind/Data/Privacy/Feedback 等卡及各子域 GET 读面缺口、切流前置）已逐项写进《页面Go承接方案.md》六，**不写 settings 已迁**。

### worker 回看（01:43–01:45）
- 双容器近 30 分钟 ERROR/panic 均 0；JobRun 近 1 小时全 ok（ingest_hot 7、cluster_topics 3、push_daily_brief 6、reconcile_orders 6、run_scheduled_agents 6、tick_agent_runs 7、sweep_local_recipes 1），近 24h failed=0。05:00 批日级 job 未到 05:40 回看点，未跑不算失败（待回看时间不变：2026-10-19 05:40 北京时间后）。

### 本轮回滚点汇总
/root/beacon-backup-202610190135-dynpages/、/root/beacon-backup-202610190139-home/、/root/beacon-backup-202610190141-spa/（均只含切前 conf，静态文件以仓库 dist 为准）；三处 Node 备份仍保留未删。故障回滚均未触发（首页 500 为切流后探活当场发现并以 fix 提交修复，未走回滚）。

## （四十五）收尾轮5：settings 读面与逐卡样板、billing 样板（2026-10-19 01:46–01:58 北京时间）
授权与红线同前；密码/安全类只做代码与合成数据验证，未碰真实凭证、未打印密钥；购买/退款执行未在样板触发（正式商户红线）。

- settings 三页 GET 读面上线（feat 提交）：/api/app/settings、/api/app/settings/keys、/api/app/settings/account，字段逐条对 TS（渠道只回掩码、手机号掩码、password 只回布尔）；未登录 401 探活通过。SPA 三页逐卡迁入并上线（运行/密钥/账号，含 automation 开关与立即运行、渠道增删改测与功能路由、采集令牌、发布凭证、导出入口、注销预览），回滚点 /root/beacon-backup-202610190151-spa2/。
- **/settings 三页流量未切**：卡点 7 项已逐个写入《页面Go承接方案.md》八（绑定闭环/短信发码闸门、OAuth 绑定、实时探测、注销执行、体检明细、EN、整机版形态卡、切流前置）。不写 settings 已迁。
- billing 样板上线（/app-spa/billing，只读+退款预览；billingGet 补 tier/usage/valueReceipt），回滚点 /root/beacon-backup-202610190156-billingspa/；/billing 流量未切（购买链涉正式商户保留 Next、购买卡未迁、EN 未迁）。
- 差异待办账 D1–D3 已登记在页面方案七：hotlists 登录态 LLM 动作（归 topics/情报域）、英文分支（i18n 专项）、首页 /_next/image 直链化（摘 Next 前完成）。
- worker 回看（01:58）：双容器近 30 分钟 ERROR/panic 均 0；JobRun 近 1 小时全 ok（ingest_hot 6、cluster_topics 2、push_daily_brief 6、reconcile_orders 6、run_scheduled_agents 6、tick_agent_runs 6），近 24h failed=0。05:00 批日级 job 待 2026-10-19 05:40（北京时间）后回看，未到点不算失败。
