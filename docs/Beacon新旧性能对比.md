# Beacon 新旧性能对比（TS vs Go 实测）

> 实测时间：2026-10-17 21:19–21:25（Asia/Shanghai）
> 机器：Mac mini，Apple M6 / 16GB / 12 核，同一时段、同一硬件
> 分支：beacon-go-rewrite
> **所有数字均来自本机实测，未打生产、未连生产库。** 原始结果：压测脚本与 JSON 在测量机 /tmp（bench2.py、bench-results2.json），下文注明口径与作废的一轮。

## 环境与公平口径

| 项 | TS 旧后端 | Go 新后端 |
|---|---|---|
| 形态 | Next.js 15.2.3 生产构建（`npm run build` 29.07s）+ `next start` | `go build` 二进制（0.73s，16MB） |
| 数据库 | 同一本地 Postgres 17（/tmp 临时实例，端口 54329），同一套 Prisma PG schema、同一批种子数据 | 同左（pgx 直连同一库） |
| 种子数据 | Tenant/Workspace（令牌 bcn_…样本）/Member/ApiToken（bck_…样本）/竞对+订阅/AgentRun/AuthSession/Notification，均为虚构 bench 数据，已随临时库销毁 | 同左 |
| 形态开关 | BEACON_EDITION=appliance（使 /api/v1 两边同开） | 同左 |
| 压测客户端 | 同一 Python 客户端（http.client，keep-alive 长连接），先 TS 后 Go 同脚本同参数 | 同左 |

依赖说明：本轮先执行了 `npm ci --ignore-scripts`（实测 10.95s，node_modules 475MB，267 包），TS 侧因此**真实跑起来了**，不是估算。构建时 Prisma 客户端按 sqlite 生成过一次，启动前已用 PG schema 重新 generate 并验证接口与 Go 返回一致后才开测。

**契约一致性（开测前逐个核对）**：health、ingest/version、ingest/competitor 握手、competitor/list、v1/runs 两边均 200 且主体一致。已知差异：competitor/list 的 `url` 字段 TS 有值、Go 暂为 null；ingest/version 的 `storeUrl` TS 有商店址、Go 为空串——两处已在此前文档列为待对齐，不影响本次计时口径（响应体大小接近）。

**作废的一轮（如实记录）**：第一轮客户端每请求新建连接，打出约 1.6 万 TIME_WAIT 后本机临时端口耗尽（Errno 49），两边都出现假错误，该轮数据已整轮作废；改用 keep-alive 后重跑，即下文数据。

## 1. 单请求延迟（预热 100 次，每接口 1000 次，keep-alive）

单位 ms，错误数两边全为 0。

| 接口 | TS avg | TS P95 | TS P99 | Go avg | Go P95 | Go P99 | Go 快（按 avg） |
|---|---:|---:|---:|---:|---:|---:|---:|
| GET /api/health | 0.488 | 0.746 | 0.942 | 0.077 | 0.111 | 0.122 | 6.3× |
| GET /api/ingest/version | 0.314 | 0.423 | 0.674 | 0.071 | 0.082 | 0.107 | 4.4× |
| GET /api/ingest/competitor（握手查库） | 0.822 | 0.977 | 1.461 | 0.105 | 0.126 | 0.141 | 7.8× |
| GET /api/ingest/competitor/list（join 查库） | 0.752 | 0.921 | 1.034 | 0.162 | 0.202 | 0.247 | 4.6× |
| GET /api/v1/runs（Bearer 查库） | 0.882 | 0.967 | 1.129 | 0.137 | 0.164 | 0.212 | 6.4× |

读法：都是单机回环、本地库的**框架+薄查询**延迟，本来就在亚毫秒级；Go 的优势主要来自无 Node/Next 运行时与 Prisma 层开销。含真实业务逻辑（LLM、抓取）的接口不在已迁范围，未测、不可类推。

## 2. 并发吞吐（每档 2000 请求，keep-alive，错误率两边均为 0%）

单位 QPS。

| 接口 | 并发 | TS | Go | Go/TS |
|---|---:|---:|---:|---:|
| /api/health | 10 / 50 / 100 | 4351 / 4835 / 4854 | 19952 / 20121 / 19902 | 4.6× / 4.2× / 4.1× |
| /api/ingest/version | 10 / 50 / 100 | 4519 / 4821 / 4807 | 19497 / 18644 / 19070 | 4.3× / 3.9× / 4.0× |
| /api/ingest/competitor/list | 10 / 50 / 100 | 3249 / 2933 / 2878 | 16301 / 16325 / 15587 | 5.0× / 5.6× / 5.4× |

注：Python 客户端本身在约 2 万 QPS 附近接近上限，Go 的数字可能被客户端压低；服务端真实上限需换 ab/wrk 或多机客户端复测。即便如此同口径下差距方向与量级可信。TS 在并发升高时 QPS 基本见顶（约 2.9k–4.9k），Go 仍有余量。

## 3. 内存（RSS，ps 实测）

| 时点 | TS（next-server 进程） | Go | 倍数 |
|---|---:|---:|---:|
| 启动就绪空载（3 轮中位附近） | 约 292MB（291.5–293.0MB） | 约 14.8MB（14.7–14.9MB） | 约 20× |
| 跑完单请求+并发压测后 | 731MB（另有 npm 包装进程约 76MB，未计入） | 25.3MB | 约 29× |

TS 压后 RSS 明显上涨含 V8 堆增长与 Next 缓存，未做 GC 调参对照；这就是默认生产形态的真实占用。

## 4. 启动时间（进程拉起到 /api/health 首个 200，3 轮）

| 轮次 | TS | Go |
|---|---:|---:|
| 1 | 0.773s | 0.033s |
| 2 | 0.757s | 0.032s |
| 3 | 0.760s | 0.034s |

Go 口径含 pgx 连接池惰性建连（首次 health 触发真实 Ping）。TS 为 `next start` 已构建产物，不含 build 时间；若含构建，TS 另有约 29s。

## 结论

- 在**已迁的框架层与薄查询接口**上，Go 单请求延迟约为 TS 的 1/4–1/8，并发吞吐约 4–6 倍，空载内存约 1/20，启动约 1/23。数字可观但须注意样本都是轻接口。
- **未测且不可类推**：LLM 流式、抓取解析、agent 编排、支付兑现写事务、bot 对话等重业务域尚未全迁，它们的瓶颈在外部服务与 DB 写，不在这次测的框架开销里。
- 复测建议：换 wrk/ab 做纯服务端上限、加大种子数据量（现仅个位数行，查询计划无代表性）、含一轮写接口（ingest 入库/publish 回执）对比后再下切流结论。
