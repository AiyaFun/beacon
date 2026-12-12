package studio

// 上下文装载的纯装配面：对位 draft-core 的 loadDraftContext/buildSelectionContext
// 与 account-context 的可迁子集（指纹/素材/口头禅/记忆四块的文本拼装）。
// DB 取数在 store.StudioDraftStore + AgentData；作战卡同题参考（buildBattleCards）
// 与 exemplar/voice 分析未迁，方案块在无参考时照样成立（TS 亦为 try/catch 锦上添花）。

import (
	"encoding/json"
	"regexp"
	"strings"
)

// ContextMaterial 素材一行（type/content）。
type ContextMaterial struct {
	Type, Content string
}

// ContextData 上下文装配入参（已从 DB 取好）。
type ContextData struct {
	StyleFingerprint string
	Materials        []ContextMaterial
	Memories         []string // 已生效（置信度达线）的记忆条目
}

// fingerprintText 指纹块：{voice,format,topic} 三层数组拼成人话（坏 JSON 当空）。
func fingerprintText(raw string) string {
	var fp struct {
		Voice  []string `json:"voice"`
		Format []string `json:"format"`
		Topic  []string `json:"topic"`
	}
	if json.Unmarshal([]byte(raw), &fp) != nil {
		return ""
	}
	parts := []string{}
	if len(fp.Voice) > 0 {
		parts = append(parts, "语气："+strings.Join(fp.Voice, "、"))
	}
	if len(fp.Format) > 0 {
		parts = append(parts, "形式："+strings.Join(fp.Format, "、"))
	}
	if len(fp.Topic) > 0 {
		parts = append(parts, "题材："+strings.Join(fp.Topic, "、"))
	}
	if len(parts) == 0 {
		return ""
	}
	return "【这个账号的风格指纹】" + strings.Join(parts, "；")
}

// BuildAccountText 对位 buildAccountContext 的可迁子集拼装（空块略过，"\n\n" 连接）。
// maxChars>0 时整体截断（封面 instruction 的 1500 口径等调用方用）。
func BuildAccountText(data ContextData, maxChars int) string {
	blocks := []string{}
	if fp := fingerprintText(data.StyleFingerprint); fp != "" {
		blocks = append(blocks, fp)
	}
	materials := []string{}
	catchphrases := []string{}
	for _, m := range data.Materials {
		c := strings.TrimSpace(m.Content)
		if c == "" {
			continue
		}
		if m.Type == "catchphrase" {
			catchphrases = append(catchphrases, truncRunes(c, 60))
		} else {
			materials = append(materials, truncRunes(c, 500))
		}
	}
	if len(materials) > 0 {
		blocks = append(blocks, "【账号素材（真实经历与观点，优先复用，别编造素材里没有的经历）】\n- "+strings.Join(materials, "\n- "))
	}
	if len(catchphrases) > 0 {
		blocks = append(blocks, "【口头禅】"+strings.Join(catchphrases, "；"))
	}
	if len(data.Memories) > 0 {
		blocks = append(blocks, "【已生效的长期记忆】\n- "+strings.Join(data.Memories, "\n- "))
	}
	text := strings.Join(blocks, "\n\n")
	if maxChars > 0 {
		text = truncRunes(text, maxChars)
	}
	return text
}

func truncRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// AdvisorOpinion selectionCtx 用的智囊团意见。
type AdvisorOpinion struct {
	PersonaName, Suggestion, Rationale string
}

// BuildSelectionText 对位 buildSelectionContext：选题理由 + advisor 意见（sourceRef 命中才查）。
func BuildSelectionText(topic *DraftTopic, opinion *AdvisorOpinion) string {
	if topic == nil {
		return ""
	}
	lines := []string{}
	if r := strings.TrimSpace(topic.Rationale); r != "" {
		lines = append(lines, "【这个选题为什么值得做】"+r)
	}
	if topic.SourceType == "advisor" && opinion != nil {
		lines = append(lines, "【智囊团意见】"+opinion.PersonaName+"："+opinion.Suggestion+"（"+opinion.Rationale+"）")
	}
	return strings.Join(lines, "\n")
}

// TidyDraft 对位 tidyDraft 的确定性清洗子集：去记忆行标注、markdown 小标题/加粗/分隔线、
// 整行【标签】（非首行标题时丢）。platform-format 的 kind/title/headings 数据表未迁，
// 这里按通用口径（首行【】保留为标题、后续整行标签丢弃），差异见文档标注。
var (
	memoryTagRe = regexp.MustCompile(`\[[^\]]*记忆[^\]]*\]\s*`)
	headingRe   = regexp.MustCompile(`^\s*#{1,6}\s+`)
	hrRe        = regexp.MustCompile(`^\s*([-*_]\s*){3,}$`)
	boldRe      = regexp.MustCompile(`\*\*(.+?)\*\*`)
	boldAltRe   = regexp.MustCompile(`__(.+?)__`)
	lineLabelRe = regexp.MustCompile(`^\s*(?:[^\x00-\x7F]\s*)?【([^】\n]{1,40})】\s*[:：]?\s*$`)
)

func TidyDraft(content string) string {
	lines := strings.Split(content, "\n")
	out := []string{}
	seenContent := false
	for _, line := range lines {
		l := memoryTagRe.ReplaceAllString(line, "")
		l = headingRe.ReplaceAllString(l, "")
		if hrRe.MatchString(l) {
			l = ""
		}
		l = boldRe.ReplaceAllString(l, "$1")
		l = boldAltRe.ReplaceAllString(l, "$1")
		if m := lineLabelRe.FindStringSubmatch(l); m != nil {
			if seenContent {
				continue // 整行栏目标签（非标题行）丢弃
			}
			l = m[1]
		}
		l = strings.TrimRight(l, " \t")
		if strings.TrimSpace(l) != "" {
			seenContent = true
		}
		out = append(out, l)
	}
	// 压缩 3+ 连续空行为 1 个空行、去首尾空行（与 TS 的收束近似）。
	res := []string{}
	blank := 0
	for _, l := range out {
		if strings.TrimSpace(l) == "" {
			blank++
			if blank > 1 {
				continue
			}
		} else {
			blank = 0
		}
		res = append(res, l)
	}
	return strings.TrimSpace(strings.Join(res, "\n"))
}

var (
	numRe     = regexp.MustCompile(`\d+(?:\.\d+)?\s*(?:[%％]|万|亿|个|次|年|月|天|周|小时|分钟|倍|成)?`)
	numSuffix = regexp.MustCompile(`[%％万亿个次年月天周小时分钟倍成]+$`)
	listOrdRe = regexp.MustCompile(`(?m)^\s*\d+[.、)]\s*`)
	quoteRe   = regexp.MustCompile(`[「『“]([^」』”\n]{2,60})[」』”]`)
)

// CheckFactDrift 对位 checkFactDrift 的数字子集：正文里新出现的数字（源里没有出处）
// 汇总成一句告警；没有新数字回空。引语/信源声明子集未迁（见文档标注）。
func CheckFactDrift(source, content string) string {
	src := listOrdRe.ReplaceAllString(source, "")
	dst := listOrdRe.ReplaceAllString(content, "")
	srcNums := map[string]bool{}
	for _, n := range numRe.FindAllString(src, -1) {
		srcNums[strings.TrimSpace(n)] = true
		srcNums[numSuffix.ReplaceAllString(strings.TrimSpace(n), "")] = true
	}
	added := []string{}
	seen := map[string]bool{}
	for _, n := range numRe.FindAllString(dst, -1) {
		t := strings.TrimSpace(n)
		bare := numSuffix.ReplaceAllString(t, "")
		if srcNums[t] || srcNums[bare] || strings.Contains(src, bare) {
			continue
		}
		if !seen[t] {
			seen[t] = true
			added = append(added, t)
		}
	}
	if len(added) == 0 {
		return ""
	}
	shown := added
	if len(shown) > 5 {
		shown = shown[:5]
	}
	return "正文里有 " + itoa(len(added)) + " 个数字在选题与账号材料里找不到出处（" + strings.Join(shown, "、") + "），请核对后再发。"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}
