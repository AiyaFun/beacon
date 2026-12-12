# Beacon Astro 公开站方案（双站第一阶段）

> 日期：2026-10-17（Asia/Shanghai）｜分支：`feat/astro-public`（基于 `beacon-go-rewrite`）｜状态：本地骨架，未部署、未上线、未切流量、未 push。
> 架构定版：公开站 Astro（React 19 + TS，静态优先）+ 后台保留 Next + 后端 Go。只看效果、不谈工期。
> 本文不含任何密钥值；配置只列变量名（如 `BEACON_SITE_URL`）。

## 1. 单一事实源（不得另抄第二份）

| 事实 | 唯一源 | Astro 侧同步方式 |
|---|---|---|
| 公开页清单、robots 放行前缀 | `lib/geo/public-surface.ts`（`PUBLIC_PAGES` / `PUBLIC_ALLOW` / `allowedByRobots`） | `web-public/scripts/sync-data.ts` 直接 import 源文件，生成 `web-public/src/data/generated.json`（已提交）；改源后跑 `npm run sync:data` |
| 每页标题/描述/canonical 口径 | `lib/geo/page-seo.ts`（`PAGE_SEO`） | 同上，生成到 generated.json 的 `pageSeo` |
| 定价数字 | `lib/pay/pricing.ts`（`PRICING` / `TRIAL_DAYS` / `BYOK_LIFETIME_FEN`） | 同上；Astro 页面只读 generated.json，禁止手写第二份数字 |
| 平台/热榜/间隔 | `lib/constants.ts`（`PLATFORMS` / `HOT_SOURCES` / `HOT_INGEST_INTERVAL_MINUTES`） | 同上（实测：平台 13、热榜源 7、间隔 30 分钟） |
| 一句话定位 | `lib/brand.ts`（`SLOGAN` / `SUBLINE`） | 同上 |
| 功能对照 | `lib/pay/features.ts`（`planFeatures`） | 同上 |
| 品牌样式变量 | `app/globals.css` `:root` CSS 变量 | `web-public/src/styles/brand.css` 摘录变量并注明出处，不另写一套品牌色；改色先改 globals.css 再同步 |

生成命令在 `web-public/` 下：`../node_modules/.bin/tsx scripts/sync-data.ts`（即 `npm run sync:data`）。

## 2. 冻结公开页清单（以 PUBLIC_PAGES 为准，共 11 条）

| 路径 | 页型 | 数据来源 | 本批策略 |
|---|---|---|---|
| `/` | 营销首页 | brand + pricing + Landing 文案 | Astro 静态（本批） |
| `/overview` | 产品总览 | OverviewView + page-seo | Astro 静态（本批）；注：现行 `indexable:false`，robots 未放行，开放收录需三处同改（见 page-seo 注释），本批不擅自开放 |
| `/pricing` | 定价 | `lib/pay/pricing.ts` + `features.ts` | Astro 静态（本批） |
| `/desktop` | 桌面下载 | `lib/downloads.ts` 清单 | Astro 静态骨架（本批），版本号不另写 |
| `/extension` | 插件下载 | `lib/downloads.ts` | Astro 静态骨架（本批） |
| `/legal/privacy` `/legal/terms` `/legal/payment` | 法务 | `app/(public)/legal/*` 原文 | Astro 静态骨架（本批，章节同源，迁移逐段搬运） |
| `/legal/data-request` | 法务/表单 | Next 表单（Server Action） | Astro 只出说明骨架，提交仍回 Next |
| `/topics-today` `/hotlists` | 动态公开演示 | 全局表实时数据 | 本批不静态化，仍由 Next 承接（动态片） |
| `/login` | 登录 | Next 会话 | 保留 Next，不迁 |
| `/downloads` | 静态安装包目录 | `public/downloads` | 保留 Next/静态文件，不迁 |

静态策略：`output:'static'` 全量预渲染；无服务端重验证。动态页（热榜/选题榜）切流前继续 Next，后续另批评估 ISR/端点生成。

## 3. 同域路径分流方案（只写方案与本地验证，不改线上 nginx）

- Astro 构建产物（`web-public/dist/`）部署为独立静态目录/容器，Next 保持原服务。
- nginx 按前缀分流（上线时才改，本批不动）：`/overview`、`/pricing`、`/desktop`、`/extension`、`/legal/` 以及后续 `/features` `/topics` `/templates` `/docs` `/platforms` 等公开前缀 → Astro 静态目录（`try_files`）；其余（含 `/` 的登录态判断、`/login`、`/hotlists`、`/topics-today`、`/api/*`、工作台）→ Next。
- 注意：`/` 首页现行需按登录态分流（游客 Landing / 登录进工作台），切流时必须保留该判断（登录 cookie 存在回 Next），不能整根路径静态化直出。
- 回滚：nginx 前缀改回 Next 即回滚，Astro 产物不写入 Next 目录。

## 4. 收录技术项（本批骨架）

- sitemap 分片：`/sitemap.xml` 索引 → `sitemap-static.xml`（本批静态页先行）+ `sitemap-dynamic.xml`（占位空片，动态页仍由 Next 生成，切流前不重复提交）。
- robots：`web-public/src/pages/robots.txt.ts` 按 `PUBLIC_ALLOW` 输出，与 Next `app/robots.ts` 的 `*` 组一致；AI 爬虫具名组（`lib/geo/ai-crawler.ts`）静态版待补，不擅自改口径，上线前必须与 Next 输出逐行对齐。
- 每页 canonical/标题/描述：`Base.astro` 统一输出，标题/描述取 generated.json 的 `pageSeo`。
- JSON-LD：首页 SoftwareApplication+Organization+WebSite、定价 Product+Offer+BreadcrumbList、其余 BreadcrumbList。
- OG：每页 `og:image` 指向 `/og/<slug>.png`，生成机制见 `web-public/scripts/gen-og.mjs`（骨架，未生成时回退现有 `/og.png`）。
- llms：`/llms.txt` 由公开页清单生成；`llms-full.txt` 预留生成脚本接口（`scripts/gen-llms-full.mjs`），本批只出首页/定价全文示例。
- 语义 HTML：单 h1、定义先行、事实用表格/列表。

## 5. 与 Go 后台的关系

Go 后台逐域迁移本批不做。公开站静态化与 `docs/Beacon-Go重写方案.md` 的绞杀者排队互不阻塞：公开页只读常量与全局表，不依赖 Server Actions；后台仍按 Go 方案逐域推进，Astro 上线不改变该排队。

## 6. 待 aiya 确认 8 项（本批用中性可替换占位，禁止编造）

1. 首页卖点排序（八来源 / 价格 / 坚决没做的先后）
2. 目标用户优先级（个人创作者 / 团队 / MCN / 融媒体排序）
3. 竞品口径（与谁比、比什么、能否点名）
4. 客户案例（有无可公开案例、名称与授权）
5. 战绩数字（注册量、留存、引用率等有无可公开数）
6. /overview 是否开放收录（需 PUBLIC_ALLOW+PUBLIC_PAGES+sitemap 三处同改的产品决定）
7. OG 品牌图模板（字体、版式、逐页图规范）
8. 法务正文迁移口径（逐段搬运原文，还是法务复核后再迁）

## 6b. 口径 8 项建议版（2026-10-18，先不等口径、建议待 aiya 确认）

| # | 口径 | 建议版 | 出处文件 |
|---|---|---|---|
| 1 | 卖点排序 | 先「每天一份带理由的选题」→八来源只有两条看热榜→分平台合规与一稿多改→数据回流复盘→价格→坚决没做的 | `lib/brand.ts`（SLOGAN/SUBLINE）、`components/landing/Landing.tsx` 屏序、README 功能表 |
| 2 | 目标用户优先级 | 个人自媒体创作者 → 内容团队/MCN/品牌方 → 企业新媒体运营 → 独立开发者 | README「适合谁用」、SUBLINE「给持续更新的创作者」 |
| 3 | 竞品对比口径 | 只做通用 agent 对比（OpenClaw/Hermes），维度用定位/开箱/入口/渠道/形态/技能/记忆/边界/浏览器/模型/技术栈/许可证；不做商业竞品点名对比 | README「与 OpenClaw、Hermes Agent 的异同」成稿 |
| 4 | 客户案例 | 无真实授权案例，建议写「无公开案例，只用功能演示与演示截图（标注示例数据）」，禁止编造 | README 界面一览「截图来自演示工作台（示例数据）」；仓库无授权案例文件 |
| 5 | 战绩数字 | 只用可源验证数字：覆盖平台 13、热榜源 7、每 30 分钟更新、八来源、12 视角、定价 ¥129/¥69/买断 ¥2999、试用 30 天；注册量/留存/引用率一律标待确认、不写 | `lib/constants.ts`、`lib/pay/pricing.ts`、`lib/geo/page-seo.ts` 派生口径 |
| 6 | /overview 是否开放收录 | 建议开放：它承接私有化/桌面/插件搜索词；开放需 PUBLIC_ALLOW 加 /overview、PUBLIC_PAGES 加一条、sitemap 加一行、indexable 改 true，四处同改后再切 | `lib/geo/page-seo.ts` /overview 注释、`lib/geo/public-surface.ts` |
| 7 | OG 品牌图模板 | 建议沿用现有 /og.png 规范：1200×630、品牌橙 #e8552d（--brand）、标题+一句话定位；逐页图用脚本批量生成，字体用系统黑体，不另设品牌色 | `app/globals.css` --brand、`app/layout.tsx` og.png 1200×630 |
| 8 | 法务正文迁移口径 | 建议逐段搬运现行原文、不改法律口径，搬完法务复核再切流；data-request 表单保留 Next | `app/(public)/legal/privacy|terms|payment/page.tsx`、`lib/legal.ts` LEGAL_VERSION |

页面中性占位已替换为上表建议版并标注「建议稿待 aiya 确认」。

## 7. 本地验证与上线还差什么

本地验证见分支提交说明：Astro build、静态文件抽查、本地静态服务 3 路径抽查、与 Next 文案/数字一致性抽查。

上线还差：① 8 项确认并替换占位；② 法务全文逐段搬运与复核；③ OG 逐页图生成；④ robots 具名组与 Next 逐行对齐、sitemap 动态片合并口径；⑤ nginx 分流配置评审（含 `/` 登录态判断）与回滚演练；⑥ 部署流水线与缓存头；⑦ 上线后 Search Console / 收录回归观察。本批不 push、不部署。
