# 烽火台（Beacon）· 安装与接入指引（供 Agent 执行）

你被要求帮用户接入烽火台（Beacon）的创作、MCP 工具与本地发布能力。本文件是执行规范，按步骤依次完成。每一步都标明了由谁执行：**你能自己做的直接做，必须用户操作的明确转交用户，不要跳过、不要假装完成**。

## 烽火台的三块配合

| 部分 | 做什么 | 谁负责装 |
|---|---|---|
| 创作 Skill（`skills/beacon-creator/`） | 串联「热点选题 → 一稿多平台 → 合规/视频校验 → 发布计划 → 第 1/3/7 天同龄复盘」工作流 | **你（Agent）** |
| Beacon MCP 服务（`mcp-server.ts`） | 零依赖 stdio JSON-RPC 薄代理，把烽火台 `/api/v1` 暴露为标准 MCP 工具 | **你（Agent）配置，用户填令牌** |
| 本地发布器（`publisher.ts`） / 浏览器扩展 | 在用户本机 Chrome 执行多平台表单回填与网页读取（默认零 Playwright 直连本机 Chrome CDP） | **用户登录各平台并体检** |

## 前置条件

- macOS / Windows 10/11 / Linux
- `git`
- `Node.js >= 20`（推荐 `>= 22`，可直接零依赖使用原生 WebSocket CDP 驱动本机 Chrome，无需安装 Playwright）
- Google Chrome（需要本地自动回填时）

## 步骤

### 1. 检查环境（Agent 执行）

```bash
git --version
node -v
```

校验 Node 版本是否达到 `>= 20`：

```bash
node -e 'const [a]=process.versions.node.split(".").map(Number);process.exit(a>=20?0:1)'
```

不通过则停止后续步骤，请用户前往 `https://nodejs.org` 安装 Node.js 22 LTS 后再继续。

### 2. 确认或下载烽火台仓库（Agent 执行）

如果当前工作区已是烽火台仓库，直接记录其绝对路径为 `BEACON_DIR`；否则克隆到 `~/beacon`（若用户设置了 `BEACON_HOME` 则优先使用）：

```bash
DIR=${BEACON_HOME:-$HOME/beacon}
if [ -d "$DIR/.git" ]; then
  git -C "$DIR" pull --ff-only -q
else
  git clone --depth 1 https://github.com/AiyaFun/beacon.git "$DIR"
fi
```

Windows（PowerShell）：

```powershell
$Dir = if ($env:BEACON_HOME) { $env:BEACON_HOME } else { Join-Path $HOME 'beacon' }
if (Test-Path (Join-Path $Dir '.git')) { git -C $Dir pull --ff-only -q }
else { git clone --depth 1 https://github.com/AiyaFun/beacon.git $Dir }
```

### 3. 把创作 Skill 装进**你自己**的 skill 目录（Agent 执行）

**不要**把 skill 装到其他 Agent 的目录。先确认你所属 Agent 的 skill 目录：

- **Claude Code**：`~/.claude/skills/`
- **Codex / Cursor / 其他 Agent**：按该 Agent 的规范路径放置，确保目标目录下存在 `beacon-creator/SKILL.md`。

macOS / Linux（推荐符号链接，随 `git pull` 自动更新）：

```bash
SKILL_DIR=<你所属 Agent 的 skill 目录>   # 例如 ~/.claude/skills
mkdir -p "$SKILL_DIR"
ln -sfn "$BEACON_DIR/skills/beacon-creator" "$SKILL_DIR/beacon-creator"
```

Windows（PowerShell，直接拷贝）：

```powershell
$SkillDir = '<你所属 Agent 的 skill 目录>'
New-Item -ItemType Directory -Force -Path $SkillDir | Out-Null
Copy-Item -Recurse -Force (Join-Path $Dir 'skills\beacon-creator') $SkillDir
```

装好后确认 `<skill 目录>/beacon-creator/SKILL.md` 存在。

### 4. 配置 Beacon MCP（Agent 生成配置，令牌交由用户填写）

向用户所用的 MCP 客户端配置文件中添加 `beacon` 服务（不要硬编码真实令牌，保留占位符提示用户替换）：

```json
{
  "mcpServers": {
    "beacon": {
      "command": "npx",
      "args": ["tsx", "<BEACON_DIR>/mcp-server.ts"],
      "env": {
        "BEACON_API_URL": "https://beacon.iyunci.cn",
        "BEACON_API_TOKEN": "<从烽火台「接入与密钥」签发的 bck_... 令牌>"
      }
    }
  }
}
```

> 如果是私有化/整机版，将 `BEACON_API_URL` 改为 `http://127.0.0.1:3070`。

### 5. 必须转交用户完成的步骤（不要代劳、不要假装完成）

明确列出以下事项交给用户：

1. **签发令牌**：登录烽火台网页版（在线版 `https://beacon.iyunci.cn` 或本机地址），在「接入与密钥」中签发一枚 API / 插件采集令牌，填入第 4 步的 `BEACON_API_TOKEN`（以及本地发布器的 `BEACON_PUBLISHER_TOKEN`）。
2. **首次登录各创作平台（如需本地自动回填）**：
   运行一次登录态体检，专用 Chrome 会使用独立 profile 启动，请在打开的浏览器中扫码登录需要发布的平台：
   ```bash
   cd "$BEACON_DIR" && npm run publisher -- --doctor
   ```
   全部目标平台显示 `✅ 登录态正常，发布页就绪` 即表示本地发布器可用（Node 22+ 默认走原生 CDP 直连本机 Chrome，无需安装 Playwright）。
3. **记住人机边界**：
   - MCP 刻意不暴露「确认发布 / 确认写操作」工具，涉及关键写操作时请在烽火台网页端点击确认；
   - 本地发布器默认只填表不点最终发布（`BEACON_PUBLISHER_AUTO_CLICK` 默认关闭），最后一下由人把关。

## 排错

- **找不到 Chrome**：若本机 Chrome 不在默认路径，可安装标准版 Google Chrome，或设置 `BEACON_PUBLISHER_DRIVER=playwright` 回退到 Playwright 模式。
- **skill 未生效**：检查 `<你所属 Agent 的 skill 目录>/beacon-creator/SKILL.md` 是否存在，重启或刷新 Agent 会话。
