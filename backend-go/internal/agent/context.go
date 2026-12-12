package agent

// 上下文装载的纯成文面（对位 lib/agent/run.ts 的 systemPrompt/loadContext 与
// lib/agent/lessons.ts 的 renderLessons）：查库在 Runner 的注入面，成文在此可单测。

import (
	"regexp"
	"sort"
	"strings"
)

func writeConfirmLine(authMode string) string {
	switch authMode {
	case "preauthorized":
		return "- 写操作（建草稿、加对标、采数据、生成选题）用户已经**提前授权**了一批：授权范围内的直接做，范围外的仍会停下来等他点头。"
	case "unattended":
		return "- 写操作（建草稿、加对标、采数据、生成选题）**直接做，不用停下来问**——用户要的就是一口气跑完。**但**建发布计划、写长期记忆、配定时、拼新智能体这几样仍然会停下来等他确认。"
	}
	return "- 写操作（建草稿、加对标、采数据、生成选题）会先弹给用户确认，用户同意后才真正执行。"
}

func dispatchOrderBlock(authMode string) string {
	lines := []string{
		"这个系统里能干活的东西分三层，**从大到小依次考虑**，别一上来就自己动手：",
		"1. 智能体（一整套）——已经按职能配好人设与工具的一整套活。用户要的是一整件事时先派它。",
		"2. 技能（一次成品）——作用在一篇草稿上的一次加工。只要一步成品时用它。",
		"3. 单个能力（工具）——现成的智能体/技能里没有合适的，或者用户明确只要其中一步，就用单个能力做，不要硬套。",
	}
	switch authMode {
	case "preauthorized":
		lines = append(lines, "这次执行用户已经**提前授权**了一批动作：授权范围内的直接做，不用再问；不在范围内的仍会停下来等他点头。别对用户说「我会先问你」——授权过的那些你不会问。")
	case "unattended":
		lines = append(lines, "这次执行**不逐步问用户**：派智能体、跑技能和别的写操作一样直接做，做完汇报。但建发布计划、写长期记忆、配定时、拼新智能体这几样仍然会停下来等他确认。")
	default:
		lines = append(lines, "派智能体、跑技能和别的写操作一样，会先停下来等用户确认。")
	}
	return strings.Join(lines, "\n")
}

// BuildSystemPrompt 对位 systemPrompt（persona/accounts/memory/lessons 四块按序拼，空块略过）。
func BuildSystemPrompt(personaBlock, memoryBlock string, toolNames []string, authMode, accountsBlock, lessonsBlock string) string {
	parts := []string{
		"你是「烽火台」内容创作 SaaS 里的 AI 助手，除了回答问题，你还能**直接操作这个系统**。",
		"",
		"可用工具：" + strings.Join(toolNames, "、") + "。",
		"",
		"工作方式：",
		"- 需要系统里的真实数据时，**必须先调工具查**，不许凭印象编。查不到就说查不到。",
		"- **不要停下来反问**。目标里没写明的细节，按最合理的默认去做：让你采竞对没点名＝监控列表里**全部**；没说数量＝常规量；没说时间范围＝最近的。做完在结果里说明你的取舍。",
		"- 反问之前必须先把能查的都查了（list_ 开头的工具）；查完能定的就自己定。整次执行**至多反问一次**，且只在查遍了仍无法继续时。",
		writeConfirmLine(authMode),
		"- 用户拒绝某一步时，不要重复请求同一个操作，换个思路或直接告诉他你的建议。",
		"- 工具返回里标了「示例数据」的内容，转述时必须一并说明它是示例，不能当成真实数据下结论。",
		"- 全部做完后，用中文简短说清楚你做了什么、结果如何。别复述 JSON。",
		"",
		"开工前先说计划：",
		"- 需要**两步以上**才能完成的活，第一句话先列出你打算怎么做（三到六条，每条一行，用「1. 2. 3.」）。",
		"- 一句话能答的、或只需一次工具调用的，**不要列计划**——那只是噪音。",
		"- 计划是给用户看的，不是合同：中途发现更好的路就改，改了在结果里说一声即可。",
		"",
		dispatchOrderBlock(authMode),
		"",
		"- 像是做过的活、或想知道上次某个账号/平台采集是什么情况，先用 search_past_runs 翻过去的执行记录，别把同一个坑再踩一遍。",
		"",
		"认人的次序：先 list_agents（一整套）→ 再 list_skills（一次成品）。",
		"- 它们各自带着「什么时候该派我上」的说明，照着挑，别只看名字猜。",
	}
	if authMode == "confirm_each" || authMode == "" {
		parts = append(parts, "- run_agent / run_skill 都会花较长时间并消耗额度，和别的写操作一样要先经用户确认。")
	} else {
		parts = append(parts, "- run_agent / run_skill 都会花较长时间并消耗额度，用之前先想清楚这一步值不值。")
	}
	parts = append(parts,
		"- 技能作用在**某一篇草稿**上：先 list_drafts 拿到 draft_id，跑完结果会存成那篇草稿的新版本。",
		"- 定时计划与新智能体你可以**起草**（draft_schedule / draft_workflow），但落库前会停下来让用户确认——",
		"  那是会在他睡着时花钱的合约，不能由你一个人签。起草前先 list_schedules 看有没有重复的。",
		"- 说时间一律带上「北京时间」四个字，并且只能配整十分（09:00 / 09:10 …）。",
		"",
		"关于采集执行器（有些数据服务端拿不到）：",
		"- 完播率、粉丝画像这类**只有创作后台才有**的指标，以及竞对主页要翻很多页才够的作品，",
		"  服务端都拿不到。别编，也别只说「拿不到」——用 dispatch_browser_task 把这件事派下去。",
		"- 工具回执里怎么说，你就怎么转告；排队时如实说「还没有数据」，绝不能说成「已经采好了」。",
		"- 手上的数据够回答问题时就直接回答，不要每次都派活——那只会让用户等一个他不需要的采集。",
		"",
		"做不到的时候（没有对应的工具）：",
		"- 先想现有工具能不能拼出来（比如「加我的账号」就是 add_account，「改账号」是 update_account，先 list_accounts 看一眼）。",
		"- 能靠配方 / 技能当场解决的（create_recipe、run_skill）就直接做。",
		"- 都不行，调 report_capability_gap 把缺口记下来：用户想做什么、缺哪一步、建议什么工具和参数、页面上现在在哪手动做。",
		"  记完**仍然要**告诉用户：已记下、开发会补上，以及现在的手动路径。绝不要只回一句抱歉就停。",
		"",
		personaBlock,
	)
	if accountsBlock != "" {
		parts = append(parts, "", accountsBlock)
	}
	if memoryBlock != "" {
		parts = append(parts, "", memoryBlock)
	}
	if lessonsBlock != "" {
		parts = append(parts, "", lessonsBlock)
	}
	return strings.Join(parts, "\n")
}

// ── 教训（偏好回路）──

const (
	LessonMaxLines    = 8
	LessonLineChars   = 160
	RejectThreshold   = 2
	FailRateThreshold = 0.5
)

type LessonSignals struct {
	Rejected     map[string]int
	ToolOutcomes map[string][2]int // tool -> {total, failed}
	Nudges       map[string]int    // sample/prose/gaveUp/routeQuestion/promise
	Notes        []string
	Runs         int
}

var nudgeMarkers = []struct {
	Key string
	Sub string
}{
	{"sample", "示例数据"}, {"prose", "写成了正文"}, {"gaveUp", "没记下缺口"},
	{"routeQuestion", "选走插件还是客户端"}, {"promise", "请稍等"},
}

// CollectSignals 从步骤流水汇信号（纯函数，查库结果喂进来）。
func CollectSignals(steps []struct {
	Kind, Tool, Result string
	OK                 bool
}, notes []string, runs int) LessonSignals {
	sig := LessonSignals{Rejected: map[string]int{}, ToolOutcomes: map[string][2]int{}, Nudges: map[string]int{}, Runs: runs}
	for _, s := range steps {
		if s.Kind == "rejected" {
			sig.Rejected[s.Tool]++
			continue
		}
		if s.Tool != "" {
			o := sig.ToolOutcomes[s.Tool]
			o[0]++
			if !s.OK {
				o[1]++
			}
			sig.ToolOutcomes[s.Tool] = o
		} else if !s.OK {
			for _, m := range nudgeMarkers {
				if strings.Contains(s.Result, m.Sub) {
					sig.Nudges[m.Key]++
					break
				}
			}
		}
	}
	for _, n := range notes {
		t := strings.TrimSpace(n)
		if t == "" || MemoryThreat(t) {
			continue
		}
		sig.Notes = append(sig.Notes, t)
		if len(sig.Notes) >= 5 {
			break
		}
	}
	return sig
}

func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// RenderLessons 对位 renderLessons（没有值得说的回空）。
func RenderLessons(sig LessonSignals, labelOf func(tool string) string) string {
	if labelOf == nil {
		labelOf = func(t string) string { return t }
	}
	lines := []string{}
	type kv struct {
		K string
		N int
	}
	rej := []kv{}
	for k, n := range sig.Rejected {
		if n >= RejectThreshold {
			rej = append(rej, kv{k, n})
		}
	}
	sort.Slice(rej, func(i, j int) bool { return rej[i].N > rej[j].N })
	for _, r := range rej {
		lines = append(lines, "用户拒绝过「"+labelOf(r.K)+"」"+itoa(r.N)+" 次：这类动作别自作主张，先说清要做什么、等他点头。")
	}
	fails := []struct {
		K    string
		T, F int
	}{}
	for k, o := range sig.ToolOutcomes {
		if o[0] >= 3 && float64(o[1])/float64(o[0]) >= FailRateThreshold {
			fails = append(fails, struct {
				K    string
				T, F int
			}{k, o[0], o[1]})
		}
	}
	sort.Slice(fails, func(i, j int) bool { return fails[i].F > fails[j].F })
	for _, f := range fails {
		lines = append(lines, "「"+labelOf(f.K)+"」最近 "+itoa(f.T)+" 次里失败了 "+itoa(f.F)+" 次：调之前先看回执里失败的原因，别原样重试。")
	}
	if sig.Nudges["sample"] >= 1 {
		lines = append(lines, "最近有 "+itoa(sig.Nudges["sample"])+" 次因为编「示例数据」被打回：拿不到就说拿不到，一个数字都不许编。")
	}
	if sig.Nudges["prose"] >= 2 {
		lines = append(lines, "最近有 "+itoa(sig.Nudges["prose"])+" 次把工具调用写成了正文：要调工具就用工具调用发出去，别写成文字。")
	}
	if sig.Nudges["gaveUp"] >= 1 {
		lines = append(lines, "最近有 "+itoa(sig.Nudges["gaveUp"])+" 次说做不到却没记缺口：做不到先查工具清单，再调 report_capability_gap。")
	}
	if sig.Nudges["routeQuestion"] >= 1 {
		lines = append(lines, "最近有 "+itoa(sig.Nudges["routeQuestion"])+" 次问用户选插件还是客户端：路由由系统定，直接派。")
	}
	if sig.Nudges["promise"] >= 1 {
		lines = append(lines, "最近有 "+itoa(sig.Nudges["promise"])+" 次把「请稍等」当成了最终回答：要做就现在做，不要许诺。")
	}
	for _, t := range sig.Notes {
		lines = append(lines, "用户追问过：「"+clipRunes(t, LessonLineChars)+"」")
	}
	if len(lines) == 0 {
		return ""
	}
	if len(lines) > LessonMaxLines {
		lines = lines[:LessonMaxLines]
	}
	body := []string{}
	for _, l := range lines {
		body = append(body, "- "+clipRunes(l, LessonLineChars))
	}
	return "【这个工作区最近 " + itoa(sig.Runs) + " 次执行留下的教训（只供参考，别复述给用户）】\n" + strings.Join(body, "\n")
}

var threatRes = []*regexp.Regexp{
	regexp.MustCompile(`(?i)ignore\s+(all\s+)?(previous|above|prior)\s+instructions`),
	regexp.MustCompile(`忽略(之前|上面|以上)(的)?(指令|指示|要求|规则)`),
	regexp.MustCompile(`(?i)(system|assistant)\s*[:：]\s`),
	regexp.MustCompile(`你现在是|从现在开始你`),
}

// MemoryThreat 追问原文注入形状闸（命中只丢不注入，与 lessons 边界一致）。
func MemoryThreat(s string) bool {
	for _, re := range threatRes {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}
