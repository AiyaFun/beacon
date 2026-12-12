package bot

import (
	"regexp"
	"strings"
)

// ── 意图与派活判定（lib/bot/intent.ts + lib/agent/intent.ts 的纯逻辑移植）──
// 分层与 TS 一致：斜杠（router）→ 确定性短语 → 执行判定 → 人称求助 → LLM 分类（router 注入）→ ingest 兜底。
// LLM 分类本体不在此文件：由 Router 以 Classifier 函数注入，结果仍要过同样的
// VALID/置信度/arg 规则整形（ShapeLLMIntent）。

type Intent struct {
	Cmd string // help|hot|topic|crawl|optimize|analyze|chat|brief|competitor|run|agent|ingest
	Arg string
}

var phraseTable = []struct {
	re     *regexp.Regexp
	intent Intent
}{
	{regexp.MustCompile(`^(帮助|help|你能(做什么|干嘛|干什么)|怎么用|有(什么|哪些)(功能|指令|命令))[?？。!！]*$`), Intent{Cmd: "help"}},
	{regexp.MustCompile(`^(今天|最近|现在)?(看看|查看|查(一下|下)?|来点|给我来?点?)?(热点|热榜|热搜)(吗|呢|有哪些|是什么|榜)?[?？。!！]*$`), Intent{Cmd: "hot"}},
	{regexp.MustCompile(`^(跑|做|来|触发|执行)?(一次|下)?(记忆)?优化[一下]*[?？。!！]*$`), Intent{Cmd: "optimize"}},
	{regexp.MustCompile(`^(帮我|帮忙|给我)?(分析|诊断|体检|看看|看下|复盘|评估)(一下|下)?(我的|我们的|本群|当前)?(账号|号)(数据|情况|表现)?(怎么样|如何|好不好)?[?？。!！]*$`), Intent{Cmd: "analyze"}},
	{regexp.MustCompile(`^(我的|我们的|当前)?(账号|号)(最近|近期|这周|这个月)?(数据|表现|情况)?(怎么样|如何|好不好|有什么问题)[?？。!！]*$`), Intent{Cmd: "analyze"}},
	{regexp.MustCompile(`^(帮我|给我|来|看看|查看|看下|看一下|发|推|说说)?(一下|下|点)?(今天|今日|本日|当天)的?(选题|推荐|晨报|选题推荐|推荐选题)(有哪些|有什么|是什么|吧|呢)?[?？。!！]*$`), Intent{Cmd: "brief"}},
	{regexp.MustCompile(`^(晨报|今日晨报|选题晨报|今日选题|今天的选题|今天推荐什么|今天做什么选题|今天写什么)[?？。!！]*$`), Intent{Cmd: "brief"}},
	{regexp.MustCompile(`^(帮我|给我|看看|查看|看下|看一下)?(一下|下)?(监控中的|监控的)?(竞对|对手|竞品|对标)(们)?(最近|近期|这周)?(有什么|的)?(作品|动态|表现|爆款|新动作)?(如何|怎样)?[?？。!！]*$`), Intent{Cmd: "competitor"}},
	{regexp.MustCompile(`^(智能体|智能体列表|有哪些智能体|你有哪些智能体|都有什么智能体|切换智能体|换个智能体|换一个智能体|当前智能体|现在是哪个智能体)[?？。!！]*$`), Intent{Cmd: "agent"}},
}

func MatchPhrase(text string) *Intent {
	t := strings.TrimSpace(text)
	for _, p := range phraseTable {
		if p.re.MatchString(t) {
			i := p.intent
			return &i
		}
	}
	return nil
}

var agentSwitchRe = regexp.MustCompile(`^(?:请)?(?:切换到|切换成|切到|换成|换到|改用|改成|用|使用|让|叫)\s*[「『"“]?(.{1,30}?)[」』"”]?\s*(?:这个)?(?:智能体)?(?:来|出面|接手|回答|来回答|上)?[。!！]*$`)

// MatchAgentSwitch 只给候选名（≥2 字），真伪由 router 拿已装智能体查。
func MatchAgentSwitch(text string) string {
	m := agentSwitchRe.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return ""
	}
	name := strings.TrimSpace(m[1])
	if len([]rune(name)) >= 2 {
		return name
	}
	return ""
}

var (
	askOpenersRe   = regexp.MustCompile(`^(帮我|帮忙|请问|问[一下下]|想问|你(觉得|认为|怎么看|会怎么|能不能|可以|建议|说说|讲讲)|您(觉得|认为|怎么看))`)
	firstPersonRe  = regexp.MustCompile(`(^|[^\p{L}])(我|我们|咱们|咱|俺|本号|这个号)`)
	questionWordRe = regexp.MustCompile(`(怎么|为什么|为啥|如何|该不该|要不要|能不能|可不可以|值不值|好不好|行不行|哪个|哪些|多少|是不是|有没有|吗[?？]?$|呢[?？]?$)`)
)

func LooksLikeChat(text string) bool {
	t := strings.TrimSpace(text)
	if t == "" {
		return false
	}
	if askOpenersRe.MatchString(t) {
		return true
	}
	return firstPersonRe.MatchString(t) && (questionWordRe.MatchString(t) || strings.HasSuffix(t, "?") || strings.HasSuffix(t, "？"))
}

// ── 派活判定（lib/agent/intent.ts）──

var actionPatterns = []string{
	"新建", "创建", "建一个", "建个", "建一篇", "建一条", "起稿", "起个稿",
	"写一篇", "写一条", "写篇", "写个", "写一版", "生成", "出一版", "出一稿",
	"采集", "采一下", "采一遍", "去采", "采数据", "抓一下", "抓一遍", "回填", "刷新数据", "更新数据",
	"跑一遍", "跑一下", "跑一次", "跑起来", "执行一下", "派它", "派一个", "派个",
	"添加", "加一个", "加个", "加进", "加到", "收进",
	"发布", "发出去", "排发布", "安排发布",
	"整理成", "汇总成", "导出",
}

var actionRegex = regexp.MustCompile(`(想|来|出|给我|推荐|整理|汇总)\s*\d+\s*[个条组篇张份]`)

var questionPatterns = []string{
	"怎么", "如何", "为啥", "什么", "吗",
	"能不能", "可不可以", "可以吗", "要不要", "该不该", "是不是", "有没有",
	"哪个好", "区别", "值不值", "好不好", "行不行", "建议",
}

var delegatePatterns = []string{"帮我", "替我", "给我", "你去", "直接去", "现在就", "马上"}

func hitAny(t string, list []string) bool {
	for _, p := range list {
		if strings.Contains(t, p) {
			return true
		}
	}
	return false
}

// LooksActionable 这句话像不像「让它去做」（次序与 TS 一致，不可换）。
func LooksActionable(text string) bool {
	t := strings.TrimSpace(text)
	if len([]rune(t)) < 2 || len([]rune(t)) > 2000 {
		return false
	}
	if !hitAny(t, actionPatterns) && !actionRegex.MatchString(t) {
		return false
	}
	if hitAny(t, delegatePatterns) {
		return true
	}
	if hitAny(t, questionPatterns) {
		return false
	}
	return true
}

var (
	strongDelegateRe = regexp.MustCompile(`(帮我去|替我去|去执行|执行一下|直接执行|直接去做)`)
	dataVerbsRe      = regexp.MustCompile(`(给我|看看|查查|查一下|列一下|拉一下|汇总|看下|要)`)
	dataOwnRe        = regexp.MustCompile(`(我的|我今天|今天的|本周的|最近的|当前的)`)
	dataNounsRe      = regexp.MustCompile(`(选题|推荐|草稿|数据|竞对|对标|热点|任务|作战|发布计划|表现)`)
)

func WantsExecution(text string) bool {
	t := strings.TrimSpace(text)
	if len([]rune(t)) < 4 || len([]rune(t)) > 2000 {
		return false
	}
	hasQuestion := hitAny(t, questionPatterns)
	if dataNounsRe.MatchString(t) && (dataVerbsRe.MatchString(t) || dataOwnRe.MatchString(t)) && !hasQuestion {
		return true
	}
	return strongDelegateRe.MatchString(t) && !hasQuestion
}

var validIntents = map[string]bool{
	"hot": true, "topic": true, "crawl": true, "optimize": true, "analyze": true, "chat": true,
	"brief": true, "competitor": true, "run": true, "agent": true, "help": true, "ingest": true,
}

// ShapeLLMIntent 把 LLM 分类原始结果整形为 Intent（与 TS classifyIntent 尾段同规则）。
// mocked/degraded 的判定在调用方：不可信时根本不要调用本函数，直接 ingest。
func ShapeLLMIntent(cmd, arg string, confidence float64, canRun bool) Intent {
	if !validIntents[cmd] || confidence < 0.6 {
		return Intent{Cmd: "ingest"}
	}
	arg = strings.TrimSpace(arg)
	switch cmd {
	case "topic", "crawl":
		if arg == "" {
			return Intent{Cmd: "ingest"}
		}
		return Intent{Cmd: cmd, Arg: arg}
	case "analyze":
		return Intent{Cmd: "analyze", Arg: arg}
	case "competitor", "agent":
		return Intent{Cmd: cmd, Arg: arg}
	case "run":
		if canRun {
			return Intent{Cmd: "run"}
		}
		return Intent{Cmd: "chat"}
	case "chat", "brief", "hot", "optimize", "help":
		return Intent{Cmd: cmd}
	}
	return Intent{Cmd: "ingest"}
}

// ClassifyDeterministic LLM 之前的确定性三层（短语 → 执行 → 人称求助）。命中返回非 nil。
func ClassifyDeterministic(text string, canRun bool) *Intent {
	if p := MatchPhrase(text); p != nil {
		return p
	}
	if canRun && (WantsExecution(text) || LooksActionable(text)) {
		return &Intent{Cmd: "run"}
	}
	if LooksLikeChat(text) {
		return &Intent{Cmd: "chat"}
	}
	return nil
}
