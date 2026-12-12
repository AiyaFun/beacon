公司规范：@/Volumes/aiyafun/account/docs/公司规范.md

# 烽火台（Beacon）开发说明

烽火台是新媒体热点雷达、竞品监控与智能创作辅助系统，面向创作者与运营团队提供全网热点监听、选题诊断、视频解析与素材生成能力。

## 1. 架构总览

- **前端（web/）**：Astro 静态站点生成（SSG）+ React 19 + TypeScript + Tailwind CSS。交互工作台以 React 客户端组件呈现，静态构建产物部署于 `/var/www/beacon-web`，由 Nginx 直接提供服务，无 Node 服务端常驻进程。
- **后端（backend-go/）**：纯 Go 主后端（`cmd/server`，端口 3071）与 后台 Worker（`cmd/worker`），负责 API、采集管道、定时巡检、分析建议与平台集成。
- **采集扩展（extension/）**：Chrome 扩展采集助手，支持离线包安装与本地采集；支持服务端直连降级抓取。
- **桌面端（desktop/）**：基于 Tauri 2 构建的 Windows / macOS 原生客户端。
- **数据存储**：火山引擎 PostgreSQL（含 pgvector 插件）与 Redis 缓存。

## 2. 平台服务接入（云磁统一平台 id.iyunci.cn）

遵循公司规范（`docs/公司规范.md`）和接入技能（`skills/iyunci-platform`）：
平台管事实和身份，烽火台管解释和业务。

| 域 | 接入状态 | 做法与规范 |
|---|---|---|
| **账号** | 已接入（2026-10-20） | 后端鉴权引入 `iyunci.cn/account/pkg/accountverify`，使用 `NewAccountTokenVerifier(Options{AppID: "beacon"})` 校验平台 access token（ES256、JWKS、`aud = beacon`）；本地用户表 `Member` 关联 `accountId`（平台 uid）；收录平台 Webhook（`POST /api/app/platform-events`，`accountverify.VerifyWebhook` 验签），处理注销与账号合并；前端走标准 OAuth 2.0 PKCE 授权码登录流程。 |
| **支付** | 已接入（2026-10-21） | 统一平台商品定义见 `prisma/postgres/63-platform-products-ai.sql`；服务端 Webhook 监听并处理 `entitlement.granted`、`entitlement.renewed`、`entitlement.revoked`、`entitlement.expired` 事件，映射为本地租户会员计划；付费功能通过 `POST /v1/pay/apps/beacon/usage` 进行使用上报支持退款自动化核销。 |
| **推送** | 已接入（2026-10-21） | 网页与桌面客户端登录后调用 `POST /v1/msg/devices` 登记设备令牌，退出时注销；服务端业务通知通过平台 `POST /v1/msg/apps/beacon/push` 进行事务类（transactional）下发并附带去重键。 |
| **AI 网关** | 已接入（2026-10-21） | 大模型请求统一经平台代理 `https://id.iyunci.cn/v1/ai` 转发，请求头携带 `X-App-Id: beacon`、`X-App-Secret`、`X-AI-Feature` 与 `X-Uid`；厂商真实密钥统一在平台保险箱管理，按用户会员身份执行配额扣减与成本归因。 |
| **在线客服** | 已接入（2026-10-21） | 设置页与帮助中心「联系客服」引导至平台客服页（`https://id.iyunci.cn/support?app_id=beacon`）；知识库文档维护于 `docs/cs-beacon.md`。 |
| **发版加固** | 已通过（2026-10-21） | 按 skill `release-hardening` 执行 `check.sh`，❌ 0 ⚠️ 0 ✅ 6 全清零通过，敏感证书私钥排除 git 跟踪。 |
| **规范落地** | 已通过（2026-10-21） | 技术选型遵循公司规范与 skill `language-selection`，详情见 `docs/选型记录.md`。Go 后端采用标准库路由，第三方依赖（`go-rod` 爬虫抓取、`gorilla/websocket` 桌面连接、`pgx/v5` 数据库与向量存储、`larksuite` 飞书 SDK、`golang.org/x/crypto` 与 `golang.org/x/text`）已在选型记录登记明确例外。 |

## 3. 常用命令

- **本地编译 Go 后端**：
  ```bash
  cd backend-go && go build -mod=vendor ./cmd/server
  ```
- **Go 依赖 Vendor**：
  ```bash
  cd backend-go && GOFLAGS=-mod=mod go mod vendor
  ```
- **本地构建前端**：
  ```bash
  cd web && npm run build
  ```
- **一键生产部署（安全部署）**：
  ```bash
  bash scripts/deploy.sh         # 全量构建前端与后端并部署
  bash scripts/deploy.sh --web   # 仅更新静态前端
  bash scripts/deploy.sh --go    # 仅更新 Go 后端
  bash scripts/deploy.sh --check # 线上探活检查
  ```
- **接入与加固自检**：
  ```bash
  bash /Volumes/aiyafun/account/skills/release-hardening/check.sh .
  cd /Volumes/aiyafun/account && go run ./cmd/account-center verify-app beacon
  ```
