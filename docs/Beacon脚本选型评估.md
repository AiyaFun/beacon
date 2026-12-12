# Beacon 脚本选型评估：Colly / Python / Mojo

> 日期：2026-10-17（Asia/Shanghai）｜分支：`beacon-go-rewrite`｜范围：只评估与写文档，未引入依赖、未部署、未切流量、未连生产。
> 盘点方法：Mac mini 上 `find/grep` 全仓（排除 `node_modules/.next/.git`）、读 `scripts/` 文件头、`backend-go/go.mod`、`/tmp/bench2.py` 与既有性能文档；Colly/Mojo 状态用官方页/GitHub 核实（来源见文末）。

## 0. 最终定版（aiya 2026-10-17 确认，覆盖上一版结论，本节为准）

> 口径：脚本基本由 AI coding 完成，**只看最终效果，不看工期**；不改运行中服务、不部署、不切流量。本文只做规划更新。

**定版一句话：能用 Go 的全部收拢到 Go，Python 只留「极复杂 Pandas 交叉统计/画图或 PyTorch 本地模型」与「顶级反爬需抄现成 Python/JS 逆向代码」两个例外，Mojo 暂不引入。**

### 0.1 一页建议（可直接给 boss）

**建议拍板：Beacon 脚本层统一为 Go，Python 降为两个例外工具，Mojo 不引入。**

| 事项 | 定版 |
|---|---|
| 默认脚本语言 | **Go**。凡新写脚本、以及现有脚本下次改动时，先问「Go 能不能做」——能就用 Go，不再新增 Python/TS 脚本 |
| 爬虫 | **Go：Colly 管静态多页抓取（限速/去重/分页/重试），go-rod 管 JS 渲染与登录态浏览器执行（在本机驱动用户自己的 Chrome/CDP）**。插件留在浏览器内执行页面读取，后端任务领取、调度与结果处理也归 Go。两者都在 Go 内，与 Go 后端的并发、单二进制部署、长期运行稳定性一致 |
| 数据清洗 / 数据对账 | **Go**。常规清洗、入库前规整、订单与数据对账（含资金对账执行）全部 Go 写；不再把对账默认交给 pandas |
| 压测工具 | **Go**（goroutine 客户端或 k6/vegeta）。Python 客户端已实测约 2 万 QPS 先见顶，逼极限必须 Go |
| 稍复杂的运维脚本 | **Go**（体检、诊断、清理、同步、打包辅助等）。简单系统命令编排（pg_dump、docker、cron 入口）保留 Shell 薄入口，复杂判断逻辑收进 Go |
| Python 例外 ① | **极其复杂的交叉统计分析/画图，或接 PyTorch/本地 AI 模型时**才用 Python（pandas/Matplotlib/PyTorch 的最终产出效果 Go 生态替代不了） |
| Python 例外 ② | **遇到顶级反爬盾（如瑞数、五秒盾）需要直接抄 GitHub 现成 Python/JS 逆向破解代码时**才用 Python/JS，且隔离运行、不进产品主链、不作长期依赖 |
| Mojo | **暂不引入**，任何脚本不分配给 Mojo |
| 现有脚本怎么办 | **不推倒重写、不停现行脚本**：现行 TS/Shell 先照常跑，归属按 §5.2 逐个定为目标态；每个脚本下次因业务要改动时，顺势用 Go 重写并替换。理由是最终效果——已在真实数据上验证过的逻辑，换语言重写的回归风险本身就是效果损失，与工期无关 |
| 合规红线不变 | 服务端抓取继续守 robots/SSRF/只抓公开内容；**登录态与 JS 渲染只在用户自己的浏览器范围内做（本机 go-rod 连用户已手动登录的 Chrome，或插件在用户浏览器内读已渲染页），不能模拟登录（不自动输账号密码/验证码、不解验证码）、不能导出用户 Cookie（不读取/不传输/不落库任何 Cookie 与登录凭据）**。反爬例外只用于合法授权范围内对自有目标的访问验证，不扩展采集面 |

**拍板只需确认三件事**：① 同意脚本层以 Go 为唯一默认；② 同意 Python 两个例外清单（清单外不再新写 Python）；③ 同意现有脚本「下次改动时迁 Go」的渐进替换，而非一次性重写。

---
## 1. Beacon 现有自动化脚本盘点（仓库实测）

先纠正一个前提：**仓库里入库的 Python 脚本为 0 个**。Beacon 真正的脚本层是 TypeScript（tsx）+ Shell，Python 只以「测量机 /tmp 临时脚本」形态存在。

| 类别 | 数量/位置 | 具体在做什么 |
|---|---|---|
| 入库 Python | **0 个**（全仓 `*.py` = 0，`*.mojo` = 0） | 无。仓库对 Python 的引用只有文档里的 `python-pptx` 验收说明、桌面打包里一句 `python3 -c` 读版本号 |
| 入库 TS 脚本 | `scripts/*.ts` 共 **19 个** | 见下分四组 |
| 入库 Shell | `scripts/*.sh` 9 个 + `deploy/*.sh`、`desktop/build-mac.sh` 等 | 备份/恢复/部署闸门/证书/整机安装/桌面签名打包 |
| Go 代码 | `backend-go/` 42 个 `.go`（5 个 `cmd/*/main.go`、7 个测试文件） | 是**产品二进制**（server/worker/connector/mcp/publisher，对应 TS 的 `connector.ts`/`publisher.ts`/`mcp-server.ts`/`worker.ts`），不是自动化脚本；`go.mod` 只引一个第三方驱动 `pgx/v5`，其余全标准库 |
| 临时 Python（未入库） | 测量机 `/tmp/bench.py`、`/tmp/bench2.py` + 若干 `/tmp/*.py` 改文件小脚本 | 压测客户端 + 一次性文本替换/生成代码的胶水，用完即弃 |

### 1.1 `scripts/*.ts` 19 个分组

- **一次性运维清理（4）**：`clean-fallback-profile-posts.ts`、`clean-mock-competitor-posts.ts`、`purge-mock-hotitems.ts`、（偏运营）`removal-requests.ts`（PIPL 移除申请处理台）。特征：直连 Prisma、要复用 `lib/` 的领域规则（如去重口径、停采闸），跑完即封存。
- **生产运营（4）**：`sync-system-data.ts`（词库/规则增量同步，默认 dry-run）、`seed-demo.ts`（演示租户幂等灌注）、`reembed.ts`（换嵌入模型后重算向量）、`seo-push.ts`（IndexNow/百度推送，默认只打印）。
- **打包发布（4）**：`pack-extension.ts`、`pack-desktop.ts`、`pack-appliance.ts`、`privacy-page.ts`（+`store-screenshots.ts` 生成商店截图）。特征：调本地文件系统/Chrome/签名产物，与 Node 生态绑定。
- **体检验证（6）**：`preflight.ts`（上线体检）、`verify-flows.ts`（核心流程逐条实跑）、`test-auth/test-brains/test-jobs.ts`、`diag-feishu-bot.ts`（飞书机器人分步体检，凭据只读环境变量）。

共同点：**几乎全部要复用 `lib/` 的业务代码与 Prisma schema**。这是它们必须留在 TS（或等 Go 迁完对应域后跟去 Go）的根本原因，与语言优劣无关。

### 1.2 Shell 脚本

`backup.sh/cron-backup.sh/restore.sh/restore-drill.sh`（pg_dump 备份恢复演练）、`deploy-gate/deploy-prepare/deploy-swap.sh`（部署闸门与零中断切换）、`db-init-supabase.sh`、`publish-github.sh`、`deploy/cert.sh`、`deploy/appliance/{install,update}.sh`。特征：编排系统命令（pg_dump/docker/tar/代码签名），Shell 是正确工具，无替代讨论。

### 1.3 唯一的 Python 正式用途：压测客户端

`docs/Beacon新旧性能对比.md` 记录：TS vs Go 对比用**同一个 Python 客户端**（标准库 `http.client`、keep-alive 长连接、零第三方依赖），预热 100 次 + 每接口 1000 次 + 并发 2000 请求。两个关键事实：

1. 第一轮因每请求新建连接打出约 1.6 万 TIME_WAIT、临时端口耗尽而整轮作废，改 keep-alive 后才有效——说明压测脚本的价值在**口径可复现**，不在语言。
2. 文档已自认「Python 客户端本身在约 2 万 QPS 附近接近上限，Go 的数字可能被客户端压低；服务端真实上限需换 ab/wrk 或多机客户端复测」。即：**Python 压测已到天花板，正式复测应换 Go 客户端（或 wrk/hey），不是换 Colly/Mojo。**

另：Mac mini 系统 Python 为 3.9.6（Xcode 自带），只装了 `requests`，无 pandas/numpy/httpx。所以「用 pandas 对账」目前也只是设想，真要用得先建 venv 并锁版本。

### 1.4 对账类脚本的现状

- 订单对账不是脚本，是产品 job：TS `lib/jobs/handlers.ts` 的 `reconcile_orders`（每 10 分钟兜「钱收了、套餐没发」），Go 侧 `backend-go/internal/jobs/jobs.go` 仅登记时刻、handler 未迁。
- 数据对账靠 `tests/schema-parity.test.ts` 等契约测试 + `verify-flows.ts`，也不是 Python。
- 结论：Beacon 目前**没有**「Python 数据对账」这条线；待写的只读报表/探索类活，才是 Python 的潜在位置（见 §5）。

### 1.5 真正的抓取/采集在哪（不在 scripts/）

| 通道 | 位置 | 形态 | Colly 可否替代 |
|---|---|---|---|
| 热榜 API 适配器 | `lib/adapters/{dailyhot,hot60s,rsshub,baidu,youtube-hot}.ts` | 服务端 fetch 公开 JSON/HTML（百度抓 `top.baidu.com` 内嵌 JSON） | 部分（见 §2） |
| 服务端网页抓取 | `lib/web/fetch.ts`（`safeFetch`，全站唯一入口）+ `lib/web/robots.ts` + SSRF 护栏 | 带 robots/SSRF/重定向逐跳校验/2MB 上限的单页抓取 | 否（护栏自研，Colly 不提供等价物） |
| 任意站点配方 | `lib/scrape/{recipe,sweep,record,json-capture,platform-*.}.ts` | 学一次配方→按选择器采已渲染 DOM；被动捕获页面 JSON；LLM 推断+逐 token 验证 | 否（核心是学习/验证与合规闸，不是爬取器） |
| 浏览器采集 | `lib/browser/local*.ts`（CDP）、`lib/browser-task/`、`extension/content/*.js` | 用户自己浏览器里读已登录/已渲染页面（抖音/小红书/B站等） | Colly 否；**go-rod 是定版执行端**（后端 Go 驱动本机 Chrome），插件留在浏览器内执行——详见 §2.3 红线 |

## 2. Go 爬虫层（Colly + go-rod）能替代哪部分、替不了哪部分

Colly 现状（2026-10 核实）：最新稳定版 v2.3.0（2025-12-04，要求 Go 1.24+），能力为按域名限并发/延迟、Cookie/会话、同步/异步/并行、缓存、robots.txt、分布式；本质是带爬取编排的 HTTP 客户端，**没有 JavaScript 引擎**。JS 渲染这一缺口在定版中由 **go-rod** 补齐：go-rod 是 Go 的 Chrome/CDP 驱动库（无头/有头 Chrome、等待元素、网络拦截、storage state），与 Beacon 已有的 CDP 本机浏览器路线同构。因此 Go 爬虫层是「Colly（静态）+ go-rod（渲染）」的组合，不再是 Colly 单打。

### 2.1 Go 爬虫层覆盖的（定版归属）

- **静态多页公开爬取**：Colly——列表→详情、分页、链接发现、按域限速、去重、重试。
- **单接口/单页抓取**进产品链：同在 Go 服务内用标准库或 Colly 轻量取数（形态按 §5 表，不为统一框架硬套）。
- **需 JS 渲染的公开页面**：go-rod 驱动 Chrome 取渲染后 DOM/JSON，再交 Go 解析入库。
- **本机浏览器配方扫描类活**（现 `lib/scrape/sweep.ts` 形态）：目标态 go-rod，与本机 CDP 路线同构。
- 现有热榜/竞对适配器（`lib/adapters/*`）迁 Go 时按上列形态落位。

### 2.2 Go 爬虫层替不了 / 不该替的

| 活 | 为什么 | 定版归属 |
|---|---|---|
| 用户登录态采集（抖音/小红书/B站等竞对与自有号） | 登录态归属用户本人浏览器；执行可以自动化，**登录动作本身不能自动化**（见 §2.3） | **Go（go-rod）驱动本机已登录 Chrome + 插件在浏览器内执行**；后端领取/调度/结果处理归 Go |
| 任意站点配方学习/进化 | 核心是骨架→LLM 推断→逐 token 验证→合规闸，爬只是最后一步 | 学习链随 ingest 域迁 Go；**执行端 Go（go-rod）/插件**，学习与验证逻辑不交爬虫库 |
| 极复杂交叉统计/画图、PyTorch 本地模型 | Go 数据/绘图/模型生态的最终产出效果替代不了 pandas/PyTorch | **Python 例外 ①** |
| 顶级反爬盾（瑞数、五秒盾等）逆向 | 现成可用实现集中在 GitHub 的 Python/JS 逆向代码，直接复用的最终成功率最高 | **Python/JS 例外 ②**，隔离运行 |
| 数据清洗/对账/压测/复杂运维 | 不是爬虫问题，Colly/go-rod 不相关 | Go（见 §5） |
| `safeFetch` 级 SSRF/robots 语义 | Colly/go-rod 自带能力不含 Beacon 的逐跳重定向校验、SSRF 钉死 DNS、敏感域名名单、留存上限 | Go 自研护栏复刻 `lib/web/*`，爬虫跑在护栏内 |

### 2.3 Colly 与 go-rod 的分工，以及浏览器通道的合规红线（定版）

**分工判据只看页面形态，不看站点名：**

| 页面/任务形态 | 用谁 | 理由 |
|---|---|---|
| 静态 HTML/JSON、多页翻页与链接发现 | **Colly** | 无浏览器开销，限速/去重/重试/并发是其原生语义，吞吐与稳定性最好 |
| 内容要 JS 执行后才出现（SPA、懒加载、渲染后 DOM/页面内 JSON） | **go-rod** | Colly 无 JS 引擎得 0 分；go-rod 驱动真实 Chrome 取渲染结果 |
| 需要用户登录态才能看到的内容 | **go-rod（本机）或插件（二选一按任务来源）** | go-rod 连**用户本机已手动登录**的 Chrome 执行本机任务；插件承接「任务下发到用户浏览器」的批量采集。两条路的后端领取、限频、去重与结果入库统一归 Go |
| 带登录的批量采集（多竞对/多账号轮采） | **Go 调度 + 上列执行端** | 批量体现在后端的排队、按工作区/账号去重、每轮封顶与失败隔离（现 `lib/jobs/handlers.ts` 的浏览器任务分发语义），不体现在「多开浏览器模拟多人」 |
| 静态抓取中途发现需要渲染 | 该任务整体转 go-rod，不在 Colly 里塞浏览器补丁 | 形态切换在任务级完成，保持两条链各自简单可测 |

**合规红线（go-rod 与插件共同适用，写进实现与守卫测试，不只写在文档里）：**

1. **只在用户浏览器范围内**：执行端只在本机（用户设备/整机）连用户自己的 Chrome 配置或在用户浏览器插件内运行；不在服务端机房部署浏览器集群托管用户会话，不把用户浏览器会话搬到云端。
2. **不能模拟登录**：不自动输入账号/密码/短信验证码，不解滑块/点选等验证码，不绕登录墙与安全验证。撞上未登录/登录过期时停下并走既有 `needs_login` 通知，由用户**手动**在自己浏览器里登录后再继续（现行语义不变）。
3. **不能导出用户 Cookie**：禁止读取、导出、传输、落库 Cookie 及 localStorage 中的登录凭据/令牌；go-rod 侧不得以导出为目的调用 Cookie 读取类 CDP 接口。回传后端的只有页面上已渲染的公开内容与配方声明的字段值（与现行「只回字段、不回原始载荷」的口径一致），更不许拿登录态去在浏览器外重放平台接口。
4. 附带既有规矩继续有效：无人值守时不抢焦点、撞登录墙跳过、只读已渲染公开内容、服务端主动抓取守 robots/SSRF（§2.2 护栏）。

## 3. 按最终口径重判：六类活的归属与理由（只看效果）

评判维度：最终效果、性能、稳定性、可维护生态。不计工期与代码量。本节结论已被 §0 定版吸收，此处留判定依据。

| 活 | 定版归属 | 效果依据 |
|---|---|---|
| 多页公开爬取 | **Go + Colly** | 按域并发/限速/去重/重试是爬取专用运行时语义；Go 并发与单二进制的长期稳定性最好。Python Scrapy 生态更老，但 Beacon 量级用不上其增量，运行时与部署面反而扣分 |
| 单接口抓取 | **Go**（标准库或 Colly 轻量形态） | 抓取效果三方无差，落产品链时比的是长期运行稳定性，Go 赢；「抓完直接做极复杂统计」才整体转 Python 例外 ① |
| 登录态 / JS 渲染 | **Go（go-rod）+ 插件在浏览器内执行** | Colly 无 JS 引擎（得 0 分），go-rod 补齐后 Go 内闭环，且能复用用户已手动登录的本机 Chrome；Python Playwright 效果同样强，但定版不在服务端新开 Python 渲染链。登录态的边界由 §2.3 红线划定（只在用户浏览器范围内、不模拟登录、不导出 Cookie） |
| 数据处理（清洗/对账） | **Go**；极复杂交叉统计/画图除外 | 常规清洗、对账是确定性规则+事务/幂等，与产品同栈 Go 的最终可靠性最好。只有交叉统计复杂度高到 Go 表达明显劣于 pandas、或需画图/PyTorch 时，才触发 Python 例外 ①——例外按「复杂度/产出形态」触发，不按「顺手」触发 |
| 压测逼极限 | **Go** | 实测 Python 客户端约 2 万 QPS 先于服务端见顶，数字失真即效果失败；Go goroutine/k6/vegeta 能测到服务端先满。Colly/go-rod 均不参赛 |
| 一次性运维 | **稍复杂的归 Go；极简单系统编排留 Shell 薄入口；绑定 Prisma/`lib/` 既有规则的现行 TS 脚本下次改动时迁 Go** | AI coding 下 Go 写运维的最终产出在类型、错误处理、单二进制分发上更稳；已验证的 TS 逻辑立即重写有回归风险（效果项），故渐进替换。Python 不再是一次性运维的默认，仅两个例外场景出现 |

与上一版的区别：上一版把「数据处理、对账分析、一次性运维」判给 Python（生态效果论）；本版按 aiya 最终口径改为 **Go 默认收拢**，Python 收缩为两个明确例外。生态差距的处理方式也变了：常规活接受 Go 生态较薄但同栈稳定的最终效果，只在极复杂统计/画图/本地模型这种效果差距大到不可接受的点上，才开 Python 例外。

## 4. Mojo 现状（2026-10 核实）

- **版本与成熟度**：Mojo 于 **2026-08-11 发布 1.0**，最新稳定版 **1.1.0（2026-09-17）**；官方称核心语言已稳定、1.x 以增量为主，但**标准库只有一小批 API 被标记 stable**（`String/List/Span/Optional` 等起步），**ABI 尚不稳定**，`async/await` 明确未稳定。Modular 自称已在自家 MAX/云基础设施生产使用——那是 AI 推理基础设施场景，不等于通用脚本/Web 生态成熟。
- **生态**：官方包页仍以社区小库为主；HTTP/Web 方向有社区项目（如 Flare、Lightbug 系），但无 Django/FastAPI 量级的成熟框架与包管理体系；官方路线图里「打包与包管理、更广生态」仍在建设中。对 Beacon 要的抓取/HTTP/DB/JSON 日常活，没有现成生产级拼图。
- **与 Python 互操作**：官方支持双向互操作（Mojo 调 CPython 模块、Python 导入编译后的 Mojo 模块），但要求 **Python 3.10–3.14**；Mac mini 系统 Python 是 **3.9.6，不达标**，要先装新 Python 并管 venv——等于为了 Mojo 先把 Python 环境正式化，与「用 Mojo 替代 Python」的初衷相悖。
- **与 Go 互操作**：无官方原生通道。只能走 Mojo 编译共享库 + Go cgo，或子进程/IPC。前者在 ABI 不稳定期维护成本高，后者就是多进程胶水，哪条都不是「Go+Mojo」宣传图里的无缝组合。
- **本机/服务器落地成本**：Mojo 支持 macOS Sequoia 15+、Apple Silicon M1–M5（官方「已知兼容」列表）；本机为更新的芯片与 macOS 27，**需先实测验证，不能默认兼容**。本机目前未装 Mojo/Modular 工具链。服务器侧（现有 Docker 编排为 Node web/worker + nginx + redis）要新增 Mojo 构建与运行时，且整机版面向用户 Mac 分发，预装新运行时不现实。
- **Beacon 有没有 Mojo 的活**：没有。Beacon 的瓶颈在外部服务（LLM 网关、平台通道）与 DB 写，`docs/Beacon新旧性能对比.md` 已明确重业务（LLM 流式、抓取解析、Agent 编排）瓶颈不在框架/算力；本地无 GPU kernel、无张量计算热路径，向量嵌入走 API。Mojo 的主场（CPU/GPU 高性能内核、MAX 推理）与 Beacon 当前负载不重叠。

**只看效果的胜负（工期不计）：**
- **赢在哪**：自包含数值内核——数据全程留在 Mojo 内、热点是 SIMD/GPU 计算时（自定义 kernel、本地推理的算子层、MAX 路线），Mojo 的性能上限高于 Go（有 GC、无 GPU 路线）与纯 Python（但不必然高于已调 C/CUDA 的 NumPy/PyTorch——对方的「慢语言」外壳下是几十年优化的原生库，Mojo 要赢必须赢在对方没有的自定义内核上）。
- **输在哪（全是效果项，非工期）**：① 生态即效果——pandas 级表格、成熟 HTTP/DB/HTML 解析、调度与可观测，在 Mojo 侧或缺失或社区小库，脚本层日常活的最终可靠度直接打折；② 互操作稳定性——调 Python 要背 CPython 3.10–3.14 且热点跨边界即丢性能，接 Go 只有 C-ABI/cgo/子进程一条窄路；③ ABI 未稳定——升级碎裂风险落在已交付产物上，是稳定性而非工期问题；④ async 未稳定——恰压在 Beacon 脚本层最常用的 I/O 形态上。
- **Beacon 对照**：脚本层全是 I/O 型（抓取、API、DB、文件），数值内核型活为零；唯一沾边的向量/嵌入走外部 API。故 Mojo 的赢面在 Beacon 无落点，输面全落在日常活上。

**判定（定版）：Mojo 不引入，脚本层不分配任何活给它。** 它解决的问题 Beacon 没有，它的短板恰好全压在 Beacon 每天要用的地方；数值批处理真出现时，定版顺序也是先用生态已兑现的 Python（NumPy/Polars/PyTorch）或 Go，而不是把定版押在 ABI 未稳的运行时上。

## 5. 最终定版：分工与现有盘点清单逐个分派

### 5.1 定版分工表（新活按此唯一定归属）

| 活 | 定版归属 |
|---|---|
| 服务端公开多页爬取 | Go + Colly |
| 需 JS 渲染的公开页面抓取 / 本机浏览器扫描执行端 | Go + go-rod |
| 服务端单接口/单页抓取（进产品链） | Go（标准库或 Colly 轻量形态），护栏复刻 `lib/web/*`（robots/SSRF/敏感域名/留存） |
| 数据清洗、数据规整、数据对账（含资金对账执行 `reconcile_orders` 等） | Go |
| 周期性产品任务（`ingest_hot`/`crawl_competitors`/`backfill_metrics`/`sweep_local_recipes` 等） | Go worker（sweep 执行端 go-rod） |
| 压测工具（正式复测、逼极限） | Go（自写 goroutine 客户端或 k6/vegeta） |
| 稍复杂的运维脚本（体检、诊断、清理、同步、打包辅助、导出） | Go |
| 简单系统编排（pg_dump/docker/tar/cron 入口） | Shell 薄入口保留，复杂判断收进 Go |
| 极其复杂的交叉统计分析/画图、PyTorch/本地 AI 模型 | **Python 例外 ①** |
| 顶级反爬盾（瑞数、五秒盾等）需抄 GitHub 现成 Python/JS 逆向代码 | **Python/JS 例外 ②**（隔离、不进主链、不作长期依赖；仅限合法授权范围） |
| JS 渲染页面抓取（无登录） | Go + go-rod |
| 登录态抓取（竞对/自有号已登录页面读取） | Go（go-rod 驱动本机已手动登录 Chrome）或插件在用户浏览器内执行；红线见 §2.3 |
| 带登录的批量采集 | Go 后端调度（排队/去重/封顶/失败隔离）+ go-rod/本机或插件执行端 |
| 本机 CDP 执行（配方扫描 `sweep_local_recipes`、本机浏览任务） | Go + go-rod |
| 插件任务的领取与结果处理（任务下发、能力匹配、回执校验、结果入库） | Go 后端（`backend-go` ingest/jobs 域）；插件只在浏览器内执行并回传字段结果 |
| 任意站点配方学习链（推断/验证/进化） | 随 ingest 域迁 Go；执行端 go-rod/插件（学习逻辑非爬虫库职责） |
| Mojo | **暂不引入，不分配任何活** |

Python 例外触发后仍须守：venv 锁版、只读或隔离运行、产出为报表/验证结果；一旦要进周期任务或写产品库，必须回 Go 重写——这是定版边界，不按「先 Python 跑着再说」放宽。

### 5.2 现有盘点清单逐个分派（目标归属）

原则：**现行脚本不停跑、不立即重写；下表是目标归属，每个脚本下次因业务改动时按目标归属用 Go 重写替换。** 例外①②在现有清单中均无命中。

| 现有脚本 | 现在形态 | 目标归属 | 说明 |
|---|---|---|---|
| `scripts/clean-fallback-profile-posts.ts` | TS 一次性清理 | Go（数据清洗/运维） | 改动时迁 `backend-go/cmd/ops` 同类位置 |
| `scripts/clean-mock-competitor-posts.ts` | TS 一次性清理 | Go（数据清洗/运维） | 同上 |
| `scripts/purge-mock-hotitems.ts` | TS 一次性清理 | Go（数据清洗/运维） | 同上 |
| `scripts/removal-requests.ts` | TS 运营处理台 | Go（复杂运维） | 涉停采/删数据，迁时须保留现核验语义逐条对齐 |
| `scripts/sync-system-data.ts` | TS 生产同步 | Go（复杂运维） | 保留默认 dry-run 语义 |
| `scripts/seed-demo.ts` | TS 演示灌注 | Go（运维） | 保留幂等、不清真实数据语义 |
| `scripts/reembed.ts` | TS 向量重算 | Go（运维） | 现走外部嵌入 API 故归 Go；若将来换本地模型重算，触发 Python 例外 ① |
| `scripts/seo-push.ts` | TS 推送 | Go（简单运维） | HTTP 推送，Go 直接收拢 |
| `scripts/preflight.ts` | TS 上线体检 | Go（复杂运维） | 体检项随 Go 后端形态更新 |
| `scripts/verify-flows.ts`、`test-auth.ts`、`test-brains.ts`、`test-jobs.ts` | TS 验证 | Go（验证/诊断） | 与 `go test` 体系合并规划 |
| `scripts/diag-feishu-bot.ts` | TS 诊断 | Go（诊断） | 凭据只读环境变量的规矩不变，不落盘不打印 |
| `scripts/pack-extension.ts`、`pack-desktop.ts`、`pack-appliance.ts`、`privacy-page.ts` | TS 打包 | Go（打包辅助） | zip/清单/哈希类活 Go 收拢；桌面签名等系统步骤仍由 Shell/系统工具执行 |
| `scripts/store-screenshots.ts` | TS 截图（Chrome） | Go + go-rod | 渲染驱动与 go-rod 定版一致 |
| `scripts/*.sh`（backup/restore/deploy-gate/swap/publish 等 9 个）+ `deploy/*.sh`、`desktop/build-mac.sh` | Shell | Shell 薄入口保留；其中 deploy-gate 等含复杂判断的，判断逻辑下次改动时收进 Go | pg_dump/docker/签名等系统编排本身不迁语言 |
| `/tmp/bench.py`、`/tmp/bench2.py`（未入库） | Python 压测 | Go 压测工具（入库 `backend-go/cmd/bench/` 或 `tools/bench/`） | Python 压测就此收官，不再承担数字 |
| `lib/adapters/*` 热榜/竞对适配器 | TS 产品代码 | Go 抓取层（单接口标准库形态；多页 Colly；渲染 go-rod） | 随 Go 重写按域迁，非脚本层单独立项 |
| `lib/scrape/sweep.ts` 本机配方扫描、`lib/browser/local*.ts` 本机 CDP | TS 产品代码 | Go + go-rod（随 ingest 域迁） | 本机 CDP 执行端统一 go-rod；保留「不抢焦点、撞登录墙跳过、手动登录」等规矩与 §2.3 红线 |
| `lib/web/fetch.ts`/`robots.ts`/`ssrf.ts` | TS 产品代码 | Go 自研护栏（随域迁） | 爬虫合规前置，不交 Colly/go-rod 默认行为 |
| 浏览器插件 `extension/content/*.js` | JS 产品代码（浏览器内） | **插件留在浏览器**（浏览器运行时只能 JS，此为产品代码非脚本层选型）；其对后端契约不变 | 插件只做浏览器内页面读取/执行并回传字段结果，不承担后端逻辑 |
| `lib/browser-task/` 插件任务领取与结果处理、配方学习链 | TS 产品代码 | Go 后端（任务领取/能力匹配/回执校验/入库）；学习链随 ingest 域迁 Go，执行端 go-rod/插件 | 现行 Go 后端已接管部分 ingest 任务面，按域收齐；守 §2.3 红线 |
| 仓库内 Python / Mojo | 均为 0 | Python 仅例外①②新增；Mojo 不新增 | 清单外不再新写 Python |

### 5.3 存量迁移节奏（规划，不在本轮执行）

1. 本轮只更新本文档，不动任何脚本与服务。
2. 后续每个脚本在下次业务改动时按 5.2 迁移，迁移 PR 须带与旧脚本的同口径对照（dry-run 输出/清理计数/校验结果一致）才替换。
3. 压测工具是唯一建议主动提前迁 Go 的一项：下一次正式复测前完成，避免再用 Python 客户端出被封顶的数字。

## 6. 风险与边界（本次评估的口径）

- 本文所有 Beacon 内数字来自本机仓库实测（2026-10-17，Mac mini，`beacon-go-rewrite` 分支）；未连生产、未读任何 `.env` 内容、未执行 `scripts/` 里的业务脚本。
- Colly/Mojo 的版本与能力以文末官方来源为准（2026-10-17 查）；Mojo 迭代很快，§5.3 是为此设的复检闸。
- 引入 Colly 的评审重点不是性能（它够快），而是稳定性两项：传递依赖对 `backend-go` 运行时故障面的扩大、与现有 robots/SSRF 合规闸的叠加方式（Colly 必须跑在护栏内）。这两项是上线效果的一部分，须在引入时答清；与工期无关的旧表述（代码量、试点周期）已删除。

## 来源（2026-10-17 查）

- Colly 官方文档与能力清单：https://go-colly.org/docs/ ；仓库与版本：https://github.com/gocolly/colly （v2.3.0，2025-12-04，要求 Go 1.24+）；模块与传递依赖：https://pkg.go.dev/github.com/gocolly/colly/v2@v2.3.0
- Colly 无 JS 引擎、需 chromedp 配合渲染（社区 PR 未合入）：https://github.com/gocolly/colly/pull/844
- Mojo 发布与 1.0 说明：https://mojolang.org/releases/ 、https://mojolang.org/releases/v1.0.0/ 、https://www.modular.com/blog/modular-26-5-mojo-1-0-is-here
- Mojo 稳定性保证（ABI 未稳定、async 未稳定、stable API 起步集）：https://mojolang.org/docs/api-docs/stability/
- Mojo 与 Python 互操作（需 Python 3.10–3.14）：https://mojolang.org/docs/manual/python/ ；系统要求（macOS 15+、Apple Silicon M1–M5）：https://mojolang.org/docs/requirements/
- Mojo 包生态与路线图（包管理/生态在建）：https://mojolang.org/packages/ 、https://mojolang.org/docs/roadmap/
- Beacon 内部依据：`docs/Beacon新旧性能对比.md`（压测口径与 Python 客户端上限）、`docs/Beacon-Go重写方案.md`（Go 只引 pgx、jobs handler 未迁）、`docs/数据源合规留档.md` 与 `lib/scrape/recipe.ts`、`lib/web/robots.ts`（抓取合规边界）
