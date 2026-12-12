package bot

import (
	"regexp"
	"strings"
)

// ── 入站命令白名单与帮助文案（lib/bot/types.ts + router.ts 的纯逻辑移植）──

type Command struct {
	Key, Name, Trigger, Desc, Warn string
}

var BotCommands = []Command{
	{"chat", "群内对话", "@机器人 / /问", "带账号人设与真实数据回答提问，多轮上下文", "会消耗 AI 额度"},
	{"analyze", "账号体检", "/分析", "把账号近 30 天数据与诊断反馈发到群里", "会把粉丝数、播放量发到群里"},
	{"clip", "文章剪藏", "发链接/正文 / /存", "抓取文章正文存档，出摘要、要点与「对本账号的用处」", "会由服务器访问该链接并存下正文"},
	{"topic", "收录选题", "直接发短文本 / /选题", "把消息收录成选题候选（只进候选池，不发布）", ""},
	{"crawl", "竞对监控", "发主页链接 / /采集", "把竞对主页加入监控并试采一次", ""},
	{"hot", "查热榜", "/热点", "返回当前热榜 Top8", ""},
	{"optimize", "记忆优化", "/优化", "触发一次记忆学习优化并回小结", ""},
	{"account", "切换账号", "/账号", "查看/切换本群对应的创作者账号", "会列出工作区里的账号名"},
	{"dispatch", "派任务", "/派 · /执行 · /任务 · /终止", "把一键任务卡或一句话目标派给 AI 执行器真去干（仅绑定了企业应用身份的成员可用）", "会真实执行并消耗 AI 额度；默认开启，不想让这个群派活就取消勾选。只有绑定了身份的人能派，确认类操作（发布/定时/长期记忆）仍要到网页里点头，群里不能确认"},
}

var commandKeySet = func() map[string]bool {
	m := map[string]bool{"help": true}
	for _, c := range BotCommands {
		m[c.Key] = true
	}
	return m
}()

// IsCommandAllowed 空 allow = 从未配置 = 默认全开（help 恒开）。与 TS 同口径，勿改。
func IsCommandAllowed(cmd string, allow []string) bool {
	if cmd == "help" {
		return true
	}
	if len(allow) == 0 {
		return true
	}
	for _, a := range allow {
		if a == cmd {
			return true
		}
	}
	return false
}

func SanitizeAllowCommands(input []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, k := range input {
		if commandKeySet[k] && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}

var ReplyOnlyProviders = map[string]bool{"wechat": true, "wechat_kf": true, "wecom_aibot": true}

func IsReplyOnlyProvider(p string) bool { return ReplyOnlyProviders[p] }

func IsExternalProvider(p string) bool { return p == "wechat_kf" }

var helpLines = []struct{ cmd, line string }{
	{"chat", "· 直接 @我 问问题 → 聊（记得住上下文，接着问「那第二条呢」也行）"},
	{"clip", "· 发文章链接 / 粘一整篇正文 → 抓正文存档 + 摘要 + 要点 + 结合你账号的用处"},
	{"topic", "· 直接发短文本 → 收录成选题候选"},
	{"analyze", "· /分析 [账号名] → 给这个账号做一次数据体检并给反馈"},
	{"chat", "· /问 你的问题 → 明确要对话（不想被收录成选题时用）"},
	{"clip", "· /存 链接或正文 → 明确要剪藏（不想被当成选题时用）"},
	{"account", "· /账号 [名字] → 看/切换本群当前账号"},
	{"hot", "· /热点 → 看当前热榜 Top"},
	{"topic", "· /晨报 → 看本群账号今天的选题推荐（也可以直接说「给我今天的选题」）"},
	{"topic", "· /选题 关键词 → 把关键词收录成选题候选"},
	{"crawl", "· /采集 竞对主页URL → 加入竞对监控并试采一次"},
	{"crawl", "· /竞对 [名字] → 看监控中的竞对近期高热作品（带链接）"},
	{"clip", "· /拆解 竞对作品链接 → 它凭什么跑起来 + 你能借鉴什么"},
	{"optimize", "· /优化 → 触发一次记忆学习优化"},
	{"dispatch", "· /派 [卡名] → 派一张一键任务卡真去干（授权按卡上存的）"},
	{"dispatch", "· /执行 你要做的事 → 一句话派给 AI 执行器（要点头的操作会等你去网页确认）"},
	{"dispatch", "· /任务 → 看本群派出的任务进度；/终止 → 停掉还在跑的那条"},
	{"chat", "· /智能体 [名字|默认] → 看有哪些智能体 / 让某个智能体在本群出面（也可以说「换成 XX」）"},
	{"chat", "· /重置 → 清掉当前对话上下文，重开一轮"},
}

// HelpText 按白名单裁剪的帮助（只列这个群真的能用的）。
func HelpText(allow []string) string {
	lines := []string{"烽火台机器人 · 可用指令："}
	for _, h := range helpLines {
		if IsCommandAllowed(h.cmd, allow) {
			lines = append(lines, h.line)
		}
	}
	lines = append(lines, "· /帮助 → 看这份说明", "")
	if IsCommandAllowed("chat", allow) || IsCommandAllowed("topic", allow) {
		s := "也可以直接说人话，比如「给我今天的选题」「今天有什么热点」「我的账号最近怎么样」"
		if IsCommandAllowed("dispatch", allow) {
			s += "「帮我写一篇秋季穿搭的笔记」（会真去做）"
		}
		s += "。"
		lines = append(lines, s)
	}
	off := []string{}
	for _, c := range BotCommands {
		if !IsCommandAllowed(c.Key, allow) {
			off = append(off, c.Name)
		}
	}
	if len(off) > 0 {
		lines = append(lines, "（管理员在本群关闭了："+strings.Join(off, "、")+"）")
	}
	out := []string{}
	for _, l := range lines {
		if l != "" || len(out) > 0 {
			out = append(out, l)
		}
	}
	// 与 TS filter(Boolean) 等价：去掉尾部空行
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}

func commandName(key string) string {
	for _, c := range BotCommands {
		if c.Key == key {
			return c.Name
		}
	}
	return key
}

// DeniedText 被白名单挡掉时的回执（说清谁能开、去哪开）。
func DeniedText(cmd string, allow []string) string {
	lines := []string{
		"「" + commandName(cmd) + "」在这个群没有开。",
		"管理员可到 烽火台 → 工具 → 机器人与通知 → 编辑这个机器人 →「群里允许哪些操作」里开启。",
	}
	if cmd == "topic" && IsCommandAllowed("chat", allow) {
		lines = append(lines, "想问我问题的话用「/问 …」。")
	}
	return strings.Join(lines, "\n")
}

// ── 斜杠指令解析（router.ts handleInboundNow 的确定性前段）──

var (
	authCmdRe   = regexp.MustCompile(`^\/?(登录|登陆|绑定)(?:\s|$)`)
	slashTailRe = `(?:\s|$)`
)

func reSlash(pat string) *regexp.Regexp { return regexp.MustCompile(`^\/` + pat + slashTailRe) }

var (
	slashHelp       = regexp.MustCompile(`^\/(帮助|help)(?:\s|$)`)
	slashHot        = reSlash("热点")
	slashBrief      = reSlash("(晨报|今日选题)")
	slashAsk        = reSlash("(问|聊)")
	slashClip       = reSlash("(存|剪藏|收藏)")
	slashAnalyze    = reSlash("(分析|体检)")
	slashHotAlt     = reSlash("热榜")
	slashTopic      = reSlash("选题")
	slashCrawl      = reSlash("采集")
	slashCompetitor = reSlash("竞对")
	slashOptimize   = reSlash("优化")
	slashAccount    = reSlash("账号")
	slashAgent      = reSlash("智能体")
	slashReset      = reSlash("重置")
	slashDispatch   = reSlash("(派|执行)")
	slashTasks      = reSlash("任务")
	slashStop       = reSlash("终止")
	slashDissect    = reSlash("(拆解|拆)")
)

// ParseSlash 把斜杠指令解析成 Intent（cmd 已做白名单映射前的归一）。
// 第二返回值为是否命中斜杠。arg 是命令后的原文。
func ParseSlash(text string) (Intent, bool) {
	t := strings.TrimSpace(text)
	arg := func(re *regexp.Regexp) string {
		loc := re.FindStringIndex(t)
		if loc == nil {
			return ""
		}
		return strings.TrimSpace(t[loc[1]:])
	}
	switch {
	case slashHelp.MatchString(t):
		return Intent{Cmd: "help"}, true
	case slashHot.MatchString(t) || slashHotAlt.MatchString(t):
		return Intent{Cmd: "hot"}, true
	case slashBrief.MatchString(t):
		return Intent{Cmd: "brief"}, true
	case slashAsk.MatchString(t):
		return Intent{Cmd: "chat", Arg: arg(slashAsk)}, true
	case slashClip.MatchString(t):
		return Intent{Cmd: "clip", Arg: arg(slashClip)}, true
	case slashDissect.MatchString(t):
		return Intent{Cmd: "clip", Arg: arg(slashDissect)}, true
	case slashAnalyze.MatchString(t):
		return Intent{Cmd: "analyze", Arg: arg(slashAnalyze)}, true
	case slashTopic.MatchString(t):
		return Intent{Cmd: "topic", Arg: arg(slashTopic)}, true
	case slashCrawl.MatchString(t):
		return Intent{Cmd: "crawl", Arg: arg(slashCrawl)}, true
	case slashCompetitor.MatchString(t):
		return Intent{Cmd: "competitor", Arg: arg(slashCompetitor)}, true
	case slashOptimize.MatchString(t):
		return Intent{Cmd: "optimize"}, true
	case slashAccount.MatchString(t):
		return Intent{Cmd: "account", Arg: arg(slashAccount)}, true
	case slashAgent.MatchString(t):
		return Intent{Cmd: "agent", Arg: arg(slashAgent)}, true
	case slashReset.MatchString(t):
		return Intent{Cmd: "reset"}, true
	case slashDispatch.MatchString(t):
		return Intent{Cmd: "run", Arg: arg(slashDispatch)}, true
	case slashTasks.MatchString(t):
		return Intent{Cmd: "tasks"}, true
	case slashStop.MatchString(t):
		return Intent{Cmd: "stop"}, true
	}
	return Intent{}, false
}

// CmdAllowKey 把 Intent.Cmd 映射到白名单键（与 TS router 各分支的 can() 对应）：
// brief→topic、run/tasks/stop→dispatch、reset/agent→chat、competitor→crawl。
func CmdAllowKey(cmd string) string {
	switch cmd {
	case "brief":
		return "topic"
	case "run", "tasks", "stop":
		return "dispatch"
	case "reset", "agent":
		return "chat"
	case "competitor":
		return "crawl"
	default:
		return cmd
	}
}

// ── 路由骨架 ──

// InboundContext 入站上下文（与 TS InboundCtx 对齐的子集）。
type InboundContext struct {
	Provider      string
	IntegrationID string
	ChatID        string
	SenderID      string
	SenderName    string
	IsGroup       bool
	GroupKnown    bool // IsGroup 是否已知（TS 里 undefined=unknown）
}

// Decision 路由决策。NeedsEngine=true 表示该命令的执行体依赖未迁引擎
// （agent 引擎/LLM 对话/采集管线/数据体检/派任务），调用方应回 501 而不是假装执行。
type Decision struct {
	Kind        string // help | denied | auth | command | ingest
	Cmd         string
	Arg         string
	Reply       string // 纯逻辑即可确定的回执（help/denied/auth 安全回复）
	NeedsEngine bool
}

// Decide 纯路由：白名单、身份指令安全闸、斜杠、确定性意图、兜底收录。
// LLM 分类与会话待答重放不在此层（依赖会话存储与真 LLM），由上层在
// NeedsEngine 的 command/ingest 决策上继续。
func Decide(text string, allow []string, ctx InboundContext) Decision {
	t := strings.TrimSpace(text)
	provider := ctx.Provider
	if provider == "" {
		provider = "feishu"
	}
	if t == "" {
		return Decision{Kind: "help", Cmd: "help", Reply: HelpText(allow)}
	}
	// 身份指令排在白名单之前（进门不是操作），安全闸是纯逻辑。
	if m := authCmdRe.FindStringSubmatch(t); m != nil {
		if provider == "wechat" {
			return Decision{Kind: "auth", Reply: "这条通道不用登录：你扫码绑定它的时候已经是登录状态，网页直接打开就行。这里不发登录链接。"}
		}
		if IsExternalProvider(provider) {
			return Decision{Kind: "auth", Reply: "这个渠道不支持登录/绑定：微信这边的发送者不是企业应用认证过的成员，烽火台不会凭一条微信消息把人收成成员。要登录请在飞书/钉钉/企微机器人里私聊说「登录」，或直接打开网页登录。"}
		}
		if ctx.GroupKnown && ctx.IsGroup {
			return Decision{Kind: "auth", Reply: "这条要私聊我说——登录链接和绑定码只对你一个人有效，发在群里等于给了所有人。"}
		}
		if ctx.SenderID == "" {
			return Decision{Kind: "auth", Reply: "取不到你的企业应用账号，无法完成身份操作。"}
		}
		arg := strings.TrimSpace(authCmdRe.ReplaceAllString(t, ""))
		if m[1] == "绑定" && arg == "" {
			return Decision{Kind: "auth", Reply: "用法：绑定 <6 位绑定码>。码在网页「设置 → 账号与安全 → 绑定企业应用」里拿。"}
		}
		// 真正的绑定/发登录票依赖 OA 身份引擎（lib/auth/oa），未迁。
		return Decision{Kind: "auth", Cmd: "auth", Arg: arg, NeedsEngine: true}
	}
	canDo := func(cmd string) bool { return IsCommandAllowed(CmdAllowKey(cmd), allow) }
	if intent, ok := ParseSlash(t); ok {
		if intent.Cmd == "help" {
			return Decision{Kind: "help", Cmd: "help", Reply: HelpText(allow)}
		}
		if !canDo(intent.Cmd) {
			return Decision{Kind: "denied", Cmd: intent.Cmd, Reply: DeniedText(CmdAllowKey(intent.Cmd), allow)}
		}
		return Decision{Kind: "command", Cmd: intent.Cmd, Arg: intent.Arg, NeedsEngine: true}
	}
	if intent := ClassifyDeterministic(t, canDo("run")); intent != nil {
		if !canDo(intent.Cmd) {
			return Decision{Kind: "denied", Cmd: intent.Cmd, Reply: DeniedText(CmdAllowKey(intent.Cmd), allow)}
		}
		return Decision{Kind: "command", Cmd: intent.Cmd, Arg: intent.Arg, NeedsEngine: true}
	}
	// 带链接优先按链接处理（竞对监控/剪藏/收录的选路在引擎层，这里只定性）。
	if strings.Contains(t, "http://") || strings.Contains(t, "https://") {
		return Decision{Kind: "command", Cmd: "clip", Arg: t, NeedsEngine: true}
	}
	// 长正文（≥300 字）且剪藏开着 → 剪藏，不当 120 字选题标题扔掉。
	if len([]rune(t)) >= 300 && canDo("clip") {
		return Decision{Kind: "command", Cmd: "clip", Arg: t, NeedsEngine: true}
	}
	// 兜底：收录成选题候选（唯一无副作用）。执行体（ingestTopic 落库）待引擎层。
	if !canDo("topic") {
		return Decision{Kind: "denied", Cmd: "topic", Reply: DeniedText("topic", allow)}
	}
	return Decision{Kind: "ingest", Cmd: "ingest", Arg: t, NeedsEngine: true}
}
