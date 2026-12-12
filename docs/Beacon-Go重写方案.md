# Beacon Go 重写方案

> 状态：**只读盘点 + 方案，未改线上、未部署、未动正在用的服务。**
> 盘点时间：2026-10-17（Asia/Shanghai）
> 盘点机器：Mac mini（`/Volumes/aiyafun/beacn`）
> 本文不含任何密钥值；配置只列变量名。

---

## 0. 结论先行

1. **Beacon 不在 cube 下**，在 `/Volumes/aiyafun/beacn`（目录拼写 `beacn`，包名 `beacon`，版本 `1.3.85`）。它是**单仓库单体**，不是单仓库后端分离项目：网页、API、业务库、桌面端、浏览器扩展、部署脚本都在这一棵树里。后端不在另一个仓库，所以本文写到本仓库 `docs/Beacon-Go重写方案.md`。
2. **现在不是“一个后端”**，而是 Next.js 全栈单体：页面渲染（RSC）、Server Actions、44 个 API 路由、定时/队列、机器人、支付、AI 编排全在同一进程模型里。真正的外部 HTTP 接口只占一小部分；**网页前端主要不走 REST，而是走 Server Actions + 服务端直查数据库**。这是 Go 重写最大的事实约束。
3. **不建议大爆炸全量重写**。推荐**同仓库新建 Go 服务、绞杀者（strangler）式分批接管**：先接管无状态、契约清晰的对外接口（`/api/ingest/*`、`/api/v1/*`、`/api/health` 等），网页与 Server Actions 最后动。第一期目标是“Go 服务与现有 Next 共用同一数据库、同一套令牌/会话语义、可按路径灰度、可秒级回滚到 Next”，而不是一次性替换。
4. **框架与 cube Go 后端保持一致**：Go 标准库 `net/http` + 自研轻路由（cube `backend/internal/api/routes.go` 的 `r.add(method, path, handler)` 风格），不引入 Gin/Echo/Fiber/GORM。数据库访问优先复用 cube 的思路（SQL 函数 / PostgREST RPC 或直连 Postgres 二选一，见 §5.2），依赖最小化、vendor 提交。
5. **工时量级（估算）**：只做对外 API 的 Go 接管约 **6–10 人周（估算）**；把网页全部 Server Actions 改造成 REST 并完成前端切换，约 **4–7 人月（估算）**；含队列/机器人/支付/流式/整机版 SQLite 全部等价替换，约 **6–10 人月（估算）**。详见 §7，所有数字均为估算，不是承诺。

---

## 1. 现状盘点

### 1.1 仓库与形态

| 项 | 现状 |
|---|---|
| 路径 | `/Volumes/aiyafun/beacn`（注意拼写） |
| 包名 / 版本 | `beacon` / `1.3.85` |
| Git | `main` 分支；盘点时工作区未做任何修改 |
| 语言 / 运行时 | TypeScript 5.7、Node 20（Dockerfile `node:20-slim`） |
| 框架 | Next.js 15.2.3（App Router）+ React 19 |
| 代码量（估算口径：`wc -l`） | `app+lib+components` 约 13.5 万行 TS/TSX、792 个源文件；`lib/` 约 93 个子模块 |
| 测试 | `tests/` 约 472 个测试文件（Vitest）+ Playwright e2e |
| 交付形态 | 同一代码靠 `BEACON_EDITION` 切三形态：`saas` / `appliance`（整机）/ `private`（私有化），能力矩阵在 `lib/edition.ts` |

候选目录判断：`/Volumes/aiyafun` 下含 beacon/beacn 的只有主仓库 `beacn/`，另有 `AI_Skills_Package/.../beacon-desktop-release`、`beacon-deploy` 两个技能目录（发布/部署说明，不是代码仓库），以及 `beacn/public/downloads/` 下的桌面/整机分发包。**没有第二个 Beacon 后端仓库**。

### 1.2 目录结构（与后端有关的部分）

```
beacn/
├─ app/                  Next 页面 + API 路由 + Server Actions（主体）
│  ├─ (app)/             登录后工作台（27 个页面 + 约 50 个 actions 文件）
│  ├─ (ops)/ops/         运营后台（7 页）
│  ├─ (public)/          公开页（定价/热榜/法务等）
│  ├─ api/               44 个 route.ts（见 §1.3）
│  ├─ login/ setup/      登录与装机向导
├─ lib/                  业务库（93 个子目录，最大：agent/bot/topic/insight/ingest/llm/workflow）
├─ prisma/               schema.prisma（SQLite）+ schema.postgres.prisma + postgres/ 53 份增量 SQL
├─ components/           React 组件
├─ desktop/              Tauri 2 桌面端（Rust，版本 1.2.21）
├─ extension/            Chrome MV3 采集助手（版本 1.2.21）
├─ worker.ts             BullMQ 消费者 + cron 注册（独立进程）
├─ connector.ts          飞书长连接（整机版独立进程）
├─ publisher.ts          本机发布器/浏览器执行体（整机/私有化，独立进程）
├─ mcp-server.ts         MCP 薄代理（stdio → /api/v1）
├─ middleware.ts         边缘中间件：cookie 存在性拦截 + 公开路径白名单
├─ deploy/  scripts/     三形态部署脚本、打包、备份、preflight
└─ docker-compose.yml    SaaS 编排：web / worker / redis / proxy(nginx) / certbot / rsshub / dailyhot / xray
```

独立进程共 5 类：Next web、worker（`BEACON_QUEUE=bullmq` 时）、connector（整机飞书 WS）、publisher（本机浏览器）、mcp-server（按需拉起）。重写时须逐个有对应物或明确退役，不能只换 web。

### 1.3 接口清单

#### A. HTTP API 路由：44 个 `route.ts`、58 个导出 handler

按调用方分组（方法以盘点时代码为准）：

| 分组 | 路径 | 方法 | 鉴权 |
|---|---|---|---|
| 健康 | `/api/health` | GET | 公开 |
| 登录回调 | `/api/auth/wechat/{redirect,callback}`、`/api/auth/weibo/{redirect,callback}`、`/api/auth/oa/feishu/{redirect,callback}`、`/api/auth/oa/magic`、`/api/auth/local/magic` | GET | 票据/ OAuth 自守卫 |
| 机器人 webhook | `/api/bot/{feishu,dingtalk,wecom,wechat-kf}/events/[key]` | GET/POST | 路径 key + 平台签名 |
| 插件/桌面采集 | `/api/ingest/{competitor,competitor/list,self,self/accounts,inspiration,analyze,questions,parser,recipe,tasks,executor,assistant,version}` | GET/POST | `x-beacon-ingest-token`（工作区采集令牌） |
| 发布回执 | `/api/publish/tasks`、`/api/publish/receipt` | GET/POST | 同上令牌 |
| 对外 API | `/api/v1/runs`、`/api/v1/runs/[id]`、`/api/v1/browser-tasks`、`/api/v1/browser-tasks/[id]` | GET/POST/DELETE | Bearer `ApiToken`（仅企业版） |
| 支付 | `/api/pay/notify`、`/api/pay/refund-notify`、`/api/internal/pay/refund` | POST | 微信支付验签 / `BEACON_ADMIN_TOKEN` |
| 流式 | `/api/chat/stream`、`/api/studio/draft/stream`、`/api/cover/generate`、`/api/video/analyze` | POST（SSE） | 会话 cookie |
| 浏览器中继 | `/api/browser-op/relay` | GET/POST | 会话 |
| 其他 | `/api/account/export`、`/api/media/[id]`、`/api/runs/active`、`/api/track` | GET/POST | 会话 / 匿名+限流（track） |

完整逐条清单见附录 A。新增公开路径必须同步改 `middleware.ts` 的 `PUBLIC_PATHS`——这是已有多次线上事故的教训点，Go 侧须保留等价白名单并加守卫测试。

#### B. Server Actions（网页主接口，比 REST 大得多）

- 54 个含 `'use server'` 的文件、约 **250 个导出 async 函数**（`act*` 命名），分布在 `(app)/` 各页面、`settings/`、`studio/`、`workflows/`、`(ops)/ops/`、`login/`、`setup/`。
- 协议本质：浏览器 POST 到**页面 URL**、带 `Next-Action` 头，不是稳定 REST 契约；入参/返回类型只存在于 TS 类型里。
- 页面首屏数据同样不走 API：27+ 个 `page.tsx` 直接 `import` `lib/` 并查 Prisma。**即网页 = 前端 + BFF + 业务层三合一**。

#### C. 页面路由

45 个 `page.tsx`：工作台 27（today/assistant/studio/topics/publish/data/skills/workflows/settings 等）、运营 7、公开 8、登录/装机 3。另有 `next.config.mjs` 三条永久重定向（`/inspiration`、`/advisor`、`/genes` 并页）。

### 1.4 数据库与依赖

| 项 | 现状 |
|---|---|
| ORM | Prisma 5.22（`@prisma/client`），`lib/db.ts` 单例 |
| 模型 | **87 个 model**（双 schema 同步维护：SQLite 版 + Postgres 版） |
| SaaS/private | Postgres（火山 Supabase，`schema=beacon`）+ `prisma/postgres/` 53 份增量 SQL（pgvector、RLS、租户隔离） |
| appliance/dev | SQLite 单文件 + 进程内队列（不能有第二个写进程） |
| 队列 | BullMQ 5 + ioredis（SaaS，`beacon-jobs`/`beacon-agent` 双队列）；整机为进程内调度 |
| 关键依赖 | `next 15.2.3`、`react 19`、`zod`、`@larksuiteoapi/node-sdk`、`nodemailer`、`bullmq/ioredis`、`playwright-core` |
| 配置 | env 驱动；变量名清单见附录 B（**只列名，未读取任何 `.env` 真实值**，盘点只读了 `.env.example` / `.env.production.example`） |
| 会话 | cookie `beacon_session`（90 天）+ `beacon_account`；`lib/auth.ts`/`lib/session.ts`；RBAC 在 `lib/rbac.ts`、租户隔离 `lib/tenant-rls.ts` |

数据要点：多租户（Tenant/Workspace/Member）、AgentRun/Step/Artifact、BrowserTask、PublishTask、Workflow、支付订单、LlmCallLog 等都在同一库。Go 化时**第一期不迁数据、不改 schema**，只换访问方。

### 1.5 客户端与后端调用关系

| 客户端 | 形態 | 调后端的方式 | 契约稳定性 |
|---|---|---|---|
| 网站（同仓 Next） | 浏览器 | RSC 首屏直查 DB + Server Actions + 少数 `/api/*`（SSE 流式） | **不稳定**：TS 类型耦合，无公开契约 |
| 浏览器扩展 `extension/` | MV3，SW + content scripts | `fetch {host}/api/ingest/*`、`/api/publish/*`，头 `x-beacon-ingest-token`；host 可配置（多后端） | **稳定**：路径+JSON+令牌头已固化 |
| 桌面端 `desktop/` | Tauri 2 / Rust | executor 轮询 `/api/ingest/tasks`、取脚本 `/api/ingest/executor`、回执 POST tasks；界面内嵌本机 web | **稳定**：同上令牌面 |
| 机器人 | 飞书/钉钉/企微/微信客服 | SaaS 走 webhook `/api/bot/*/events/[key]`；整机走 connector 长连接直连 `lib/bot/router` | 中：事件格式由平台定 |
| MCP 客户端 | stdio 薄代理 | 转发 `/api/v1/*`，Bearer 令牌 | **稳定** |
| publisher | 本机 Node | 领 BrowserTask 队列/接口，与插件同队列乐观锁 | 中 |
| 第三方回调 | 微信支付、OAuth | `/api/pay/notify` 等，验签自守卫 | **稳定且不可随意改** |

结论：**扩展、桌面、MCP、支付回调的契约必须原样保留**；网站是唯一可以“连前端一起改”的面，但成本最高。

### 1.6 线上是否在跑（仅文档/脚本判断，未连线上）

- 代码与文档指向 SaaS 线上 `beacon.iyunci.cn`，`docker-compose.yml` 定义 web+worker+redis+nginx+certbot 常驻编排，`deploy/` 有三形态安装/更新脚本，`public/downloads/` 有桌面 1.2.21、整机 1.3.72 等分发包，CHANGELOG 更新到 1.3.85。
- **本次未向线上发任何请求、未 SSH、未改任何配置**，因此只能表述为“从仓库证据看线上在持续运营”，运行态（容器存活、流量、队列积压）不在本次盘点范围内，需另行授权后用只读方式确认。

---

## 2. Go 重写方案

### 2.1 目标目录

推荐**同仓库新建**，不另开仓库、不在原地改：

```
beacn/
├─ backend-go/            # 新建，Go module: beacn（或 iyunci.cn/beacon）
│  ├─ cmd/server/         # 入口：serve / migrate / healthcheck（仿 cube cmd/server）
│  ├─ cmd/worker/         # 二期：队列消费者
│  ├─ internal/api/       # 路由与 handler（仿 cube internal/api）
│  ├─ internal/config/    # env 读入（变量名与现网一致）
│  ├─ internal/db/        # 数据访问
│  └─ internal/...        # auth / ingest / pay / bot 等按域拆分
├─ app/ lib/ ...          # 现有 Next，原封不动，直到对应面被接管
```

理由：同仓可共用 Prisma schema 作数据契约、共用 tests 做契约对账、一次提交能同时改“Go 实现 + Next 退役”；另开仓库会复制配置/类型且灰度时版本对不齐。目录名用 `backend-go` 而非 cube 的 `backend`，是避免与未来 Next 拆分混淆；若追求与 cube 命名一致，也可用 `backend/`——二选一，定了不要改。

### 2.2 框架选型（与 cube 一致优先）

| 层 | 选型 | 理由 |
|---|---|---|
| HTTP | Go 标准库 `net/http` + 自研轻路由（`r.add("GET", path, handler)`，支持 `:id` 参数、中间件链、限流标记） | 与 cube `internal/api/routes.go` 完全同构；团队已有心智与测试模式；零框架升级风险 |
| 语言版本 | Go 1.26（随 cube `go.mod`） | 与 cube 对齐，工具链统一 |
| 依赖政策 | 尽量只用标准库 + 公司公共包（`iyunci.cn/account` 的 jose/jsonx，如需）；`go mod vendor` 提交 | cube 现行规范；服务器构建不联网 |
| 数据访问 | 见 §2.3 二选一 | — |
| 配置 | 标准库读 env，变量名与现网 1:1 对应，启动时校验缺失即 fatal | 与 cube `config.Load` 一致；不引入 viper 等 |
| 日志/观测 | 标准库 `log/slog`，字段与现 `lib/logger` 对齐（requestId/service/release） | 切换期双跑时能按同一字段聚合 |
| 测试 | 标准库 `testing` + 契约快照（录制的请求/响应 JSON） | cube 已有 pglite 模式可借鉴 |

**明确不用**：Gin/Echo/Fiber（与 cube 不一致、引入中间件生态绑定）、GORM（Beacon 查询以多租户+裸 SQL+RLS 为主，ORM 帮不上还遮住 SQL）、重型 DI/脚手架。

### 2.3 数据访问：两个选项（须拍板）

- **选项 A（推荐一期）：Go 直连同一 Postgres，直写 SQL。** 用 `database/sql` + pgx 驱动（这是对“零第三方”的一处显式例外，需在 go.mod 注释说明）。优点：与 Prisma 共库最直接、事务/行锁语义可控、SSE 与长任务不绕 HTTP；缺点：87 个模型的查询要逐条手写，先挑被接管接口用到的表（IngestToken/Workspace/BrowserTask/AgentRun 等约 15 张）。
- **选项 B（仿 cube）：把业务写成 Postgres SQL 函数，Go 只调 PostgREST RPC。** 与 cube 完全一致、多步写入单函数单事务；但 Beacon 现有逻辑在 TS 里极厚（agent/bot/llm 编排），把它们下沉成 SQL 函数等于另一种重写，一期不适合。可在二期对支付兑现等强事务场景局部采用。
- **整机 SQLite**：Go 标准库无 SQLite 驱动；`modernc.org/sqlite`（纯 Go、重）或 cgo 的 `mattn/go-sqlite3`（构建链复杂）。**建议整机版第一期不换 Go**，待 SaaS 面稳定后再单独评估，或整机只跑 Go 的无 DB 子集（executor 侧）。

一期定版建议：**A 为主，B 只用于新增的强事务写**。Prisma schema 继续作“表结构单一事实来源”，Go 侧不跑迁移、不改表。

### 2.4 接口兼容策略

原则：**路径、方法、请求头、JSON 字段、错误码、HTTP 状态码默认全不变；客户端零改动优先。**

#### 可保持不变（Go 原样复刻，客户端不改）

| 接口面 | 保持点 |
|---|---|
| `/api/health` | 路径与返回体 |
| `/api/ingest/*`（13 条） | 路径、方法、`x-beacon-ingest-token`、`x-beacon-ingest-kinds`、JSON 字段（含历史怪字段名，不“顺手规范化”） |
| `/api/publish/tasks`、`/api/publish/receipt` | 同上 |
| `/api/v1/runs`、`/api/v1/browser-tasks`（含 `[id]`） | Bearer 语义、RBAC 结果、确认闸状态机、错误体 |
| `/api/pay/notify`、`/api/pay/refund-notify`、`/api/internal/pay/refund` | 验签/解密/应答格式一字不改；这是资金面，须逐字节对账测试 |
| `/api/bot/*/events/[key]` | 平台事件验签与应答（含微信 GET 校验） |
| `/api/auth/*` 回调 | 重定向链与 cookie 名（`beacon_session`）、票据一次性语义 |
| `/api/track`、`/api/media/[id]`、`/api/account/export`、`/api/runs/active` | 路径与语义 |
| SSE 三条（chat/studio/cover/video） | 路径与 `text/event-stream` 事件格式；Go 用 `http.Flusher` 实现，注意代理缓冲头 |

#### 必须改（无法靠 Go 复刻 Next 协议）

| 面 | 为什么必须改 | 改法 |
|---|---|---|
| 全部 Server Actions（约 250 个） | Next 私有协议（POST 页面 URL + `Next-Action`），Go 无法也不应仿造 | 逐域改成显式 REST（如 `POST /api/app/studio/drafts`），前端改为 fetch 调用；按页面分批，每批前后端同发 |
| RSC 首屏直查 | 页面在服务端直接查 DB，没有 HTTP 契约 | 前端改走 Go API，或保留 Next 做 BFF 转调 Go（二期过渡） |
| `middleware.ts` 拦截 | Next 边缘中间件 | 迁到 nginx/Go 中间件，白名单逐条对账 + 守卫测试 |

过渡形态允许长期共存：**Next 管页面与未迁 Action，Go 管已迁 API**，同域名下按路径分发。

### 2.5 分期路线（绞杀者）

- **第 0 期（地基，估算 1–2 人周）**：`backend-go/` 骨架、config、slog、健康检查、与 Next 相同的 cookie/令牌校验只读实现；CI 里加契约录制（对测试环境录 `/api/ingest/*`、`/api/v1/*` 的请求-响应快照）。
- **第 1 期（无状态对外面，估算 4–6 人周）**：Go 接管 health/ingest/publish/version/v1 只读 + BrowserTask 领取/回执。与 Next **共库双跑**，nginx 按路径切 5%→50%→100%，出问题切回 Next。
- **第 2 期（写与回调，估算 4–8 人周）**：支付回调、bot webhook、track、media、account/export。支付须先在沙箱/小额真实单做逐字节对账，再切流；bot 先切一个平台（飞书）试点。
- **第 3 期（流式与队列，估算 6–10 人周）**：SSE 三条、worker 的 BullMQ 消费（Go 侧可用 Redis 直接实现等价消费者，或保留 Node worker 只换 web）。这是风险最高的一期，可独立延期。
- **第 4 期（网页去 Next 化，估算 3–5 人月）**：按页面把 Server Actions 改 REST，前端可保留 React 但脱离 Next，或继续用 Next 只做静态壳。**此期立项前须单独评审**——它本质是前端改造，不是后端重写。
- **整机版**：不在上述期内；待 SaaS 稳定后评估 SQLite 方案与 connector/publisher 的 Go 等价物。

### 2.6 数据迁移与灰度/回滚

- **数据迁移：一期不迁。** Go 与 Next 共用同一 Postgres（同 schema、同表），无双写、无 ETL。Prisma 继续负责迁移；Go 上线不跑任何 DDL。若二期采用 SQL 函数（选项 B），函数以新增方式上线、旧路径可随时弃用。
- **灰度**：nginx 按路径前缀分流（`/api/ingest/`、`/api/v1/` 先行），再按比例（header/cookie 粘性或权重）；整机/private 不在灰度范围。每个接口面保留“Next / Go”一键开关（nginx include 文件切换，不改代码）。
- **回滚**：因为共库且 Go 一期不写新表结构，回滚 = 把路径切回 Next，分钟级。支付/bot 这类回调面回滚须注意平台重试语义（微信回调重发、飞书重推），Go 侧必须先实现幂等键（沿用现有 WxPayNotifyLog 等表），再谈切流。
- **双跑校验**：影子流量只用于只读接口（ingest/version、competitor/list、v1 GET）；写接口禁止影子双写，用契约快照 + 回放测试替代。
- **会话兼容**：Go 必须能验现有 `beacon_session`（同一 DB 的 AuthSession 表），用户切换期间不掉登录；新旧 cookie 名、TTL、Secure 规则不变。

### 2.7 风险清单

| 风险 | 级别 | 缓解 |
|---|---|---|
| Server Actions 无契约文档，行为藏在 TS 类型与页面逻辑里 | **高** | 第 4 期前先补“Action 清单 + 入参/返回快照”盘点；未补齐不启动网页迁移 |
| 支付回调验签/兑现差一字节就资损 | **高** | 逐字节对账、沙箱+小额验证、幂等、最后切流、保留 Next 随时切回 |
| SSE 长连接在 nginx/Go 下的缓冲与超时 | 中 | 早期压测三条流式；关代理缓冲、设心跳 |
| BullMQ 任务格式与 Node worker 的兼容 | 中 | 一期保留 Node worker；Go 只做 HTTP 面 |
| 87 模型手写 SQL 漏掉租户/RLS 条件 | **高** | 每条查询过“租户隔离”评审清单；复用 `tenant-rls` 的条件模板；加跨租户负例测试 |
| 整机 SQLite 在 Go 下无轻量驱动 | 中 | 整机版延期；不让它阻塞 SaaS Go 化 |
| 双 schema（SQLite/Postgres）继续漂移 | 低 | Go 只认 Postgres；SQLite 面暂留 Next |
| middleware 公开路径漏登记（历史事故型） | 中 | 白名单从现 `PUBLIC_PATHS` 逐条搬 + 守卫测试全量覆盖 |

---

## 3. 明确不做的事（本方案边界）

- 不部署、不切流量、不改线上配置、不连线上打请求（本次盘点亦未做）。
- 不改客户端（扩展/桌面/MCP）已固化的接口字段，哪怕字段命名不理想。
- 一期不迁数据库、不改表结构、不换队列系统、不动三形态能力矩阵（`lib/edition.ts`）。
- 第 4 期（网页去 Next）未单独立项评审前，不启动。

---

## 附录 A：API 路由逐条（44 个 route.ts）

```
GET        /api/account/export
GET        /api/auth/local/magic
GET        /api/auth/oa/feishu/callback        GET /api/auth/oa/feishu/redirect
GET        /api/auth/oa/magic
GET        /api/auth/wechat/callback           GET /api/auth/wechat/redirect
GET        /api/auth/weibo/callback            GET /api/auth/weibo/redirect
POST       /api/bot/dingtalk/events/[key]
POST       /api/bot/feishu/events/[key]
GET|POST   /api/bot/wechat-kf/events/[key]
GET|POST   /api/bot/wecom/events/[key]
GET|POST   /api/browser-op/relay
POST       /api/chat/stream                    (SSE)
POST       /api/cover/generate                 (SSE)
GET        /api/health
POST       /api/ingest/analyze                 POST /api/ingest/assistant
GET|POST   /api/ingest/competitor              GET  /api/ingest/competitor/list
GET        /api/ingest/executor
POST       /api/ingest/inspiration
GET|POST   /api/ingest/parser
POST       /api/ingest/questions
GET|POST   /api/ingest/recipe
GET|POST   /api/ingest/self                    GET|POST /api/ingest/self/accounts
GET|POST   /api/ingest/tasks
GET        /api/ingest/version
POST       /api/internal/pay/refund
GET        /api/media/[id]
POST       /api/pay/notify                     POST /api/pay/refund-notify
POST       /api/publish/receipt                GET  /api/publish/tasks
GET        /api/runs/active
POST       /api/studio/draft/stream            (SSE)
POST       /api/track
GET        /api/v1/browser-tasks/[id]          GET|POST /api/v1/browser-tasks
GET|DELETE /api/v1/runs/[id]                   GET|POST /api/v1/runs
POST       /api/video/analyze                  (SSE)
```

Server Actions：54 个文件、约 250 个导出函数（`(app)/actions.ts`、`assistant/`、`studio/`、`workflows/`、`settings/` 十余个、`topics/`、`data/`、`billing/`、`publish/`、`(ops)/ops/` 等），逐个清单须在第 4 期立项时另行导出。

## 附录 B：配置变量名（仅名，无值）

来自 `.env.example` 与 `.env.production.example`：
`DATABASE_URL`、`REDIS_URL`、`BEACON_EDITION`（代码内）、`BEACON_ENV`、`BEACON_PUBLIC_URL`、`BEACON_SITE_URL`、`BEACON_MASTER_KEY`、`BEACON_ADMIN_TOKEN`、`BEACON_HEALTH_TOKEN`、`BEACON_QUEUE`、`BEACON_SERVICE`、`BEACON_RELEASE`、`BEACON_LOG_LEVEL`、`BEACON_QUOTA_ENABLED`、`BEACON_TRUSTED_PROXY_HOPS`、`BEACON_WORKER_CONCURRENCY`、`BEACON_AGENT_CONCURRENCY`（代码内）、`BEACON_DEFAULT_LLM_{API_KEY,BASE_URL,MODEL}`、`BEACON_IMAGE_LLM_*`、`BEACON_ANTHROPIC_API_KEY`、`BEACON_EMBED_{API_KEY,BASE_URL,MODEL}`、`BEACON_{TIKHUB,NEWRANK,TWITTERAPI}_KEY`、`BEACON_YOUTUBE_API_KEY`、`BEACON_{DAILYHOT,RSSHUB}_BASE_URL`、`BEACON_SMS_VENDOR`、`BEACON_VOLC_SMS_*`、`BEACON_PAY_VENDOR`、`BEACON_WXPAY_{APPID,MCHID,SERIAL_NO,PRIVATE_KEY,PUBLIC_KEY,PUBLIC_KEY_ID,NOTIFY_URL,REFUND_NOTIFY_URL}`、`BEACON_SENTRY_DSN`、`BEACON_OPS_WEBHOOK`、`BEACON_OPS_WORKSPACE_ID`、`BEACON_CS_{EMAIL,WECHAT}`、`BEACON_BILIBILI_ENABLED`、`BEACON_AIGC_PRODUCER`、`BEACON_EXT_STORE_CHROME`、`NEXT_PUBLIC_AIGC_PRODUCER`。
Go 侧 config 应 1:1 沿用这些名字，避免双份配置。

## 附录 C：盘点方法与证据

- 机器：Mac mini `/Volumes/aiyafun`，`find -iname "*beacon*" -o -iname "*beacn*"` 定位主仓库。
- 命令均为只读：`ls/find/grep/cat/head/wc/du/git log/status`；未读任何 `.env`（只读 `*.example` 的变量名）、未发线上请求、未执行脚本、未改文件（除新建本文档）。
- cube 对照：`/Volumes/aiyafun/cube/backend/go.mod`（Go 1.26、仅标准库+公司公共包）、`internal/api/routes.go`（自研路由）、`internal/db`（PostgREST RPC/SQL 函数）、`cmd/server`（serve/migrate/healthcheck）。

---

## 实施进度（2026-10-17 开工，分支 beacon-go-rewrite，未部署未切流）

### 已完成：第 0+1 期框架（backend-go/）
- 目录：`backend-go/{cmd/server, internal/{config,httpx,apierr,auth,store,api}}`，模块 `iyunci.cn/beacon`，Go 1.26 口径（本机 go1.27.1 验证）。
- 框架：标准库 net/http + 自研轻路由（`Add(method, "/api/v1/runs/{id}", h)`，仿 cube）；中间件 RequestID/Recover/slog AccessLog；统一 JSON `{ok,...}`。
- config：只读与 TS 同名变量（DATABASE_URL/BEACON_EDITION/BEACON_ENV/BEACON_HEALTH_TOKEN/BEACON_SITE_URL 等），不输出值；`APIEnabled()=edition!=saas`、`PaymentEnabled()=edition==saas` 与 TS 矩阵一致。
- 数据：直连同一 Postgres，唯一第三方驱动 `github.com/jackc/pgx/v5`（含其传递依赖）；不迁数据、不改 schema；Prisma 的 `?schema=` 转 search_path。SQLite(file:) 明确报错（一期整机暂留 Next）。
- 鉴权：① `x-beacon-ingest-token`：SHA256 哈希查 IngestToken → 明文兜底 → Workspace.ingestToken legacy，已吊销直接拒（顺序同 TS）；② Bearer `bck_`：查 ApiToken+Member 状态+最早工作区/账号；③ 健康详情 token 常量时间比较；④ 签名：HMAC-SHA256 已实现并单测，微信支付 RSA 仅结构校验、未配置/未迁时 fail-closed（绝不假装验签通过）。
- 无 DB 时内存 store 仅供冒烟（启动有 WARN），不得作生产数据源。

### 第一批对外接口：已接管（有 Go 实现 + 契约单测）
| 接口 | 状态 | 备注 |
|---|---|---|
| GET /api/health（+ /healthz 别名） | ✅ 已接管 | 无 token 只回 {status,ts}，有 token 才给 checks，与 TS 一致 |
| GET /api/ingest/version | ✅ 已接管 | 读 downloads manifest；本机无 manifest 时字段 null（同 TS） |
| GET /api/ingest/competitor | ✅ 已接管 | 令牌握手回工作区名，401 文案与 TS 常量一致 |
| GET /api/ingest/competitor/list | ✅ 已接管（待对齐项） | 字段 {ok,workspace,competitors[]} 已对齐；`url` 暂 null、`viaRecipe` 暂 false，`collectable` 已按 TS 平台集计算——切流前须补 competitorHomeUrl/配方平台集 |
| GET /api/ingest/self/accounts | ✅ 已接管 | 只回 id/name/platform/handle/status |
| GET /api/ingest/tasks | ✅ 简化接管 | 领取一条 pending 置 claimed+15min 租约，回 supports:["need_login"]；完整 kinds 过滤/乐观锁/target 拼装未迁 |
| GET /api/publish/tasks | ✅ 已接管 | 30min 租约领取、channel=extension、extra 解析 tags/topics/firstComment |
| POST /api/publish/receipt | ✅ 已接管（简化） | 状态白名单 filled/published/failed/skipped，400/404 与 TS 一致；TS 的 warnings 细节未迁（暂回空数组） |
| GET /api/v1/runs | ✅ 已接管 | 答案截断 200 字+…；limit 暂固定 10（TS 支持 ?limit= 1..30，二期补） |
| GET/DELETE /api/v1/runs/{id} | ✅ 简化接管 | DELETE 直接置 cancelled；TS 的 steps/needsConfirm/waitingFor 未迁（steps 暂空） |
| GET /api/v1/browser-tasks/{id} | ✅ 简化接管 | open_and_read 的 read 正文节选未迁 |

### 已建 stub（注册路由、先验鉴权、明确 501 `code:not_migrated`，不假装成功）
- POST /api/ingest/competitor（写库编排）、POST /api/ingest/self、POST /api/ingest/self/accounts（建号）、POST /api/ingest/tasks（交活/need_login 旁路）、GET /api/ingest/executor（脚本分发）、POST inspiration/analyze/assistant/questions、GET|POST parser/recipe。
- POST /api/v1/runs（Agent 执行引擎）、POST|GET /api/v1/browser-tasks（派活 vet 闸）。
- 支付：POST /api/pay/notify、/api/pay/refund-notify、/api/internal/pay/refund —— saas 下未迁回 503 `{code:"FAIL"}` fail-closed，企业版 404；RSA 验签+APIv3 解密+兑现事务二期整体迁，**切流前禁止把回调指到 Go**。
- Bot webhook：feishu/dingtalk/wecom/wechat-kf 的 GET|POST events/{key} 均 501（验签/解密/router 未迁）。
- SSE：POST /api/chat/stream、/api/studio/draft/stream、/api/cover/generate、/api/video/analyze 均 501（二期用 http.Flusher 迁，须压测代理缓冲）。

### 第二批选域（已选：数据抓取 ingest 域）
选 ingest 而非站点/文章的理由：调用方（扩展/桌面执行器）契约最稳定、已有一半只读面接管、写面边界清晰（lib/ingest/* + lib/browser-task/*）。范围：competitor 入库、own-post 回填、parser/recipe、executor 脚本分发、tasks 交活状态机，预计须逐个移植 TS 的 zod schema 与守卫（平台白名单、readCount 口径、租户隔离）。
**网页改造范围**：ingest 域不涉及网页 Server Actions，Next 网页可原样保留、零改动。后续站点/文章域才涉及 Server Actions→REST；届时 Next 有两条路——(a) 保留 Next 只做页面壳、数据改 fetch Go REST；(b) 页面也迁走。建议在 ingest 域完成前不启动 (a)/(b) 决策，先用本域验证共库双跑。

### 未迁数据域
agent 执行引擎、llm 网关、bot router、pay 兑现、workflow、studio/advisor 等全部业务域、队列 worker、connector/publisher/mcp 的 Go 等价物、整机 SQLite、Server Actions（约250个）与 RSC 页面。

### 本地自测（2026-10-17）
- Go：`go vet ./...` ✅、`go build ./...` ✅、`go test ./...` ✅（internal/api 契约测试 7 组：health 形状/ingest 401 与握手/publish 流程/v1 Bearer 与 saas 404/支付与 bot fail-closed；internal/auth HMAC+哈希）。
- 冒烟：内存 store 起服务 :3071，/api/health 200、/api/ingest/version 200、ingest 无令牌 401、bot stub 501 均符合预期；冒烟后已停进程。
- 契约一致性方法：以 TS route 源码为样本逐字段比对（health 详情门、401 文案、publish 状态白名单、v1 答案截断与 saas 404），已写入 Go 单测；尚无真实 Postgres 样本库做新旧同输入对比——需 boss 提供本地/测试库连接（不要用生产）后补一轮回放。
- TS 旧测试：**未能跑**。仓库无 node_modules，`npx vitest` 拉的是临时 vitest 且缺 `vitest/config` 直接启动失败；未执行 `npm ci`（避免本轮大改工作区）。待允许装依赖后跑 `tests/api/health.test.ts`、`v1-runs.test.ts`、`ingest/*` 对照。

### 进度更新 2026-10-17（二）：ingest 写域核心已迁
- ✅ POST /api/ingest/competitor 入库：平台/长度校验、未建档 404 `not_found`、未订阅 403 `not_subscribed`、autoSubscribe 闸、CompetitorAccount+WatchlistItem、作品 ON CONFLICT upsert + metrics 合并（新键覆盖、旧键保留）+ PostMetricSnapshot。**未迁闸**：DataRemovalRequest 停采、工作区 automationConfig 开关、followers 健康/量级闸、CollectionRun 台账、competitor daily 统计——切流前必补，已在代码注释标明。
- ✅ POST /api/ingest/tasks 交活状态机：先验 claimed+持有者（409 不入库，同 TS 2026-09-04 审计）、只认显式 ok=true、成功→done（result 截 500）、失败按 kind 可重试表+attempts<3 回 pending、含「不认识」判死、data/parsed 先落 resultData。**未迁**：need_login 旁路（501）、parsed 的 ingestParsed 分发落库、通知/wake 叫醒、attemptLog/退避分钟。
- ✅ POST /api/ingest/self/accounts 建号：去重（platform+handle）、30 上限、空人设种子语义（PG 版待与 actCreateAccount 种子逐字段对齐）。
- 契约测试：ingest_write_test.go 3 组（入库闸与二次合并、交活 done/409/可重试回 pending/need_login 501、建号去重），全过。

### 进度更新 2026-10-17（三）：bot webhook 验签层 + SSE 框架
- ✅ 飞书：inboundKey 反查、停用 ack、encrypt 解密（AES-256-CBC 同 TS）、url_verification 握手、Verification Token、X-Lark-Signature 验签（sha256(ts+nonce+key+body) 定长比较，与 TS 逐字节一致）、非文本事件 ack。验签通过后 handleInbound（对话路由/图片回填/去重/通知）**未迁，明确 501**。
- ⚠️ 企微/微信客服：GET echostr 已回，WXBizMsgCrypt 验签/解密未迁（501）；钉钉验签未迁（501）。
- ⚠️ PG 版 LookupIntegration 只读集成行，secretsEnc 解密（BEACON_MASTER_KEY 的 AES 格式需对 TS lib/crypto 逐字节移植）未迁——补齐前 bot 强校验会弱化，**不得切 bot 流量**，已在代码注释标明。
- ✅ SSE：WriteSSE（Flusher、心跳位、data: 帧+[DONE] 与 TS 形状一致）框架就绪；四条 SSE 路由因 LLM 网关未迁继续 501，不假流。
- 测试：bot_test.go（飞书握手/token 401/未知 key 404/验签通过→501/验签失败 401、企微 echostr、SSE 501），全过。

### 进度更新 2026-10-17（四）：支付回调 /api/pay/notify 已迁
- ✅ 密码学：RSA-SHA256 验签（message=ts\n+nonce\n+body\n）、AES-256-GCM 解密（authTag 验、nonce 透传长度）——与 TS sign.ts 逐项对齐，篡改密文必失败已单测。
- ✅ 回调主链：企业版 404、未配置 503、serial 不符 401、验签失败 401、非 TRANSACTION.SUCCESS 204、解密失败 400、mchid 纵深校验、WxPayNotifyLog 幂等（重复已处理 204、重复未完成继续兑现）、兑现金额闸（不符标 failed 并 204 收下）、兑现出错 500 让微信重发。
- ✅ 兑现：Tenant 行锁、computeGrant 三情形（fresh/renew/升档残值折算，定价 personal 12900/byok 6900 分，买断 1188 月）、订单条件写 claimed（count=0 判已兑现）——PG 与内存版均实现。
- ❌ 未迁：refund-notify/internal refund（仍 stub）、下单/查单兜底/退款、重复 transactionId 唯一索引兜底的 PG 错误码细分。逐字节对账：已用自签 RSA+自加密样本做全链回放（204/重复/金额闸/企业版404），**未用真实微信样本、未连生产**，切流前须拿一笔脱敏真实回调原文再回放。

### 进度更新 2026-10-17（五）：队列/worker 与进程
- ✅ internal/jobs：定时表登记（10 条与 TS SCHEDULES 对齐）、5 字段 cron NextCron（*/n、列表、范围）+ 单测、Queue 接口 + MemoryQueue、RedisQueue（标准库 RESP 的 LPUSH/RPOP）。**明标：这不是 BullMQ**（Streams+Lua 未复刻），Go/TS worker 不得同时消费同一队列；TS 的 20+ job handler 未迁，worker 只登记时刻不假装执行。
- ✅ cmd/worker：每分钟跑 BrowserTask 维护（租约到期 attempts>=3 判死、否则放回 pending、pending 过期判 expired，PG+内存双实现）。
- ✅ cmd/mcp：Go 版 MCP 薄代理完整实现（initialize/tools/list/tools/call，7 个工具同 TS，无 confirm 工具，转发 /api/v1）；stdio 冒烟已验 initialize/tools/list。
- ⚠️ cmd/connector：等效替代结论——飞书 WS 长连接协议未迁，二进制只做形态检查后明确退出（appliance 继续跑 TS connector.ts），不假装在线。
- ⚠️ cmd/publisher：安全子集——只读连通自检（version+令牌握手，不领活），浏览器填充需 Playwright 等价驱动，未迁前继续 TS publisher.ts。

### 进度更新 2026-10-17（六）：网页域盘点 + 首个域（通知）REST 化完成
**Server Actions 全量盘点**：50 个 `'use server'` 文件、250 个导出函数（本轮实测 `grep`）。按域：根 actions 17、studio 28（actions+cover+illustration）、settings 44（主 actions 16+bot 10+chatgpt 5+其余）、workflows 25、skills 16、assistant 7、persona 10、topics 8、data 6、advisor 6、members 6、billing 5、publish 5、competitors 4、compliance 7、images 4、runs 11、ops 14、login/setup/legal 8、其余小域若干。
**结论**：Next 网页**继续保留**（至少中短期）。理由：250 个 Action 背后是 RSC 首屏直查 + TS 类型耦合，全量改 REST 是数人月工程且与后端 Go 化可解耦；正确节奏是逐域「Go REST + 组件双路（env 开关、失败回退 Server Action）」，切流靠 `NEXT_PUBLIC_BEACON_GO_API` 一个 env，不用改代码发版。域清完后 Next 只剩页面壳，届时再评估是否去掉 Next。

**首个完成域：通知（notification）**
- Go：`GET /api/app/notifications`（列表+未读数，memberId 定向过滤同 TS）、`POST /api/app/notifications/read`（单条/全部已读）;会话鉴权 beacon_session cookie → AuthSession→Member→最早工作区→账号（preferred cookie 优先），未登录 401。未迁：会话滑动续期写库。
- 前端：`components/NotificationBell.tsx` 已改双路——配 `NEXT_PUBLIC_BEACON_GO_API` 走 Go REST（credentials include），失败/未配回退原 `actMarkNotificationsRead`。原 Server Action 保留不删（回退路）。
- 其余 49 个文件全部仍为 Server Action（stub 状态即“未迁”），按域排队：settings/api-token（2 函数，最小）→ extension/desktop → members/billing → data/topics → studio/workflows/skills → assistant/agent（最大、最晚）。

### TS 测试说明（本轮）
仓库仍无 node_modules，TS 测试与 typecheck 均无法跑（原因同前：未执行 npm ci）。Go 侧改动不依赖 TS 构建；NotificationBell 的 TS 改动已做语法自检（括号/导入未动原 Action），待装依赖后须补 `tsc --noEmit` 与 tests 相关子集。

### 进度更新 2026-10-17（七）：新旧性能实测已完成
- 已用同一本地 Postgres + 同批种子、两边生产形态实测 5 个已迁接口（详见 `docs/Beacon新旧性能对比.md`）：单请求延迟 Go 约快 4.4–7.8×，并发 QPS 约 4–6×（客户端约 2 万 QPS 见顶），空载 RSS TS 约 292MB vs Go 约 14.8MB，启动 TS 约 0.76s vs Go 约 0.033s。全部为实测，第一轮因客户端临时端口耗尽作废并已在报告注明。
- TS 侧本轮已真实跑起：`npm ci` 实测 10.95s/475MB（此前“无 node_modules 跑不了”的限制解除）；注意 node_modules/.next 为本地产物，不进 git。

### 进度更新 2026-10-18（八）：settings/api-token + members 全域、billing 只读、bot secrets 解密
- ✅ **settings/api-token 域完成**：Go `GET /api/app/settings/api-tokens`（列表，只回 prefix 前12位+…）、`POST /api/app/settings/api-tokens`（签发，`bck_`+24字节 base64url、label trim 后 40 rune 截断、空名「未命名」、明文只回这一次）、`POST /api/app/settings/api-tokens/revoke`（带 memberId 限定，重复/他人吊销回 `{ok:false}`）。会话鉴权、SaaS 签发闸文案、演示租户 403（`DEMO_READONLY`）与 TS `api-token-actions.ts`/`lib/api/token.ts` 对齐；前端 `ApiTokenCard.tsx` 已改双路（配 `NEXT_PUBLIC_BEACON_GO_API` 走 Go、失败回退 Server Action）。契约测试覆盖：签发形状、列表不泄明文、新令牌 Bearer 立即可用、吊销后 Bearer 立即 401、SaaS 文案。
- ✅ **members 域完成**：Go `GET /api/app/members`（过期邀请清扫、成员列表手机号脱敏 `138****8000`、待处理邀请）、`POST invites`（角色可授予集按形态：企业版仅 admin/editor、SaaS 三档，owner 永不授予；手机号格式/已成员/他租户占用/已有待处理邀请四闸文案同 TS）、`POST invites/revoke`、`POST role`（不能改自己/owner、message 文案同 TS）、`POST status`（停用同事务删会话）、`POST remove`（不能动自己/owner）、`POST login-link`（企业版 5 分钟一次票据借 `VerificationCode`、SaaS 闸、url 形状同 TS）。RBAC 按 `lib/rbac.ts` 成员矩阵，越权 403 文案同 `requireRole`。前端 `InviteForm/InviteRow/MemberRow` 已改双路回退。契约测试覆盖上述闸与停用删会话。
- ⚠️ **billing 域只完成只读面**：Go `GET /api/app/billing`（套餐懒判断 effectivePlan/expired + 近 10 单 + canManage，与 `billing/page.tsx` 口径对齐）。**写面明确闸门（501 `not_migrated`）**：下单/轮询查单/模拟支付/退款预览/退款发起依赖 `lib/pay/order` 的微信 Native 下单、查单兜底 `syncOrderFromWechat`、退款与 QR SVG，均未迁，继续走 TS Server Action，**禁止把计费写流量指到 Go**。用量账单（LlmCallLog 聚合）与价值小票未迁，billing 页仍为 RSC。
- ✅ **bot secrets 解密已迁**：新增 `backend-go/internal/secrets`，与 TS `lib/crypto.ts` 逐字节对齐（AES-256-GCM、key=SHA256(主密钥原文)、格式 `iv.tag.data`），生产态主密钥缺失/占位/过短 fail-closed；`LookupIntegration` 已解密 `secretsEnc` 只取 verificationToken/encryptKey/appSecret。解不开时置 `SecretsUnreadable`，webhook 回 503 `secrets_unavailable` 而非跳过验签——此前「强校验弱化」闸门解除。**`handleInbound`（对话路由/图片回填/去重/通知）仍未迁，验签通过后继续 501；企微 WXBizMsgCrypt、钉钉验签、SSE/LLM 仍未迁，不得切 bot/SSE 流量。**
- 测试与对比（2026-10-18）：`go vet ./...` ✅、`go build ./...` ✅、`go test ./...` ✅（新增 `app_domains_test.go` 三域契约 + bot fail-closed、`internal/secrets` 往返/篡改/错钥/生产缺钥测试）；内存模式冒烟（:3079）health 200、新接口未登录 401 符合预期；`npx tsc --noEmit` 本批文件无报错（仅未跟踪的 `web-public/` 既有报错，与本批无关）。TS 旧测试 `tests/api/health|v1-runs` 因无本地测试库 `DATABASE_URL` 在 Prisma 初始化阶段失败（非断言失败），新旧同库回放仍待本地/测试库。另注：本机 :3071 有 2026-10-17 遗留的旧版 go server 进程在跑，本批未动它，冒烟改用 :3079。
- **剩余域排队**：extension/desktop（契约已稳）→ data/topics → studio/workflows/skills → assistant/agent（最大）；billing 写面须待 pay order/查单/退款整体迁；bot handleInbound 须待 agent/llm 域；SSE 三条仍待 LLM 网关。settings 其余子域（bot 配置、chatgpt、keys、automation、password、shell 等）未在本批，按 settings 域内排队后续逐个迁。

### 进度更新 2026-10-18（九）：extension/desktop 域（executor / self / inspiration / parser / recipe）
- ✅ **executor 脚本分发** `GET /api/ingest/executor`：主页解析器包（shim+common+平台解析器原样读 `extension/content`）、创作者后台包（公众号模块缺失文案同 TS）、配方包（recipe-run 原样包一层 + 本工作区内置配方 + RECIPE_READY），脚本函数常量从 TS 原样提取进 `executor_fns.go`（与 TS 逐字一致，勿手改）。Go 侧脚本目录由 `BEACON_GO_EXTENSION_DIR` 指定，默认 `../extension`。
- ✅ **self 自有回传** `GET` 握手 + `POST /api/ingest/self`：作品级（metrics 清洗：null/空串不算 0、计数取整、completion 百分数折算、sources 归一；绑号只认绑定且平台对不上报错不猜；命中合并 metrics+快照+噪音标题/发布时间只前移、误挂搬正，未命中同平台建档；空 metrics 跳过）+ 账号级（dailyStats 按日 upsert 合并、受众画像逐维度合并、粉丝量级闸：暴跌 100 倍拦/大号暴涨 100 倍拦，被摘 followers 其余照入）+ CollectionRun 台账。**未迁旁路**：`learnFromPerformance` 学习、`evaluateAndAlert` 预警、粉丝降级的运维告警未在 Go 触发——切流前须补或由 TS 兜底，已在代码注释与此处标注。
- ✅ **inspiration 灵感** `POST /api/ingest/inspiration`（无正文书签路径）：URL 去重更新备注/标签、评论类按 (source,title) 分池去重、200/60 分池挤出最老。带正文 ≥120 字走 clip 摘要管线（LLM）未迁，明确 501，不静默降级。
- ✅ **parser** `GET`（active 规则包+版本戳）/ `POST`（服务端再脱敏：骨架 tag/cls/attrs 白名单、textShape 一次扫描成形且对已成形 NUM 幂等、role/testid 准入、截图 vet；同指纹合并计数上限 20、413/400 口径同 TS）。首次样本的运维告警与 autoAdopt 自动诊断（LLM）未迁，不触发。
- ✅ **recipe** `GET`（内置五平台幂等播种 fields f1..f8 位置契约 + 用户配方清单，rules/options 解析回结构）/ `POST result`（成功清零转 active、连续 3 次失败转 broken+shouldRelearn）/ `POST data`（配方归属校验、站点停采闸三 kind 全拦、URL origin 全等复验、values/rows 服务端 sanitize 后落 ScrapeRecord）。**未迁**：`learn` 骨架学习（模型推断）回 501；`data` 的内置平台行映射 platform-map（进竞对/自有库）未迁，回 `mapped:null` 明示，不假装已映射。
- 仍为闸门（501，鉴权后）：`analyze`（视频拆解）、`assistant`、`questions`——均依赖 LLM/视频理解网关，待 LLM 域。
- 测试：新增 `extension_test.go` 三组（executor 三种脚本包/未知平台/无令牌；self 握手/清洗/合并/绑号闸/量级闸；inspiration 去重/clip 501、parser 脱敏与指纹合并、recipe 播种/broken/data origin 闸/learn 501），`go vet/build/test ./...` 全过。PG 版与内存版同契约；真实 Postgres 回放仍待本地测试库。
- **下一个域：data/topics**（按排队）；billing 写面、bot handleInbound、SSE/LLM 仍为闸门域。

### 进度更新 2026-10-18（十）：网页 extension/desktop、topics、data 三域
- ✅ **网页 extension 域**（`(app)/extension/actions.ts`）：Go `POST /api/app/extension/tools/toggle`（工具名白名单 16 个与 AGENT_TOOLS 一致、writeToolConfig 启用删键/关闭写 false、byok.manage+演示闸）、`POST /api/app/extension/tasks/cancel`（只取消 pending、文案同 TS；wake 叫醒旁路未迁，已注释）、`POST /api/app/extension/browser-read`（Workspace.browserReadEnabled）。前端 AgentTools/BrowserTasks/BrowserReadSwitch 已改双路（Go 优先、失败/未配/501 回退 Server Action；BrowserReadSwitch 的 Go 错误按原 throw 语义回滚开关）。
- ⚠️ **desktop 域闸门**：`POST /api/app/desktop/check-update|start-update` 回 501——整机升级涉及下载/校验/重启本机服务（lib/appliance/update 的形态/来源/降级/单例闸未迁），不硬切，继续走 TS。
- ✅ **topics 域**：Go `POST /api/app/topics/vote`（一人一票、同值撤票、异值改票、归属 accountId 闸）、`accept`（状态+灵感出队 markInspirationUsed+偏好记忆）、`reject`（空原因默认「未说明原因」+记忆）、`bulk-accept/bulk-reject`（去重、上限 50、逐条不中断，与 TS 复用单条语义一致）。偏好记忆同 writeMemory 口径（同类同内容 hitCount+1/confidence+0.2、注入形状 memoryThreat 拦截）；差异：TS writeMemory 抛错会连带 actAccept 失败，Go 版记忆旁路失败不回滚已采纳状态。`generate/replenish/rescore` 依赖 LLM 与热榜管线，回 501 闸门。前端 TopicVotes/TopicActions/BulkBar 已双路。
- ✅ **data 域**：Go `POST /api/app/data/backfill`（AI 声明硬闸、views/likes 清洗、按 platformItemId 命中合并 metrics 不整包替换、快照落合并后完整值、无链接 warning 同 TS）、`update-metrics`（铺 prev 合并、completion 百分数折算、播放量必填；insights 因 learnFromPerformance 未迁回空数组明示）、`attach-url`（撞号先检、解析失败文案）、`import`（CSV 引号解析、平台/标题闸、上限 200 行、错误上限 10 条）、`export`（publish/snapshot 两粒度：来源优先级挑权威快照、逻辑日、北京时间日期、BOM 与公式注入防护、range/platform 筛选、文件名与 TS 一致）。`generate-review`（LLM 复盘）回 501。parse-url 已逐平台移植（抖音/小红书/B站/公众号/视频号/X/YouTube/TikTok/微博/知乎/头条/百家号/快手，短链不跟随、av 号拒绝、认不出不猜），契约测试覆盖 11 平台正例与短链/不一致/av/个人页反例。前端 Backfill/MetricsUpdater/AttachUrl/ImportPosts/ExportButton 已双路。未迁旁路：learnFromPerformance 学习不触发（同 self 域标注）。
- 测试：新增 `webapp_domains_test.go` 四组（网页 extension 开关/取消/desktop 501；topics 投票撤票/采纳出队/记忆累加/批量；parse-url 正反例；data 声明闸/登记合并/必填/撞号/CSV 导入导出含北京时间与公式防护），全量 `go vet/build/test ./...` 过；`tsc --noEmit` 本批前端文件无报错。PG 与内存双实现同契约，真实 PG 回放仍待测试库。
- **下一个域：studio/workflows/skills**（按排队，assistant/agent 最大放最后）；settings 其余子域、billing 写面、bot handleInbound、SSE/LLM、recipe learn/platform-map、parser autoAdopt、learn/learnFromPerformance 等旁路仍为明确闸门，见各节标注。


### 进度更新 2026-10-18（十一）：skills 域
- ✅ **skills 主域**：Go `POST /api/app/skills/install`（技能不存在/已下架、跨租户自定义技能两闸文案同 TS、upsert 启用）、`uninstall`（幂等删）、`create`（三空闸 + `{{content}}` 占位符闸 + 输出形态三态、slug=`custom-c<时间戳36进制><随机hex>`、名称/描述/模板截断与 TS 同口径、建后自动安装）、`export`（beaconPack:1、slug 剥 `mkt-/custom-` 前缀后 48 字截断、版本无点补 `.0`、归属=本租户或内置）。前端 `SkillCenter` 已双路。
- ✅ **ai-tools**：Go `POST /api/app/skills/ai-tools/status`（status 三态闸、演示闸、edition=saas 时 enabled 报「这个版本不提供 AI 自写工具，或工具不存在」同 TS 双报文案）、`delete`。`ProcedureList`/`RecipeList` 的删除走 Go 双路，`AiToolList` 状态与删除走 Go 双路。
- ✅ **procedures/recipes 删除**：Go `POST /api/app/skills/procedures/delete`、`recipes/delete`（workspaceId 归属 deleteMany、count=0 文案同 TS）。
- ⚠️ **501 闸门（先验会话+content.create 再回 501 `not_migrated`，前端未配/501 自动回退 TS）**：`import-url`（外网 SSRF 拉取 + 内容作品走 LLM 生成）、`market/fetch|install|check-updates`（外网目录拉取/版本比对）、`procedures/distill`（提炼引擎）、`procedures/run`（重放/agent 引擎）、`recipes/run-now`（本机浏览器 CDP + learnFromSkeleton）、`capability/probe`（channel 真发测试消息属外部副作用、model:route 依赖 LLM 路由）。supportBundle 导出未在本域处理（workflows health，随该域标注）。
- 新增 `secrets.EncryptBytes/DecryptBytes`：与 TS `encryptBytes` 逐字节对齐（布局 iv(12)|tag(16)|密文），供 studio 形象库落库加密复用；往返/篡改测试随 secrets 包既有测试同跑。
- 测试：新增 `skills_test.go`（安装三闸/卸载/创建占位符闸与落库即安装/导出剥前缀与越权/ai-tool 状态与 edition 闸/三类删除/五条 501 闸门/viewer 403），`go vet/build/test ./...` 全过；`tsc --noEmit` 过滤本批四个前端文件无报错。PG 与内存双实现同契约，真实 PG 回放仍待测试库。

### 进度更新 2026-10-18（十二）：workflows 域
- ✅ **模板市场**：Go `POST /api/app/workflows/install`（enabled+可见闸、「模板不存在」）、`uninstall`（enabled=false 幂等）、`create`（职责必填闸、自主型空配置闸、steps 判别联合逐 kind 移植含缺省值 topic.count=6/handoff.deliverable=answer/timeoutMinutes=20 与平台枚举、slug=`t-<租户前6>-<名>` 撞名 -2…-51 上限、截断口径同 TS）、`persona`（仅自建可改、内置文案同 TS）、`delete`（仅自建）、`export`（beaconWorkflow:2、自主型带整份 agentConfig 归一、流水线带 parseSteps 归一结果；仅会话不收 content.create，与 TS 一致）、`import`（版本标记 1/2、合法 JSON/缺名闸、fromImport 豁免职责）。agentConfig 归一移植 parseAgentConfig（systemPrompt 4000 截断、skills slug/when 双必填上限 12、routines 上限 3 与 atHour/weekdays 校验）。前端 `WorkflowMarket/AgentOverviewActions` 已双路。
- ✅ **建议定时 enable-routine**：职能型+已装闸、按「模板+标题」认卡幂等、按卡认定时（停用重启用不清新建）、atHour 整点建 task 型定时。**schedule 建设计闸与 TS 同口径**：`BEACON_QUEUE` 非 bullmq/local 时报「这台机器上的后台定时没有在跑」——Go 读同一 env。
- ✅ **台账**：`ledger/write`（slug 须为可见 enabled 模板、key 40/value 4000 截断、写空即删、满 30 条新键拒绝文案）、`ledger/clear-seen`（回 cleared 数）。
- ✅ **知识绑定**：`knowledge/bind`（四来源类型闸 + 模板可见闸 + 来源校验：memory 只认 `*`、标签禁逗号空格、material_type 须本区有该类型素材、library_item 须属本区；upsert 唯一键含 workspaceId）、`set-enabled`/`remove`（不存在文案）。演示闸同 TS。
- ✅ **一键任务 preset**：`presets/save`（provider 归一：''/auto→null、platform 仅 SaaS 形态、其余须本租户未失效 ModelProvider；title/goal 截断闸、authMode 三档映射、preauthorized 才留工具去重、模板可见闸、更新归属闸）、`toggle`/`delete`（删卡刻意不连带删定时，与 TS 一致）。
- ✅ **定时 schedule**：`create`（条数上限 5=MAX_RUNS_PER_DAY、整十分 clamp、weekdays 去重过滤、模板 enabled 可见闸）、`set-model`、`toggle`（重启用清 failStreak/lastError）、`delete`、`skip-today`（写北京时间 lastRunDay=今天+skipped_manual、已跑/已跳过不可改写）。前端 PresetManager/Schedules/ScheduleOps/KnowledgeBindings/WorkflowsTwoPanel 已双路。
- ⚠️ **501 闸门**：`start`/`read-run`（工作流运行引擎 createWorkflowRun/kick/readWorkflowRun 视图未迁）、`presets/dispatch`（dispatchPreset agent 派活）、`schedules/run-now`（同派活链）、`health/export-support`（supportBundle 的 agentHealth 聚合未迁）。均先验会话+权限再回 501，前端走 Go 收到 501 自动回退 TS。
- 测试：新增 `workflows_test.go`（安装闸/routine 幂等/台账删与已见清理/创建职责闸+steps 归一+slug 撞名/persona 内置闸/导出导入/preset provider 闸与去重/schedule 整十分与跳过今天/知识三闸/五条 501/viewer 403），全量 `go vet/build/test ./...` 过；`tsc --noEmit` 过滤本批七个前端文件无报错。PG 与内存双实现同契约，真实 PG 回放仍待测试库。

### 进度更新 2026-10-18（十三）：studio 域
- ✅ **版本类**：Go `POST /api/app/studio/human-version`（内容空闸、归属 accountId、seq 顺延、diffSummary 字数摘要、touch updatedAt；**旁路未迁**：recordDiffPreference 的 AI/人工 diff 偏好提炼不触发，已注释标注）、`skill-version`（author=ai、diff 记技能名）、`restore-version`（workspace 归属、找不到那一版/已是当前版两闸、恢复记 human 新版本不改历史）、`save-as-sibling`（技能平台集合含知乎而非 PLATFORMS、generic/同平台两闸、认亲挂根 parentDraftId、首版 ai 写清来源）。
- ✅ **建稿/标题/删稿**：`create-draft` 的 blank/paste 已迁（账号校验、人设主战平台缺省、标题取首行 60 字截断、paste 首版记 human 防污染偏好学习），**idea 模式回 501**（一句话展开含两段式 LLM，前端回退 TS）；`adopt-title`（标题空闸、SensitiveWord legal/block 词表扫描——TS 为 DFA 扫同一词表，命中集合等价、redlineReason 文案同形；**旁路未迁**：notifyComplianceBlock 合规告警通知）；`delete-draft`（开着的内容工单拦截、PublishRecord 只摘 draftId 不连删、版本/合规 Cascade、封面素材与发布计划刻意不动）。
- ✅ **登记发布 register-publish**：content.publish 权限、AI 声明硬闸、recordPublished 全口径移植（同稿同平台先认领 prior、无链接 skeleton 与真记录并存时删 skeleton、撞 accountId+platformItemId 唯一键走更新、草稿转 published、选题转 published、**仅首次落记录**才写 preference/performance 记忆防 hitCount 伪激活；platformItemId 解析复用已迁 parseurl 13 平台）。
- ✅ **封面「记住」的一半**（cover-actions）：`covers/library/save`（kind 三类闸、dataURL mime 闸、1MB 上限、人像 consented 服务端重算、形象库上限 20、字节落库前 secrets.EncryptBytes 加密与 TS encryptBytes 逐字节对齐、主密钥不可用回 503 不落明文）、`library/delete`（顺手摘草稿封面指针）、`covers/draft`（归属+本稿封面历史 12）、`covers/set`（cover 归属闸、选定即钉住防清理）、`covers/style/list|save|delete`（名称/描述截断、描述 ≥8 字闸、上限 20）。MediaAssetSummary 形状同 TS（url=`/api/media/<id>`，取图路由仍在 TS）。前端 CoverStation/VersionCompare/NewDraftDialog/PublishForm/DraftList/Rewriter/SkillPanel/TitleMatrixCard 已双路。
- ⚠️ **501 闸门（先验会话+权限再 501，前端回退 TS）**：`draft`（两段式初稿 LLM）、`rewrite`、`coach/optimize`、`deflavor`、`title-matrix`、`run-skill`、`revise-by-advice`、`derive`（一稿多平台）、`export-deliverable`（OOXML 交付物含 AIGC 校验）、`export-cards`、`illustrations/plan|run`（图像链）、`create-draft idea`、`coach/diagnose`（零 LLM 但账号基线/平台信号/合规规则库未移植，明确闸不冒充已迁）。封面**生成**走既有 SSE 路由 `/api/cover/generate`，仍 stubSSE 501。
- 测试：新增 `studio_test.go`（人工版 seq 与作者/restore 不改历史与当前版闸/兄弟稿挂根/paste 首版 human/idea 501/红线闸/登记声明闸与重复登记不新增/删稿工单闸与发布指针摘除/风格描述闸/人像同意闸/设封面钉住/六条 LLM 501/viewer 403），全量 `go vet/build/test ./...` 过；`tsc --noEmit` 过滤本批八个前端文件无报错。PG 与内存双实现同契约，真实 PG 回放仍待测试库。

### 进度更新 2026-10-18（十四）：settings 其余子域
- ✅ **automation**：Go `POST /api/app/settings/automation/set`（sanitize 与 TS sanitizeAutomationConfig 同 7 键默认值合并）；`automation/run-now` 501（job 引擎未迁）。
- ✅ **password**：`POST /api/app/settings/password/set`，scrypt 与 lib/auth/password.ts 逐格式对齐（`scrypt:N:r:p:saltB64:hashB64`、N=16384/r=8/p=1/keylen=64、NFKC 归一、校验按串参并设 DoS 上限闸 N∈[1024,2^20]），edition=passwordLogin 仅 appliance/private（saas 报「本版本不提供密码登录」）、有旧密码必验旧、进程内限流 10/10min。
- ✅ **keys 模型渠道**：`keys/providers/add|delete|set-default|set-routing`。供应商 20 家白名单自 lib/constants.ts LLM_VENDORS 逐字移植，端点 canonicalEndpoint 逐字比对（https+无 userinfo/query/hash+去尾斜杠，拒绝后缀绕过），海外厂商仅 plan=enterprise；apiKey 经 secrets 加密（主密钥不可用回 503 `secrets_unavailable` 不落明文）；首个自动默认；routing 的 image/video 仅 doubao 闸。`keys/providers/test`、`keys/check-all` 501（真实 LLM ping 未接）。
- ✅ **发布凭证**：`keys/publish-credential/save|delete`（仅 wechat/weibo 是 api 通道；wechat 保存只落加密 appId/secret）；`test` 的微博分支已迁（只核授权状态/过期，无副作用），wechat 分支 501（真换 access_token 未接，不假装测过）。
- ✅ **ingest 令牌**：`ingest/issue|revoke|revoke-legacy|disable`（UA 标签服务端生成，desktop 前缀与 host 清洗截断、同 member+label 复用、`bcn_`+24B hex、库里只存 sha256、上限 20 吊销最老）。
- ✅ **bot 集成**：`bots/save|toggle|delete|set-agent`（8 平台、模式互斥、webhook 官方域名三正则、reply-only 清 pushEvents、allowCommands 永远补 help、secrets 留空保旧加密落库绝不回显、inboundKey 规则 wecom=corpId_agentId/wechat_kf=corpId_kf/wecom_aibot=wxaibot_<BotID>、绑智能体须模板可见）。501：`bots/reveal`（明文回显不经 Go REST 扩散，刻意保留 TS）/`diagnose|test|sync-chats|ilink/qr|ilink/status`（真实平台调用）。
- ✅ **shell**：`shell/save`（edition localShell 闸、命令名带路径拒、开启须有 root、超时 clamp 1..1800、CDP 经 vetCdpUrl 只认 http+本机）、`shell/detect-cdp`（探 9222/9223/9333 的 /json/version，须带 webSocketDebuggerUrl）、`shell/toggle-browser` 仅关闭支迁移，开启支（拉起本机 Chrome）501。
- ✅ **account**：`account/bind-phone`（消费验证码：LatestCode→限 5 次试错→比对→占用检查→落号）、`unbind-phone|unbind-wechat`（至少保留一种登录方式）、`account/oa-bind-code`（6 位码/10 分钟、saas 闸）。501：`request-bind-code`（短信外发）、`deletion-preview|delete`（不可撤销级联，未迁前不硬切）、`chatgpt/*` 全部（OAuth/CLI 外部，ChatgptSubscriptionCard 保持 TS 直达不加无谓往返）。
- ⚠️ 已知弱项：进程内限流（rateAllow）为单进程实现，弱于 TS 共享存储，多实例 SaaS 形态下敏感口不依赖它单独兜底。
- 前端双路：新增 `settings/go-api.ts` 通用助手，AutomationCard/PasswordCard/ProviderForm/ProviderRow/FunctionRouting/PublishChannelCard/IngestTokenCard/BotIntegrationCard/LocalShellCard/AccountSecurityCard/OaBindCard/keys/CheckAllCard 已接入（配 NEXT_PUBLIC_BEACON_GO_API 走 Go，失败/未配/501 回退原 Server Action）。
- 测试：新增 `settings_test.go`（501 闸门与 viewer 403/automation 合并默认值/password 设密验旧与参数闸/供应商白名单与端点绕过与海外闸回滚/routing doubao 闸/微博凭证 test/ingest 复用/bot secrets 不回显且留空保旧与 help 补位/aibot BotID 去重/shell 路径命令拒与 detect 无浏览器/bind-phone 码错与 unbind 保一种/OA 码）；`go vet/build/test ./...` 全过，`tsc --noEmit` 本批前端文件无报错。PG 与内存双实现同契约，真实 PG 回放仍待测试库。

### 进度更新 2026-10-18（十五）：billing 支付写面
- ✅ **pay 包纯逻辑**：定价 `AmountFenFor/DescriptionFor/DailyFenOf`（服务端唯一金额来源，personal 12900/byok 6900、年付付10送2、byok 买断 299900、personal 买断拒）、`AssertCanPurchase` 降档闸（企业版/永久有效/降档三拒、买断放行）、`RefundPolicyFor`（未消耗全退/已消耗按剩余天折算/买断已用转人工）、单号 `bcn_/bcr_` 与确定性退款单号、AddMonths 改为月末钳位与 TS 对齐。
- ✅ **请求签名**：`BuildSignMessage/BuildAuthorization`（APIv3 RSA-SHA256），用微信官方公开测试向量 1/2 **逐字节对拍通过**（tests/pay/sign.test.ts 同批向量）；空 body 尾行、query 参与签名均锁定。
- ✅ **WxPayClient**：createNative/queryByOutTradeNo/refund/queryRefund 的请求构造（签名 body 与发出 body 同一份字节、查单带 `?mchid=`、金额正整数与退款不超额闸、5xx/429 可重试 `WxPayError.Retryable`）；以 httptest 假商户服务器做契约测试，**未连真实微信商户**。
- ✅ **QR**：`EncodeQrDetail/RenderQrSvg` 移植 lib/pay/qr.ts（字节模式/M 纠错/版本1-10），用 qrcode@1.5.4 的 24 例黄金向量逐 bit 对拍通过。
- ✅ **写面 API**：`POST /api/app/billing/orders`（落单→调通道→失败置 failed 防孤儿单、返回 qrSvg）、`orders/poll`（查单兜底：SUCCESS 走既有 FulfillOrder 条件写幂等兑现、CLOSED 系关单、NOTPAY+码过期关单）、`orders/mock-pay`（生产/非 Mock 三道闸）、`refund-preview`（含 safelyRecoverable 与客服联系方式）、`refund`（先落单再调通道、确定性单号、failed/closed 复用行、明确拒绝→failed/未知→unknown、即时 SUCCESS 走 ApplyRefundSuccess 真值点回收套餐）。通道工厂同 TS：生产未配 vendor 硬失败、非生产 Mock 单例；真实 wxpay 仅在 `BEACON_PAY_VENDOR=wxpay` 且 BEACON_WXPAY_* 齐备时构造（缺失只报变量名）。
- ⚠️ **未验证**：真实商户联调（真凭证下单/查单/退款、公网回调域名、商户号公钥模式确认）未做，上线前必须按 docs/微信支付接入.md 走商户侧确认；不得据本次 mock/假服务器测试声称真实支付已通。退款回调与定时对账（reconcile）不在本批，退款状态靠即时返回推进，unknown/abnormal 待后续对账批。
- 前端双路：Checkout/RefundButton 已接入 `billing/go-api.ts`（未配/失败回退 TS Server Action）。
- 测试：pay 包新增官方签名向量/QR 24 向量/假服务器请求构造/Mock 流程/定价与退款口径；api 新增下单→mock-pay→查单兑现→退款回收全链、已消耗折算、形态与角色闸、通道失败置 failed。全量 `go vet/build/test ./...` 过，tsc 本批无报错。PG 与内存双实现同契约，真实 PG 回放仍待测试库。

### 进度更新 2026-10-18（十六）：SSE/LLM 网关骨架
- ✅ **网关隔离层**：新增 `internal/llm` 包——`Upstream` 接口（Stream 流式增量 / Complete 整段，视觉路用）、`Request{Fn, Messages, Temperature, ProviderID}`、`NotMigratedUpstream`（真上游未接的默认实现，一切调用报 ErrNotMigrated）、`FakeUpstream`（按 rune 切块、尊重 ctx 取消，仅契约测试用）。
- ✅ **四条路由契约与鉴权**（替换原 stubSSE）：`POST /api/chat/stream`（401→content.create 403→空问题 400；图片只收 `data:image/` 前缀且 ≤3 张防 SSRF；帧 `data: <JSON字符串>` + `data: [DONE]`；带图走 Complete 整段包成同一形状；配额错回 429 JSON）、`POST /api/studio/draft/stream`（鉴权与入参契约已落，事件契约 meta/delta/polished/done/error 同 TS）、`POST /api/cover/generate`（缺草稿 400、ContentLength 体积闸 413）、`POST /api/video/analyze`（JSON 直链缺 url 400、multipart 25MB 闸；事件契约 start/ping/done/failed 同 TS）。SSE 写出统一 `sseWriter`（Flusher + `X-Accel-Buffering: no` + no-transform），心跳/断线：streamToSSE 监听请求 ctx，客户端断开即取消上游且不发 [DONE]。
- ⚠️ **仍 501（开流前回，绝不假流）**：chat 的 LLM 真上游（provider 解析/配额/多家端点未迁，persona/memory 上下文注入亦未迁，system 仅保留基线文案与防编造纪律）、draft 的 draft-core（resolveDraftTarget/loadDraftContext/persistDraftVersion 落库链）、cover 的 runCover 出图引擎、video 的方舟分析引擎。四条均已先验会话/权限/入参再回 501 `not_migrated`，前端 fetch 收到非 200 自动回退 TS 路由。
- 测试：新增 `sse_test.go`（未登录 401/viewer 403/未接上游 501/空问题 400/fake 上游帧形状逐帧计数/vision 整段形状/断线无 [DONE] 且 handler 收尾/cover 与 video 入参 400 与三条 501）；全量 `go vet/build/test ./...` 过。真实 LLM 调用未验证——不得据 fake 上游测试声称生成链已通。

### 进度更新 2026-10-18（十七）：assistant/agent 与 bot handleInbound 纯逻辑
- ✅ **意图分发（lib/bot/intent.ts 移植）**：`MatchPhrase` 九条确定性短语（只认完整问法，「秋季穿搭热点盘点」这类标题不被劫持）、`MatchAgentSwitch`（只给候选名，真伪由已装智能体查）、`LooksLikeChat`（人称+疑问判定）、`ClassifyDeterministic`（短语→执行→人称三层）、`ShapeLLMIntent`（LLM 结果的 VALID/置信度≥0.6/arg 规则整形；mocked/degraded 不可信的判定在调用方）。JS 正则的 `(?=\s|$)` 在 Go RE2 无先行断言，改 `(?:\s|$)` 等价实现并逐条对拍 TS 语义修正了测试期望三处。
- ✅ **派活判定（lib/agent/intent.ts 移植）**：`LooksActionable`（动作词→委派词→咨询排除，次序不可换）、`WantsExecution`（数据名词+动词/归属、强委派短语，均挡疑问口吻）——站内助手与 bot 共用同一口径。
- ✅ **路由骨架（lib/bot/router.ts 纯前段）**：命令表/白名单（空=全开、help 恒开、EXTERNAL 默认集）、`HelpText` 按白名单裁剪、`DeniedText`、`ParseSlash`（含 /体检 /聊 /收藏 /拆 别名）、`Decide`（身份指令安全闸：对外渠道不响应/群里只提醒私聊/wechat 免登录文案，均纯逻辑回执；斜杠与确定性意图定性；链接优先、长正文剪藏、兜底收录）。执行体一律标 `NeedsEngine`。
- ✅ **去重与串行**：`SeenSet`（每集成最近 500 条进程内去重）、`KeyedMutex`（同群串行，防并发丢上下文）。
- ✅ **图片回填契约（lib/bot/image.ts 纯判定）**：`DMImageCheck`——只私聊、2MB 上限、缺收图人/缺自建应用凭据如实 unsupported，绝不假装发出。
- ⚠️ **仍未迁（引擎深处）**：handleInbound 的执行体——对话（botChat+会话上下文）、剪藏抓取、账号体检、晨报/竞对查询、采集、派任务（dispatch/agent 引擎）、OA 登录票/绑定、待答重放——`Decide` 已定性但真实执行仍在 TS；webhook 验签通过后接 Decide 的接线随 connector 批（见下节）。assistant/agent 引擎（run/tools/queue/budget）整体未迁，`/api/v1/runs` 写面维持 501。
- 测试：`internal/bot/bot_pure_test.go`（短语正反例/智能体候选/人称判定/LLM 整形/派活判定/Decide 白名单与身份闸与兜底/去重串行/发图契约）；全量 `go vet/build/test ./...` 过。

### 进度更新 2026-10-18（十八）：connector/publisher 与企微/钉钉验签
- ✅ **企微/微信客服 WXBizMsgCrypt**：`WecomSignature`（sha1 排序拼接）、`WecomDecrypt`（AES-256-CBC、EncodingAESKey 43→32B、前 16B IV、手动 PKCS7、长度越界拒）、`WecomEncrypt`（往返与被动回复用）、`WecomExtractXML` 移植入 `internal/bot/wxbiz.go`。webhook 已接线：GET 握手验签→解密回明文（缺 Token/AESKey 回 500 `config missing`、坏签 401——此前 Go 侧未验签直接回 echostr 的假握手已废除）、POST 验签→解密→只认文本→MsgId 去重（重投回 `success`）。微信客服 POST 的 sync_msg 拉取与回复未迁，验完后 501。
- ✅ **钉钉验签**：`DingtalkVerifySign`（HMAC-SHA256(timestamp+"\n"+appSecret) base64、定长比较）、`StripDingtalkAtPrefix` 移植；webhook 接线：配了 appSecret 才验（同 TS）、坏签 401、非文本忽略、msgId 去重后入站闸门。
- ✅ **飞书**：保持既有验签/解密/握手（已迁），验后同为 handleInbound 501。
- ⚠️ **验签之后仍 501**：三家的会话路由执行体与回复发送（handleInbound + 各平台 access_token 回复 API）未迁——`bot.Decide` 纯路由已就位（十七），接线需会话存储（loadConversation/待答重放）与回复通道一并落，本批不假装已回消息。webhook 路径目前仍应由 TS 承接生产流量，Go 侧为切流前契约。
- **connector/publisher 状态（维持既有结论）**：`cmd/connector` 只做形态检查并明确退出（飞书 WS 长连接协议未迁，不冒充在线；appliance 继续跑 TS connector.ts）；`cmd/publisher` 只做只读连通自检（Playwright 浏览器驱动未迁，不领发布活）。企微智能机器人长连接（wss）与微信 iLink 长轮询同样未迁，仍在 TS worker/web 进程。
- 测试：`internal/bot/wxbiz_test.go`（加密往返/签名随密文变/XML 提取/钉钉签名篡改拒/@ 前缀多层剥离）、`internal/api/bot_webhook_test.go`（企微握手明文回/坏签 401/POST 解密后 501/重投去重 success/非文本忽略；钉钉验后 501/重投 code 0/坏签 401）；旧 `TestWecomEchoAndSSEStub` 已按真握手口径更新。全量 `go vet/build/test ./...` 过。真实平台回调未联调（无真实 corp/机器人凭据），不得据往返测试声称企微/钉钉线上已通。

## 进度更新（十九）：LLM 网关真上游层（OpenAI 兼容客户端 + provider 解析 + 配额 + 人设/记忆纯逻辑；无真实密钥、未打真实外呼）

- ✅ **OpenAI 兼容客户端**（`internal/llm/openai.go`）：POST {base}/chat/completions（已带后缀不重复拼）、Bearer 头；json 模式 response_format 首选，400 且报文明确提 response_format 才去字段+nudge 重试一次、成功才记 noNativeJson（防毒化）；JSON_NUDGE、stripThinking、stripJsonFences、无名 tool_calls 丢弃、usage 映射、complete 30s/stream 60s 默认超时、SSE data 行分块解析（坏行跳过、[DONE] 收尾、ctx 取消即止）、错误映射 HTTPError「LLM 调用失败 <status>: <detail 前 200>」。httptest fake 上游契约测试覆盖请求头（只用占位 key 值）/路径/请求体、重试、流、超时——**全部对本地假上游，未接真实模型密钥、未打任何真实外呼，不得声称真实模型已通**。
- ✅ **Provider 解析**（`internal/llm/provider.go`）：显式 providerId 只在本租户集合找（找不到/失效/境外受限严格报错不静默换家）；platform 伪 id；BYOK routing[preferFn→fn]→isDefault；env 兜底（BEACON_DEFAULT_LLM_*，agent 三件独立回落）。store 新增 `ProvidersForLLM`（带 apiKeyEnc 的服务端专用读，PG 过滤 failed；明文只内存流转绝不进响应/日志）。
- ✅ **配额**（`internal/llm/quota.go`）：档位表逐字移植（free 30/300、trial/personal 200/3000、byok 平台档 30/300、enterprise 5000/100000、未知落 free；byok 来源护栏档与 free 收口）、北京时间日/月周期、月先占日不过还月、release 同桶、超额中文文案逐字。计数器为进程内 MemoryCounter——**共享计数（Redis）与账本播种、LlmCallLog 记账写入未迁**（Recorder 注入点已留），多实例/重启口径弱于 TS，已如实标注。
- ✅ **网关编排**（`internal/llm/service.go`）：resolve→assert 配额→调用→recordUsage 恰一次（流式断线已产出照常记、completionTokens≈len/3 估算）；失败 release 配额。**刻意差异**：TS 的失败/JSON 不合法→降级 Mock 示例内容，Go 不做（不拿示例冒充真实回复），如实报错。
- ✅ **chat 侧纯逻辑**：`ReadPersona/PersonaPromptBlock/IsPersonaBlank/PersonaCompleteness`、`MemoryContextBlock`（约束文案逐字，含「不点名任何格式」实测教训）迁入 `internal/llm/persona.go` 并测试；chat 路由已改走 `llmGatewayFor` 组装的真实上游（无可用渠道仍 501，契约不变）。persona/memory 的 DB 读取与召回未迁，chat system 仍仅基线（注入待数据层）。
- ⚠️ 仍未迁：ChatGPT Responses 渠道（ErrChatGPTChannel 闸门）、平台渠道运营配置（platform-providers 注入位已留、未接 /ops/ai 数据）、vision/video 专用选路（visionFromEnv/方舟，见后续项）、applyFnParams 平台参数覆盖、recordUsage 的 PG 落库、failure→Mock 降级。测试：`internal/llm/{openai,provider,quota_persona,service}_test.go` 全过；全量 `go vet/build/test ./...` 过。

## 进度更新（二十）：draft-core / runCover / 方舟分析的纯逻辑层（internal/studio；真生成与真分析仍闸门）

- ✅ **draft-core 纯面**（`internal/studio/draft.go`）：PLATFORM_STYLE 八平台文案、DRAFT_HYGIENE_BLOCK、ANGLE_SHAPES/LABELS/RULES + NormalizeAngleShape（认不出回空、绝不落默认）、FormatViews、BuildPlanBlock（切入角/答案结构/已知事实/时间窗口/同题参考≤3，逐行同文理）、ResolvePlatform（已有草稿>指定>人设主战>douyin）、BuildDraftMessages（system 拼装顺序+空块过滤+`\n\n` 连接、user 硬指标再钉、temperature 0.8）、落库契约 NextSeq/PersistDiffText（diff 文案逐字）。测试对拍拼装与优先级。
- ✅ **runCover 纯面**（`internal/studio/cover.go`）：COVER_SPECS 八档规格表（含每档 copy 文案口径：persona/字数/副标题闸，逐字移植）、SpecForPlatform 回落、字体/装饰表、CleanCoverText、DeriveSystemPrompt、ShapeCoverMeta（解析失败/空标题回落草稿标题、扁版式副标题出口清零、硬上限 24/20/60）、BuildCoverPrompt（customStyle 顶替、textless 留白版、主体保真/背景取材、补充要求截 300）、OnImageText、CheckReferenceList。**出图引擎未迁**：`CoverEngine` 接口 + `ErrCoverNotMigrated` 闸门，cover/generate 路由维持 501，绝不假装出图。
- ✅ **方舟分析纯面**（`internal/studio/video.go`）：PlatformOfLink 规则子集、CheckVideoURL（作品页挡回文案逐字、直链放行）、PickChannel 四档、NormalizeTranscript（丢空/排序/截 400/单行 200）、CHANNEL_BASIS/BasisOf（video 档故意不写「口播」的口径照搬）、TextCarrierState 三档（没查过=unknown，绝不拿清洗后空数组反推）、TextCarrierLines。**方舟真分析未迁**：`VideoAnalyzer` 接口 + `ErrVideoNotMigrated`，video/analyze 维持 501，不得声称已看过视频。
- ⚠️ 仍未迁：loadDraftContext 的账号上下文装载（指纹/原句/素材/记忆召回）、buildSelectionContext 的 DB 读、resolveDraftTarget 的查/建草稿副作用（平台优先级纯面已迁）、platform-format 格式数据表与禁用词表（BuildDraftMessages 以注入参数承接，注入位已留）、COVER_STYLES 风格长表与 rankStylesForPersona（BuildCoverPrompt 以 StyleName/StyleDesc 注入承接）、deriveCoverMeta 的真实 LLM 调用（提示构造+整形已迁，接线待 studio 草稿流一并落）、视频报告拼装（formatMetrics/runChannel/结果落库）。draft/stream 路由维持 501（上下文未装好前不假流）。全量 `go vet/build/test ./...` 过。

## 进度更新（二十一）：agent 引擎可迁层（状态机/预算/队列/消息折叠/最小执行环；真实工具集未迁）

- ✅ **状态机**（`internal/agent/state.go`）：八状态与 LIVE/TERMINAL/NOT_RUNNING 三集合（加挂起态须同步收编的口径照搬）、transition 的乐观锁存储面（`TransitionStore`：from 不符回 false、调用方安静退出、绝不复活状态）、WaitingText（等浏览器按 workflow:/run:/插件三种分开写、等额度北京时间人话、排队位次，逐字）。
- ✅ **预算**（`budget.go`）：单位=模型调用次数（非轮数，理由照搬）、PLAN_BUDGET（free 15/trial·personal·byok 60/enterprise 120、未知落 15）、MAX_CONFIGURABLE_BUDGET=100、PER_RUN_TOOL_CAP（run_advisor 1/generate_topics 2/run_agent 2/generate_image 4）、ToolCapReason（used 含本次、>cap 才拒、理由说给模型听，逐字）。
- ✅ **队列**（`queue.go`）：MAX_CONCURRENT_RUNS=3（只数 running、挂起不占名额防死锁）、MAX_QUEUED_RUNS=10 排满当场拒文案、已有排队一律队尾不许插队、ShouldPromote 一次提拔一个；竞态明文容忍超发不上分布式锁（与 TS 同口径）。
- ✅ **消息折叠**（`messages.go`）：capMessages 三步——剪旧工具结果（>400 字剪成一行、留 ok 标志与 summary 前 120 字、pruned 防重剪）→ 中段折叠（FoldSummary 数工具名与失败数、摘要不造 user→user 连排）→ 保底删除（SafeCut 只退不进不拆工具配对）；上限 200k 按字符数度量（对位 JS length，星平面差 1 已声明）。
- ✅ **最小执行环**（`engine.go`）：MAX_ROUNDS=12、MAX_CALLS_PER_TURN=5、预算闸→waiting_quota、写/costly 工具确认闸→awaiting_confirm（preauthorized/auto 豁免）、工具上限回灌理由给模型、未知工具如实回灌、终态经 Sink 乐观锁迁移。测试以 fake Completer（接第 1 项 `llm.Result` 形状）验证：调工具→答复 done、确认停泊、预算停泊、cap 只真跑一次。
- ⚠️ 仍未迁（执行体大头）：真实工具注册表 tools.ts/tools-*.ts（近 4000 行：账号/创作/洞察/台账/本地命令等）、startAgentRun/decidePendingCall 的 DB 落库与租约 claimLease/kick 链、子运行叫醒 wakeParent、定时 preset 回写、notifyRunStatus 与 bot 回执、systemPrompt 上下文装载（persona/memory/accounts/lessons 的 DB 读，第 1 项纯逻辑已备）、`/api/v1/runs` POST 维持 501。**本项只证明调度与状态机骨架可跑，未接任何真实工具，不得声称 agent 已能真实派活。** 全量 `go vet/build/test ./...` 过。

## 进度更新（二十二）：bot handleInbound 接线（会话存储/待答重放/回复发送接口；真平台主动发送待联调）

- ✅ **会话存储**（`internal/bot/conversation.go`）：ConversationState（账号绑定/智能体选择不随 TTL 过期）、BotChatTTL 1h、TrimTurns（最近 8 条×截 800）、PendingAsk（10 分钟 TTL、原话上限 1000、只等一条）、`ConversationStore` 接口 + 内存实现（缺会话标识=无状态、SetPending 存不下回 false 让调用方不许承诺）、Touch 画像计数。PG 实现（BotConversation 表）未接，进程内实现供契约与单机。
- ✅ **账号纯逻辑**：MatchAccountAnswer（先原话全等、再剥客套全等；「开口鸭的运营复盘」这类包含一概不认；`/分析 名字` 也算回答）、ResolveAccount（exact→fuzzy→bound→only→多账号不猜，文案逐字）、AccountLine、QuoteSaid（24 字）。
- ✅ **handleInbound 接线**（`internal/bot/inbound.go`）:同会话串行（KeyedMutex）→ touch → 消费待答槽 → 命中账号名原话重放（重放轮不再挂待答；只回名字不 pin、`/账号 X` 才 pin 并回带头文案）→ /重置、/账号 纯会话命令 → Decide 纯回复；其余执行体一律 `ErrNeedsEngine`。AskAccount 挂待答（挂不上只回原话不承诺）。
- ✅ **回复发送接口**:`ReplySender` + `FakeSender`（契约测试记录）+ `NotMigratedSender`（如实报未迁）。**企微被动回复已接真**：webhook 验签解密后纯回复经响应体加密 XML 当场回（无需 access_token，测试解密验内容/收发对调）；引擎类仍 501。飞书/钉钉的主动回复（回复 API/sessionWebhook）未接，维持 501。
- ⚠️ 仍未迁：BotConversation PG 存储、loadAllowCommands 的集成配置接线（现白名单空=全开）、AccountsOf 数据接线（未接时 /账号 走引擎闸门不假装无账号）、cmdChat 自由对话（接第 1 项网关 + botChat 提示装配）、图片入站回填、dispatch 派活与进度卡/回执、各平台主动发送与长连接。**webhook 仍非生产承接**（会话在进程内、与 TS 的 DB 会话不互通），不得声称机器人已在线回复。测试：`internal/bot/inbound_test.go`、`internal/api/bot_inbound_test.go`；全量 `go vet/build/test ./...` 过。

## 进度更新（二十三）：billing 退款回调与对账骨架（验签衔接/状态映射/reconcile 纯逻辑；真实商户未联调）

- ✅ **退款回调** `POST /api/pay/refund-notify`（替换 stub）：与支付回调同构逐项对齐 TS——形态闸 404（appliance 不暴露支付入口）、通道未配置 503（只报变量名不打值）、serial 不符 401、原始字节验签 401、非 REFUND.* 事件 204 忽略、resource 解密 400、mchid 不符 400、缺 out_refund_no 400；notifyId 幂等记账（重复且已处理 204、重复未处理续兑现）、兑现被拒记账后 204、异常 500 请微信重发。测试以本地生成的 fake 商户密钥走完整链（验签→解密→SUCCESS 兑现落 success、重复幂等、坏签 401、404），**非真实商户联调，不得声称微信退款已通**。
- ✅ **applyRefundResult 衔接**：非 SUCCESS（CLOSED/ABNORMAL）走 `RefundSetNonSuccess` 从可复核态迁移不回收套餐；SUCCESS 走既有唯一真值点 `ApplyRefundSuccess`（条件写+安全回收，含 unknown/abnormal 可被最终 SUCCESS 翻转的口径）。
- ✅ **对账纯逻辑**（`internal/pay/reconcile.go`）：ToRefundState（未知一律 ABNORMAL）、RefundReconcilable 四态、订单对账筛选（created+7 天窗口+最早优先+上限 200）、退款对账筛选、RunReconcile 逐条隔离（单条 panic/失败不拖垮整轮）、DecideRefundSync 短路（不存在→missing、终态/查单失败→skip）。`ReconcilePendingOrders/Refunds` 已接 `pay.Provider` 查单接口（fake 通道测试：成功兑现、失败单隔离保留 processing），store 新增 ReconcileOrderNos/ReconcileRefundNos（PG 按 createdAt、mem 走同一纯筛选）。
- ⚠️ 仍未迁：对账的定时触发接线（lib/jobs 的 reconcile_orders/reconcile_refunds 两个 job 未迁，无 cron 调用点——函数已备、勿声称在跑）、`/api/internal/pay/refund` 运维受控退款入口仍 stub（自助退款已在 billing 写面）、真实商户查单/退款状态联调、WxPayNotifyLog 的 tradeState/rawSummary 富字段（现记 notifyId/outTradeNo/eventType）。全量 `go vet/build/test ./...` 过。

## 本批（十九～二十三）收尾盘点：离全部完成还差什么（精确清单）

**引擎与外部依赖类（真实调用均未联调）**
1. LLM：平台渠道运营配置（/ops/ai platform-providers 数据接线）、applyFnParams 参数覆盖、ChatGPT Responses 渠道、vision/video 专用选路（visionFromEnv/方舟 resolveVideoProvider）、LlmCallLog PG 记账与账本播种、共享（Redis）配额计数、失败→Mock 降级（刻意不做）、chat 的 persona/memory DB 读取与注入接线。
2. studio：loadDraftContext 账号上下文装载、buildSelectionContext/resolveDraftTarget 的 DB 副作用、platform-format 数据表、禁用词表全表、COVER_STYLES 长表与 rankStylesForPersona、deriveCoverMeta 真实调用接线、出图引擎、方舟真分析、draft/stream 与 cover/video 路由的引擎接线（纯逻辑已备、仍 501）。
3. agent：真实工具注册表（tools*.ts 近 4000 行）、startAgentRun/decidePendingCall 落库、租约/kick/子运行叫醒/定时回写、systemPrompt 上下文装载、/api/v1/runs POST。
4. bot：BotConversation PG 存储、allowCommands 与账号表数据接线、cmdChat 自由对话、图片回填、dispatch 派活与回执/进度卡、飞书/钉钉主动发送、长连接（飞书 WS/企微 aibot/iLink 轮询）、publisher 浏览器驱动、connector 长连接。
5. billing：对账定时触发、internal/pay/refund 运维入口、真实商户联调（支付/退款/查单均未打真实外呼）。
6. 既有遗留：settings 的短信发码、删除级联、chatgpt 五路由、publish test 的 wechat 分支、keys test/check-all 真探测、bots diagnose/test/sync-chats/ilink、automation run-now、workflows/skills/studio 的运行与 LLM 类 501（见各批清单）。

**验证债**：PG 同库回放（全部 PG 实现仅内存契约测试，待测试库）、真实平台/商户/模型三方联调、前端双路在真实 Go 服务上的端到端（tsc 已过、未起服务联测）。

## 进度更新（二十四）：agent 真实工具注册表与 run 落库（53 工具盘点、PG/内存双实现、POST /api/v1/runs 打通到 fake Completer）

- ✅ **工具盘点（实数 53，非约数）**：tools.ts 16、tools-local.ts 9、tools-operate.ts 1、tools-insight.ts 6、tools-content.ts 6、tools-produce.ts 4、tools-draft-plan.ts 2、tools-ledger.ts 3、tools-account.ts 3、tools-gap.ts 1、tools-author.ts 2。`internal/agenttools` 全量注册：**已迁 30 个**（list_topics/list_drafts/read_draft/list_hot/list_competitors/create_draft/add_competitor/list_agents/list_skills/list_schedules/list_browser_tasks/list_accounts/add_account/update_account/compliance_check/search_library/list_materials/read_persona_memory/write_memory/list_publish_plans/create_publish_plan/draft_schedule/draft_workflow/ledger_read/ledger_write/mark_seen/report_capability_gap/author_tool/list_ai_tools/list_recipes/search_past_runs，其中 run_agent 对自主型经 ChildRunner 起子运行、流水线型如实报错）、**明确不可用 23 个**（collect_competitor/generate_topics/dispatch_browser_task/run_skill/run_advisor/generate_image/clip_url/account_performance/work_metrics/list_comments/genes_summary/algorithm_hint/run_shell/read_file/write_file/list_dir/create_recipe/browse_local/record_ai_citation/export_scrape_script/operate_browser + run_agent 流水线分支）：调用即回 `{ok:false,error:"tool_unavailable: …"}`，绝不静默假成功。契约对位：resultForModel 成功 6000/失败 2000 截断、RBAC 按 role 过滤（viewer 无写工具）、白名单收窄、compliance 四档词表按词去重计次、write_memory 形状闸（注入/祈使/能力否定）、台账 botSlug 隔离（空=assistant）、mark_seen 先记后报、竞对 URL 认不出绝不猜。
- ✅ **run 落库**：`store.AgentRunStore`（AgentRun/AgentStep 全字段面）PG+内存双实现同契约（乐观锁 Transition、AppendStep seq 自增与 run.steps 同步、ClaimAgentLease 仅 running 且租约空/过期可抢、waitingOn 反查、按状态计数）；契约测试覆盖内存实现，PG 同库回放仍属验证债。
- ✅ **执行环对齐与持久 Runner**：needsConfirm 改 TS 三档+contract（非 risky 不停、contract 恒停、unattended 非 contract 不停、preauthorized 只豁免勾选、未知档停）；`agent.Runner` 抢租约→装工具→跑环→结局落库（answer/error/pending/waitingOn/messages 折叠/rounds/清租约）；Kick 进程内后台跑+Settle；叫醒 WakeRunsWaitingOn（补 tool 回复→乐观锁转 running→写流水→踢）与 SettleChildRun（run: 令牌终态/超时 24h）；CancelRun 连带终止子运行（只一层）。
- ✅ **POST /api/v1/runs 打通到 fake Completer 级别**：Bearer→建 run（队列纯判定、api 强制 confirm_each、预算按档）→ Kick/同步（测试）→ GET 读真实 steps（awaiting_confirm 带 needsConfirm 提示）→ DELETE 走 Runner 终止。无可用模型渠道仍 501，绝不假装开始。测试全部 fake Completer，**未打真实模型外呼，不得声称真实联调已通**。
- ⚠️ 仍未迁：persona/memory/lessons 上下文装载（现系统提示为通用版）、decidePendingCall 的确认后工具执行与 park 恢复、run.ts 的工具语法纠偏/编造完成闸/追问 appendUserNote、定时 preset 回写与 notifyRunStatus/bot 回执、产物登记（AgentArtifact）、bot 台账 slug 现按模板 id 口径有差、LlmCallLog 计数接线（CallsUsed 现为本轮计数，账本口径见下一项）。

## 进度更新（二十五）：bot PG 会话存储、自由对话 fake 验证、dispatch 纯接线、飞书/钉钉入站回复契约

- ✅ **PG 会话存储**：`*store.Postgres` 实现 `bot.ConversationStore`（BotConversation 表，唯一键 integrationId+chatId upsert）：Load/SetPending/ClearPending/AppendTurns/BindAccount/BindAgent/Reset/Touch 与内存实现同契约（1h turns TTL、绑定不过期、待答槽 10 分钟/原话 1000/只等一条、TrimTurns 8×800、Touch 计数不覆盖未知 chatType）。契约测试以内存实现全量验证（`runConversationContract`），PG 同库回放仍属验证债。webhook 组装改为 PG 优先（`botConvStore`），无 PG 回退进程内。
- ✅ **数据接线**：`bot.Integration` 补 AllowCommands/AgentTemplateID，PG LookupIntegration 同步读出；`botServiceFor` 按集成组装（白名单、账号表经 AgentData 接线，/账号 不再因未接线走引擎闸）。
- ✅ **自由对话**：InboundService 新增 Chat 注入面，chat 决策（/问 与自然语言）带会话 turns 调上游、回复后 AppendTurns 落会话；api 侧经 llm 上游层组装（override 优先、否则租户网关，Mocked 如实回引擎闸）。以 FakeUpstream 验证「/问 → 回复文本」全链，**未打真实模型**。botChat 提示装配仍是简化版（persona/memory DB 注入未迁，见清单）。
- ✅ **dispatch 纯接线**：InboundService 新增 Dispatcher 接口，/执行、/任务、/终止 在注入时分发、未注入回 ErrNeedsEngine；fake Dispatcher 契约测试通过。真 dispatch 未接：派活须先有 OA 身份→memberId 绑定才能按其权限起 run，未就位前不假装派了。
- ✅ **飞书/钉钉入站**：已验签基础上解析文本消息（飞书剥 @_user 提及、双端 msgId 去重）→ Decide/会话 → 纯文本回复经 ReplySender 契约发出；契约测试以 FakeSender 验证回复文本。**主动发送（飞书回复 API/钉钉 sessionWebhook）与长连接仍是闸门**：生产默认 NotMigratedSender 回 501，不假装已发；企微被动回复维持已接真。

## 进度更新（二十六）：studio 上下文装载三条（draft/cover/video）

日期：2026-10-18。

- **draft/stream 已打通**：草稿/选题定位（已有草稿优先、topicId、最高分选题兜底，无选题 400、无账号 400）→ 账号上下文装载（风格指纹/素材/口头禅/已生效记忆子集，`studio.BuildAccountText` 纯装配）→ 选题同步（`BuildSelectionText` + `BuildPlanBlock`，同题作战卡参考未迁、plan 无参考照样成立）→ `BuildDraftMessages` → llm 上游层流式 → `TidyDraft` 确定性清洗（记忆标注/标题/加粗/整行标签子集，platform-format 数据表未迁）→ 落新版本（seq+1、diff 文案、草稿置 editing、偏好记忆 0.3）→ done 带数字飘移告警（`CheckFactDrift` 数字子集；引语/信源子集未迁）。事件序 meta→delta→done/error 与 TS 对齐。无模型渠道仍 501。finishDraft（humanize 改写）未迁：done 不带 humanize 信息。
- **上下文数据面**：新增 `store.StudioDraftStore`（PG/内存双实现）：账号 persona/fingerprint、草稿+选题、可用选题、最高分选题、建草稿并置选题 drafting、智囊团意见。AgentData 补 Draft.TopicID.例行：全部 PG 实现仅内存契约测试，待同库回放（验证债）。
- **cover/generate**：草稿归属 404、无正文无大字 400、参考图/主体图红线校验（`CheckReferenceList`）已迁；文案抽取（`DeriveSystemPrompt`+`ShapeCoverMeta`，用户大字优先）与 `BuildCoverPrompt`、封面红线 `OnImageText` 已接；**出图引擎 `CoverEngine` 保持接口闸门 + fake 注入**，生产无引擎 501；COVER_STYLES 长表与 xhs-cover 技能模板查库未迁（风格名传空）。
- **video/analyze**：JSON 直链（`CheckVideoURL` 平台作品页拦截原文 400）、multipart 25MB 契约已迁；**方舟分析器 `VideoAnalyzer` 保持接口闸门 + fake**，生产 501；大文件转存与真分析未迁。
- 测试：`TestDraftStreamWithFakeUpstream`（fake 上游全链：事件序、tidy 落库、选题置 drafting、无渠道 501、无选题 400）、`TestCoverVideoGatesAndFakes`（404/400/501 闸门序）、studio 上下文纯函数测试（装配/Tidy/飘移/Selection）。旧 `TestSSEGates` 的 cover 期望已更新为迁后契约（草稿不存在 404）。`go vet/build/test` 全过。


## 进度更新（二十七）：LlmCallLog 记账落库与配额共享计数

日期：2026-10-18。

- **记账落库**：新增 `store.LlmLogStore`（PG/内存双实现）：`RecordLlmCall` 全字段对位 Prisma LlmCallLog（含 costUsd/source/runId/byJob/degraded）；计数三口径——`CountLlmCalls`（租户+来源+since、非 mock，配额播种）、`CountRunLlmCalls`（按 runId 非 mock，执行器 callsUsed）、`CountTenantCallsSince`（退款消耗判据，可剔 byJob 代跑行）。契约测试 `TestLlmLogContract` 跑内存实现全量断言；PG 仅编译，待同库回放（验证债）。
- **网关接线**：`llm.UsageRecord` 补 RunID/ByJob/CostUsd，`Recorder` 改带 ctx；`Request` 补 RunID/ByJob 归因字段，agent 引擎每轮请求带 runId；`gatewayParts` 在 store 实现 LlmLogStore 时注入 Recorder 落库，并把 `QuotaGate.LedgerCount` 接到账本计数——配额计数器 key 首次出现按北京时间日/月账本数播种（周期口径与已迁 `llm/quota.go` 的 BeijingDayStart/BeijingMonthStart 一致）。agent Runner 的 `CallsUsed` 改走账本 `CountRunLlmCalls`（store 可用时），进程内 completer 计数降为兜底。
- **未迁标注**：多实例下配额仍为进程内计数器（key 首次靠账本播种可跨进程近似对齐，但同周期并发预占不共享）；真正共享计数（Redis 原子）未迁。costUsd 目前上游未回成本数据恒 0（TS 同为估算口径，未编造）。
- 测试：`TestLlmLogContract`（7 行账本 × 6 个计数断言）；`go vet/build/test ./...` 全过。


## 进度更新（二十八）：遗留 501 纯逻辑清理四项

日期：2026-10-18。逐项盘点 settings/workflows/skills 的分组闸门，清掉纯逻辑可独立完成的四项；其余保留闸门并注明外部依赖（见仍 501 清单）。

- **settings/account/deletion-preview 已迁**：新增 `internal/account` 纯逻辑包（36 项清单顺序/文案与 `lib/account/inventory.ts` 逐字对位、注销计划判定：owner 连带全租户、有其他成员硬拦、成员 scope 不出清单、付费未到期回北京时间 paidUntil）+ `store.DeletionStore`（PG 逐表 count 全 36 项 / 内存按已有态计数，双实现）。执行注销（delete：存根事务+级联删租户）保留闸门。
- **workflows/read-run 已迁**：`store.WorkflowRunReadStore`（PG/内存）按工作区读一条运行（status/stepIndex/log/error/draftId），不存在回「运行记录不存在」。
- **skills/capability/probe 部分迁**：`model:route` 子集只选路不真调（无渠道如实回「选路落在 Mock」）；`channel:*` 要真发测试消息，主动发送未迁前在契约内如实回不可用（`{ok:false,message}`，不假装发了）；其余能力行依赖 capabilityRegistry 未迁，同契约如实回。
- **settings/bots/reveal 已迁**：byok.manage 验权 + 本工作区集成校验后解密回显四项密钥（对位 actRevealBotSecrets；密钥只经响应回本人会话，日志/文档不落值）。
- 测试：`TestLegacyClearFour`（硬拦/清单/read-run/探针两路/reveal 权限）、`internal/account` 计划判定单测；旧 skills/workflows 闸门断言已同步移除迁完项。`go vet/build/test ./...` 全过。


## 进度更新（二十九）：后台 job handler 迁移 4/17 与本批收官盘点

日期：2026-10-18。

- **盘点实数**：TS 共 **17 个 JobName**（16 条定时 + 事件型 `run_agent_loop`），Go `jobs.Schedules` 已补齐 16 条 cron（与 `lib/jobs/schedule-config.ts` 逐条对位，时区 Asia/Shanghai），此前只登记 10 条。
- **已迁 4 个 handler**（`internal/jobs/handlers.go` 注册表，依赖经 `Deps` 注入，未注册者 `Run` 回明确「job handler 未迁」错误，不假装跑了）：
  - `reconcile_orders`：待对账扫描 + `pay.RunReconcile` 逐单隔离；无计费面回 TS 原文 detail；商户查单未接时如实报错（fake 商户测试通过）。
  - `tick_agent_runs`：`agent.Runner.TickAgentRuns` 迁 ①额度到点恢复 ②租约过期接手（只踢）③挂起超时收尾 ④排队提拔 ⑤确认 7 天超时取消（每步封顶与 TS 同数）；⑤跑飞流水线判死与接力清扫未迁。新增 `store.ListAgentRunsByStatus`（PG/内存）。
  - `plan_expiry_notice`：`pay.ExpiryNoticeFor/SentStagesFrom` 纯逻辑逐字移植（含「只发当前档不回头补发」、退款对账 -1 三态 detail）；站内通知落库，机器人 push 未迁。`ExpiryTenants/SentRefIDs/Notify` 经 Deps 注入（fake 测试通过；生产组装待 worker 切换时接 Notification store）。
  - `purge_retention`：13 步全迁（`store.RetentionSteps` PG 全 SQL / 内存已建模子集）：评论正文 90d、封面 90d（钉住不删+摘草稿引用）、提问 90/180d、孤儿日志 190d（只删无租户归属）、陈旧排队先取消、运行记录 90d、浏览器任务过期+清理、截图 30d 只清列、采集记录 90d、爬虫计数 180d、引用回执 180d、注销存根 1125d；步间隔离，失败步进 detail。**removal_resweep（移除申请重扫）未迁**，每轮在 detail 如实标错。
- **未迁 13 个**：`ingest_hot`、`cluster_topics`、`crawl_competitors`、`daily_recommend`、`push_daily_brief`、`replenish_evergreen`、`backfill_metrics`、`optimize_memory`、`generate_reviews`、`weekly_review`、`sweep_local_recipes`、`run_scheduled_agents`、`run_agent_loop`（事件型，由 agent Kick 进程内承担，无独立 handler）。原因均为平台外呼/LLM 生成/主动推送/本机 Chrome 等外部依赖。
- **worker**：只登记打印（含 handlerMigrated 标记）不真跑，避免与 TS worker 双跑；调度执行与 JobRun 记账接线留待切换。
- 测试：jobs 四个 handler fake 测试、`TestTickAgentRuns`、`TestExpiryNoticeFor`；`go vet/build/test ./...` 全过。

### 本批（二十四～二十九）收官：仍 501 / 未迁精确清单

- settings：`automation/run-now`（调度执行）、`keys/providers/test`、`keys/check-all`（真 ping）、`bots/diagnose|test|sync-chats`（真平台出站）、`bots/ilink/qr|status`、`chatgpt/*` 五路由、`account/request-bind-code`（短信网关）、`account/delete`（注销存根事务+级联）、`test publish credential`（微信换 token）。另本机 localBrowser 开关真启 Chrome 闸门。
- skills：`import-url`、`market/fetch|install|check-updates`（远程市场）、`procedures/distill|run`、`recipes/run-now`（LLM/浏览器执行）；`capability/probe` 的 channel 与注册表行如实回不可用（非 501、契约内）。
- workflows：`start`、`presets/dispatch`、`schedules/run-now`（执行引擎）、`health/export-support`（agentHealth 未迁）。
- studio：`draft`（非 stream 的 Server Action 形）、`rewrite`、`coach/optimize|diagnose`、`deflavor`、`title-matrix`、`run-skill`、`revise-by-advice`、`derive`、`export-deliverable`、`export-cards`、`illustrations/plan|run`（LLM/图像）；SSE 三条另见进度（二十六）：draft/stream 已通（无渠道 501）、cover/video 引擎闸门 501。
- bot/SSE：飞书/钉钉主动发送与长连接、企微/飞书/钉钉 handleInbound 的执行体闸门（入站契约已接 Decide，发送未迁）、chat vision。
- agent：工具 53 个中已迁 32、明确不可用 21（清单见进度二十四复核：Unavailable 注册 20 + run_skill 条件不可用；run_agent 仅自主型，流水线型如实报错）。
- 其它：`parser_recipe` 的 learn（骨架学习）、inspiration 正文 clip 摘要管线、internal/pay/refund 真实商户联调、 LLM 平台渠道运营配置/applyFnParams/ChatGPT Responses/vision-video 专用选路、chat 的 persona-memory DB 注入、agent persona/memory 上下文装载与 decidePendingCall/纠偏闸/产物登记/notify、publisher/connector 真实发布。
- **验证债**：全部 PG 实现仅内存契约测试 + 编译通过，未做同库回放；三方（模型/商户/平台）真实联调均未打（本批全程 fake/httptest）。


## 进度更新（三十）：jobs 未迁 13 个逐个盘点，再迁 2 个

日期：2026-10-18。jobs 迁移数 **4 → 6 / 17**。

- **run_agent_loop 已迁**（事件型）：payload.runId 缺失回 TS 原文「缺少 runId」；Runner 经 Deps 注入后 `RunNow` 推进这一次执行；未接 Runner 如实报错。
- **run_scheduled_agents 编排已迁**：`agent.ShouldScheduleRun/ParseWeekdays` 纯判定逐字移植（北京时间、窗口判定、同日不重跑、周几过滤）+ `store.ScheduleTickStore`（PG/内存：窗口小时扫描、闸①今日计数、先抢占后起跑、成果回写、连续失败 3 次自动停用计数）。detail 与 TS 同格式「扫 N · 跑 N · 跳过 N（到上限）· 失败 N · 自动停用 N」。起跑面 `StartScheduled` 经 Deps 注入（fake 测试通过），生产接 workflow/agent 执行前为 nil 时如实报错，不假装跑了。超限通知与起跑后 push 未迁。
- **其余 11 个逐个登记闸门原因**（注册表内 `Run` 回明确错误）：ingest_hot（平台外呼）、cluster_topics（LLM 聚类）、crawl_competitors（平台采集）、daily_recommend（LLM 推荐）、push_daily_brief（机器人主动发送）、replenish_evergreen（LLM 补货）、backfill_metrics（平台回流）、optimize_memory（LLM 记忆学习）、generate_reviews（LLM 复盘）、weekly_review（LLM 周报+推送）、sweep_local_recipes（本机 Chrome）。
- 测试：`TestRunAgentLoopJob`、`TestRunScheduledAgentsJob`（窗口/同日不重跑/未接报错）、`TestGatedJobsReasons`、`TestSchedulePure`。`go vet/build/test ./...` 全过（提交前全量复核）。


## 进度更新（三十一）：workflows/skills/studio 运行与 LLM 类第一批

日期：2026-10-18。

- **skillrun 引擎已迁**（`internal/skillrun`）：模板五占位符渲染（替换函数语义、未知占位符保留）+ 文本技能编排四闸（空正文/技能不存在或下架/跨租户/未安装）→ llm 上游层（generation、0.5）→ 出口闸注入面。image 技能如实回出图闸门错误。
- **studio/run-skill 已打通**：草稿归属与最新版正文闸、账号上下文（指纹/素材/口头禅/记忆子集）与 persona 注入、结果整形回（output/outputKind/skillName/mocked）；无模型渠道 501。fake 上游测试通过（含未安装闸）。
- **workflow 编排已迁**（`internal/workflow`）：步骤解析/标签/花钱判定（坏模板当空、count 钳制、handoff 默认值）+ Runner（建运行行→逐步执行落 log/stepIndex→一步失败就停→终态落库）+ `store.WorkflowRunWriteStore`（PG/内存）。
- **workflows/start 已打通**：模板可见性/无步骤闸后走编排；默认执行器按 kind 接线（skill 步经 slug 反查走 skillrun，其余 kind 与 notify 步回明确未迁错误并如实停步，运行记 failed 不假装 done）；测试可用 fake 执行器验全链。publish 步只建计划的契约在执行器层保留（本批默认执行器未接 publish 步）。
- 仍闸门：workflows 的 presets/dispatch 与 schedules/run-now 依赖 dispatchPreset（agent 派活，下一项一起接）；skills 的 procedures/run、recipes/run-now、market/import-url 等保持闸门（见仍 501 清单）；studio 其余 LLM 类（rewrite/coach/deflavor/title-matrix/derive 等）与 export/illustrations 保持闸门。


## 进度更新（三十二）：agent 剩余纯逻辑（上下文/裁决/纠偏/产物/通知）

日期：2026-10-18。工具迁移数不变（53 中已迁 32、不可用 21）。

- **上下文装载已迁**：`agent.BuildSystemPrompt`（systemPrompt 全文移植：确认档文案三档、派活次序、计划段、采集执行器段、缺口段 + persona/accounts/memory/lessons 四块拼装）与 Runner.SystemContext 注入面；api 侧组装 persona 卡 + 账号上下文（指纹/素材/口头禅/记忆子集）。**教训回路已迁**：`CollectSignals/RenderLessons`（拒绝≥2、失败率≥50% 且 ≥3 次、五类打回标记、追问原文过注入闸、8 条/160 字封顶）+ api 按最近 60 次运行步骤汇信号。accounts 块（账号清单+插件状态）暂回空，标注未迁。
- **decidePendingCall 已迁**：先抢占 pending（`store.ClaimPendingCall` PG/内存，置空者才有权执行，防双击双跑）→ 同步执行那一次调用 → WaitFor 时 park 回 waiting_browser 并恢复 pending；拒绝补 tool 回复 + rejected 流水；只有发起人能裁决。对外端点 `POST /api/v1/runs/{id}/decide` 已接（执行面走工具注册表）。
- **appendUserNote 已迁**：`store.AgentNoteStore`（PG/内存，consumedAt 送达标记）+ Runner.AppendUserNote（发起人校验、空文本闸、终态同运行续跑：rounds 清零/episode+1/预算再给一段）+ DrainNotes 排干面；端点 `POST /api/v1/runs/{id}/notes`。
- **纠偏闸已迁进引擎**：写成正文的工具调用（五形状判据，打回 2 次）、零工具调用编造完成（sample/promise/route_question，打回 2 次到顶判 failed 并回原文案）、摊手未记缺口（打回 1 次不判失败）；调过工具的运行不走编造闸。
- **产物登记已迁**：`agent.ParseArtifacts/ArtifactHref/KindLabel` + `store.AgentArtifactStore`（PG/内存）+ 引擎 ToolResultHook 与裁决路径双咽喉登记（旁路吞错）。
- **通知钩子已接**：`store.NotifyStore.CreateNotification`（once 按 kind+refId 去重）+ Runner.Notify 在 done/failed 时回调，api 组装为站内通知（kind=agent_run、refId 带 episode）。bot 群推送仍未迁（下一项）。


## 进度更新（三十三）：bot 主动发送客户端 + dispatch 真派活（fake 级别）

日期：2026-10-18。jobs 迁移数不变（6/17），工具迁移数不变（53 中已迁 32、不可用 21）。

- **三平台发送客户端已迁纯逻辑面**（`internal/bot/send.go`）：飞书 tenant_access_token/回文本、钉钉 gettoken/群发（cid 前缀分流）/单聊/session webhook 回复、企微 gettoken/应用文本——请求构造、签名（飞书 `timestamp\nsecret` 为 key、钉钉 `ts\nsecret` 为消息）、错误映射（飞书 `msg（code N）`、企微 errcode）逐字对位 TS。`PlatformSender` 按 integrationID 查凭据适配 `bot.ReplySender`；**查无凭据回 ErrSendNotMigrated，生产默认仍 NotMigratedSender，真发送待真机联调**（本批未真外呼）。httptest fake 测试覆盖三平台全链与签名确定性。
- **bot dispatch 真派活已接（fake 级别）**：`bot` 包纯逻辑 `ChatRefOf/ParseChatRef`（只切前两刀）、`StatusLabel`、`IsLiveStatus`、`ResolveDispatch` 四道闸话术（无 sender/未绑定/跨租户或停用/无 content.create，角色口径 owner/admin/editor）；api 层 `botDispatcher` 接已迁 agent 队列：DecideQueue 建行（origin=bot、botChatRef、缺省 unattended）→ Runner.Kick → Tasks 按 botChatRef 圈定本群 → Stop 用 CancelRun。**成员身份绑定（OA 身份→memberId）的存储列未迁：生产默认解析恒未绑定、如实回绑定话术**，解析面以注入函数预留（`botDispatchResolveOverride`），契约测试注入 fake 身份 + fake completer 验证建行→done→Tasks✅→Stop 全链，未绑定不建 run。终态回执发回本群待 PlatformSender 真机联调后接 Notify。
- **workflows presets/dispatch 与 schedules/run-now 已打通（fake 级别）**：`dispatchPresetRun` 对位 dispatchPreset 的可迁面（存在/停用/空目标/指定智能体已不在四闸→DecideQueue 建行 origin=preset|schedule、卡上 authMode/preauthorizedTools→Kick）；新增 `ScheduleMarkDispatched/ScheduleSetLastStatus`（PG/内存）；run-now 的 task 形走 preset 派活并按 countsAsToday 写 lastRunDay（同日再派如实拒），workflow 形同步跑编排并回写 lastStatus；定时派出的 AgentRun 终态经 Runner.Notify 咽喉回写 `MarkScheduleOutcome`（连败 3 次自动停用记账，对位 reportScheduleOutcome；额度失败不计连败的细分口径未迁）。**模板 agentConfig 的工具白名单交集/capAuthMode 解析未迁**：带模板的卡只做模板存在性闸、ToolAllowlist 暂空，标注待迁。
- 测试：`TestFeishuSendFlow/TestFeishuTokenErrorMapping/TestDingtalkSendFlow/TestWecomSendFlow/TestWebhookSigns/TestPlatformSenderGating`、`TestChatRefRoundTrip/TestResolveDispatchGates`、`TestBotDispatchFakeChain`、`TestPresetDispatchAndRunNow`。`go vet/build/test ./...` 全过。真实外呼仍禁止，未做任何真机联调。

## 进度更新（三十四）：publisher/connector 可迁面（executor 包）

日期：2026-10-18。jobs 6/17、工具 32/53 不变。

- **新包 `internal/executor`**（本机执行体 Go 替代面）：盘清 TS `publisher.ts`（342 行）与 `connector.ts`（154 行）后按「契约先迁、驱动闸门」落地。
  - **任务领取契约已迁**：`Client`（x-beacon-ingest-token 头、`{ok:false,error}` 失败映射、20s 超时）——ClaimPublishTasks（GET /api/publish/tasks，注意服务端语义是领取）、Receipt（filled/published/failed）、ClaimBrowserTask（一次一条）、ReportBrowserTask（ok→result/失败→error 截 300、data 附加），与 Go 服务端既有 ingest/publish 口对齐。
  - **纯逻辑已迁**：读网页域名白名单 `IsReadAllowed`（https + origin 全等、拒子串/后缀/非标端口，与 TS 及插件端三方同口径，含落地最终 URL 复验的编排）；发布选择器 8 平台表 + `IsPublishButton`（精确文案白名单 ∧ ¬拒绝名单）与 TS 逐字同口径（未真机校准，文档照 TS 标注）。
  - **编排已迁（fake 驱动验证）**：`Runner.RunBrowserOnce`（只接 open_and_read，其余 kind 如实回失败；派单前验、落地后复验两次白名单）、`RunPublishOnce`（三条硬闸：默认只填不点、标题与正文都成才可能代点、按钮判定在驱动内用 IsPublishButton）、`Check` 自检（version+令牌握手，只读不领活）。
  - **接口闸门（保持未迁）**：`BrowserDriver`（OpenAndRead/FillPublish/ClickPublish）生产实现未迁；**Driver=nil 时 Runner 恒回 ErrBrowserNotMigrated 且绝不发领取请求**（测试钉死服务端零命中）。`cmd/publisher` 已改用 executor 自检并明示闸门；`cmd/connector` 形态判定抽 `Decide` 纯函数（saas/private→0 无需长连接；appliance→2 如实停）+ 测试。
  - **切流条件**：① BrowserDriver 以 Playwright 等价驱动实现并在真机逐平台校准选择器后，publisher 才可从 TS 切到 Go 二进制；② 飞书 WS 建连/心跳/事件解密协议迁入 internal/bot 并 fake WS 测试后，appliance 入站才可从 TS connector.ts 切到 Go connector。在此之前两者继续跑 TS，本批未做任何真机/真实平台验证。
- 测试：`TestIsReadAllowed`（含 evil 子域/http/非标端口反例）、`TestPublishButtonGate`、`TestGatedRunnerNeverClaims`、`TestBrowserTaskContractWithFakeDriver`（含跳转复验）、`TestPublishContractWithFakeDriver`（只填不点/代点/未填全三态）、`TestSelfCheckFake`、`cmd/connector TestDecide`。`go vet/build/test ./...` 全过。

## 进度更新（二十八）：遗留 501 纯逻辑清理四项

日期：2026-10-18。逐项盘点 settings/workflows/skills 的分组闸门，清掉纯逻辑可独立完成的四项；其余保留闸门并注明外部依赖（见文末仍 501 清单）。

- **settings/account/deletion-preview 已迁**：新增 `internal/account` 纯逻辑包（36 项清单顺序/文案与 `lib/account/inventory.ts` 逐字对位、注销计划判定：owner 连带全租户、有其他成员硬拦、成员 scope 不出清单、付费未到期回北京时间 paidUntil）+ `store.DeletionStore`（PG 逐表 count 全 36 项 / 内存按已有态计数，双实现）。执行注销（delete：存根事务+级联删租户）保留闸门。
- **workflows/read-run 已迁**：`store.WorkflowRunReadStore`（PG/内存）按工作区读一条运行（status/stepIndex/log/error/draftId），不存在回「运行记录不存在」。
- **skills/capability/probe 部分迁**：`model:route` 子集只选路不真调（无渠道如实回「选路落在 Mock」）；`channel:*` 要真发测试消息，主动发送未迁前在契约内如实回不可用（`{ok:false,message}`，不假装发了）；其余能力行依赖 capabilityRegistry 未迁，同契约如实回。
- **settings/bots/reveal 已迁**：byok.manage 验权 + 本工作区集成校验后解密回显四项密钥（对位 actRevealBotSecrets；密钥只经响应回本人会话，日志/文档不落值）。
- 测试：`TestLegacyClearFour`（硬拦/清单/read-run/探针两路/reveal 权限）、`internal/account` 计划判定单测；旧 skills/workflows 闸门断言已同步移除迁完项。`go vet/build/test ./...` 全过。


## 进度更新（三十五）：批1–批6 代码完成（2026-10-18 晚）

日期：2026-10-18。状态口径：**代码完成、契约测试通过、真渠道联调未做；未全量切换**（线上仍 Next 主流量，Go 仅灰度只读分流，本批未改任何线上流量）。

- 批1 studio/LLM 面 `32f4a70`：ChatGPT Responses 真调用、出图（Seedream 兼容）/方舟视频引擎组装、studio 12 条、topics/ingest/extension/parser 的 LLM 真路径、OOXML 本地渲染。Gate/Stub 47→28。
- 批2 jobs `6f5b6f1`：11 个未迁 job 全注册为通道闸门、自研 Scheduler+JobRun 记账；`BEACON_GO_WORKER_ENABLED` 默认关防双跑。未迁 11→0。
- 批3 agent 工具 `880b10d`：20 个 Unavailable 工具全接真 Run（无通道回具体配置名）；本机沙箱执行器默认关+双闸。Unavailable 20→0。
- 批4 settings/skills `d6e70b6`：短信、provider 真 ping、bots 诊断/测试、注销双闸、chatgpt device-code、微信凭证真验、skills 市场/执行。Gate/Stub 28→4。
- 批5 bot/publisher `4a3ff57`：飞书 WS（官方 SDK，WS 路补去重且落库）、企微 aibot WS、钉钉 Stream 官方协议新研（TS 无参考）、rod 驱动、发布领取乐观锁+回执状态校验防双发、connector/publisher 配置闸门组装。
- 批6 支付/回放 `7c64e71`：v1 browser-tasks 真接口、内部退款管理员令牌闸、诊断包导出、worker wxpay 查单组装、cmd/replay 初版。Gate/Stub 4→0。
- 验证：每批 gofmt 无输出、go vet、go build（vendor）、go test -count=1 全绿；批6 后顶层 PASS 174。

## 进度更新（三十六）：replay 只读完善与真库只读验证（本次）

日期：2026-10-18 22:xx（北京时间，提交见 git log 本节对应提交）。

- `cmd/replay` check 模式完善：计数/抽样全走 pgx ReadOnly Tx、SQL 清单经 IsReadOnlySQL 闸、每条独立 Tx 防首错 25P02 连锁、 PG 错误只报码、副本回放 GuardCopy 拒绝空/同源/生产特征（均有测试）。
- 顺手修真 bug：`store.NewPostgres` 的 search_path 在 Supabase/pgbouncer 下未生效（实测 `"$user",public`），已加 AfterConnect 参数化 `set_config` 兜底，真库复测 search_path=beacon,public 生效。
- 真库只读验证（仅用 DATABASE_URL 做只读 check，未写、未打印连接串）：目标表 beacon.BrowserTask/JobRun/PaymentOrder/PublishTask 存在；计数 BrowserTask pending 0 / claimed 0 / done近7天 2、PublishTask ready 0、PaymentOrder created 5 / paid 2、JobRun failed近7天 0；抽样 BrowserTask 近5 条状态 done/failed/cancelled 混合。退款表真名 WxPayRefund 已修正进清单。
- 未做：可写回放未对任何副本执行（无明确副本连接）；其余真渠道联调见后续进度节，配置只列名不落值。

## 进度更新（三十七）：联调第一轮（只读+最小调用，2026-10-18 22:5x 北京时间）

- 同库回放只读验证已做（见三十六）：生产库仅只读 check，未写回放；可写回放无明确副本连接，未执行。
- LLM 最小真调用已做：用 beacon.env（BEACON_ENV=dev）中的 BEACON_DEFAULT_LLM_* 一次最小请求，HTTP 200，延迟约 1957ms，返回模型 MiniMax-Text-01，usage total_tokens=559。未用生产 LLM 配置，未做大用量调用。
- 出图/方舟：未找到被指定为出图/方舟的配置（无 BEACON_IMAGE_LLM_*，租户豆包 BYOK 未核），未真跑，待该类配置到位。
- bot 发送：只读盘点 BotIntegration 共 3 条（feishu 启用 1、wechat 启用 1、feishu 停用 1），label 无 test/测试标记，无法确认测试应用，未发送。
- 支付：BEACON_PAY_VENDOR=wxpay 且 BEACON_ENV=prod、支付配置名无 TEST 标记，判定为正式商户，未试错。
- 短信：BEACON_SMS_VENDOR=volcengine（生产账号类），无 Beacon 明确测试号码策略，未发码。
- publisher：无可确认的测试号/CDP 环境，未领活。
- 以上未试项均保留代码闸门，配置名清单见各批回报；判断依据为配置所在文件类别（production/dev）、BEACON_ENV 值与配置名 TEST 标记，不含任何密钥值。

## 进度更新（三十八）：组装核查与流式真调用（2026-10-18 23:2x 北京时间）

- 22:56 六提交（回顾）：`91eca9f` replay 只读完善与 search_path 修复、`658f42d` agent 五通道、`97b2bfb` 选择器对账与死闸门清理、`a5230aa` 凭证/bot 闸门口径、`39eba31` 切流模板与互斥闸测试、`d714d2c` 联调记录（三十七）。
- 同库只读真验（已做）：生产库仅只读 check，计数 BrowserTask pending 0、PaymentOrder created 5、JobRun failed 近7天 0 等，未写回放。
- LLM 最小真调用（已做）：非流式 200、usage total_tokens 559；本轮流式（同 dev 类 BEACON_DEFAULT_LLM_*）HTTP 200、text/event-stream、事件 2、内容块 1、首事件约 1604ms、总约 1704ms、正文 2 字；该上游以 EOF 收尾不发 [DONE]，Go 侧以 channel 关闭兼容（新增契约测试 `TestOpenAIStreamWithoutDoneEOF`，提交 `a00cd12`），无代码 bug 需修。
- search_path 修复（已合 `91eca9f`）：AfterConnect 参数化 set_config，真库复测生效。
- store 防御回退核查（本批 `c1a9004`）：PG 以编译期断言证明实现 api 层全部 25+ 个 store 接口及 ad-hoc 接口，生产组装（DATABASE_URL→PG）不会误触发；发现并补齐 Memory 缺失的 NotifyStore（CreateNotification once 去重），api 层组装可达测试通过；39 处 notMigrated 计数不变——回退按要求保留，目标是组装路径不误触发而非删回退。
- 仍写明：真联调未全做（出图/方舟、bot 测试应用、支付测试商户、短信测试策略、publisher 测试号、可写副本回放均未做，卡点配置名见各批回报）；未全量切流，线上仍 Next 主流量、Go 仅灰度只读分流。

## 进度更新（三十九）：剩余闸门清理、切流自检与 draft/stream 真调用（2026-10-18 23:5x 北京时间）

- bot 派活绑定查询已接（`717fc0c`）：store.MemberBindingByOaIdentity 查 Member.oaIdentity 合成列（大小写敏感、active、tenant 与 workspace 对账），dispatch resolver 生产路径不再恒未绑定；未绑定仍如实回绑定话术。测试 TestBotDispatchBindingFromStore 通过。
- 二号 executor 子项拣入（原 `82d1698` → 主线 `c667d46`）：只碰 internal/executor 6 文件（逐平台 fake-DOM 填充、Screenshot 回执契约），主线 cherry-pick 无冲突，拣入后 gofmt/vet/build/test 全绿（20 包 ok），与二号分支 executor 目录 diff 为空，验收结论：通过。
- studio idea 真展开 + bot 对话账号上下文（`19abf8a`）：create-draft 的 idea 模式接 llmCall 真展开落 ai 版本，无渠道明确 501；botChat 装载账号指纹/素材/记忆（复用 studioAccountText）。notMigrated 计数 39→38。
- 切流自检（`89f6e42`）：gray 与 /api/app 模板口径一致（GET/HEAD→Go、写回落 Next、同一 @beacon_go_next）；verify-go-api.sh 对线上只读干跑 exit=0（version 200、v1/runs 404、competitor 401），未切流量；记录已写 docs/Go切流检查清单.md。
- studio draft/stream 真调用（`5a85308`，23:4x 北京时间）：用 dev 类 BEACON_DEFAULT_LLM_*（只列名）在本地内存组装下真跑 POST /api/studio/draft/stream，HTTP 200、SSE meta/delta/done 齐、草稿版本落库、记账 0→1 行，耗时约 9.85s（门控集成测试 TestStudioDraftStreamRealEnv，平时跳过）。
- LLM 记账只读核查（生产库只读）：LlmCallLog 总 35850、近7天 3444、mocked 2124、非 mock 33726；fn 分布 scoring 30817、compliance 4460、chat 221、advisor 162、generation 131、diagnosis 59（仅计数，未读内容）。
- 仍未全做：出图/方舟真调用（缺 BEACON_IMAGE_LLM_* 与租户豆包 BYOK 核实）、bot 测试应用发送（无 test 标记集成）、支付测试商户（现正式商户不试错）、短信测试策略、publisher 测试号真跑、可写副本回放。未全量切流：线上仍 Next 主流量，Go 仅灰度只读分流，本批未改任何线上流量。
