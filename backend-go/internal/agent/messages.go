package agent

// 消息折叠：对位 run.ts 的 capMessages 三步（剪旧工具结果 → 中段折叠 →
// 保底删除），本地规则拼摘要、不调模型（理由见 TS 注释）。

import (
	"encoding/json"
	"regexp"
	"strings"

	"iyunci.cn/beacon/internal/llm"
)

const (
	MaxMessagesChars    = 200_000
	KeepRecent          = 6
	PruneToolResultOver = 400
)

func toJSON(ms []llm.Message) string {
	b, _ := json.Marshal(ms)
	return string(b)
}

// jsonLen 按字符数度量（对位 JS string.length 的 UTF-16 码元口径；
// BMP 内与 rune 数一致，emoji 等星平面字符差 1，已在总标注声明）。
func jsonLen(s string) int { return len([]rune(s)) }

// SafeCut 对位 safeCut：切点只退不进，绝不拆散「工具调用与它的回复」。
func SafeCut(ms []llm.Message, want int) int {
	i := want
	if i < 1 {
		i = 1
	}
	if i > len(ms) {
		i = len(ms)
	}
	for i > 1 && i < len(ms) && ms[i].Role == "tool" {
		i--
	}
	return i
}

var (
	prunedMarkRe = regexp.MustCompile(`"pruned"\s*:\s*true`)
	failedMarkRe = regexp.MustCompile(`"ok"\s*:\s*false`)
)

// PruneOldToolResults 对位 pruneOldToolResults：最近 KeepRecent 条之前、
// 超 400 字的大工具结果各剪成一行（保留 ok 标志与 summary 前 120 字）。
func PruneOldToolResults(ms []llm.Message) bool {
	changed := false
	keepFrom := len(ms) - KeepRecent
	if keepFrom < 1 {
		keepFrom = 1
	}
	for i := 1; i < keepFrom && i < len(ms); i++ {
		m := &ms[i]
		if m.Role != "tool" || len([]rune(m.Content)) <= PruneToolResultOver {
			continue
		}
		if prunedMarkRe.MatchString(m.Content) {
			continue
		}
		failed := failedMarkRe.MatchString(m.Content)
		brief := ""
		var parsed struct {
			Summary string `json:"summary"`
			Error   string `json:"error"`
		}
		if json.Unmarshal([]byte(m.Content), &parsed) == nil {
			line := parsed.Summary
			if line == "" {
				line = parsed.Error
			}
			line = strings.Join(strings.Fields(line), " ")
			r := []rune(line)
			if len(r) > 120 {
				r = r[:120]
			}
			brief = string(r)
		}
		note := "这条工具结果原文 " + itoa(len([]rune(m.Content))) + " 字，为了不超出上下文已经剪掉。这一步已经做过了，不要重做；需要它的具体数据就重新查一次。"
		b, _ := json.Marshal(map[string]any{"ok": !failed, "pruned": true, "brief": brief, "note": note})
		m.Content = string(b)
		changed = true
	}
	return changed
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	b := []byte{}
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// FoldSummary 对位 foldSummary：数工具名（label 由调用方映射，默认工具名）与失败次数。
func FoldSummary(middle []llm.Message, labelOf func(string) string) string {
	tools := []string{}
	seen := map[string]bool{}
	failed := 0
	for _, m := range middle {
		if m.Role == "assistant" {
			for _, c := range m.ToolCalls {
				name := c.Name
				if labelOf != nil {
					name = labelOf(c.Name)
				}
				if !seen[name] {
					seen[name] = true
					tools = append(tools, name)
				}
			}
		}
		if m.Role == "tool" && failedMarkRe.MatchString(m.Content) {
			failed++
		}
	}
	did := "没有调用过工具"
	if len(tools) > 0 {
		did = "做过这些：" + strings.Join(tools, "、")
	}
	bad := ""
	if failed > 0 {
		bad = "（其中 " + itoa(failed) + " 次没成）"
	}
	return "【前面的过程已折叠】为了不超出上下文，你与系统之间较早的那段对话被压成了这一句：" + did + bad + "。" +
		"这些步骤**已经做过了，不要重做**；需要那时候的具体数据就重新查一次。"
}

// CapMessages 对位 capMessages：返回落库用的 JSON 串。
func CapMessages(ms []llm.Message, labelOf func(string) string) string {
	jsonStr := toJSON(ms)
	if jsonLen(jsonStr) <= MaxMessagesChars {
		return jsonStr
	}
	if PruneOldToolResults(ms) {
		jsonStr = toJSON(ms)
		if jsonLen(jsonStr) <= MaxMessagesChars {
			return jsonStr
		}
	}
	if len(ms) > KeepRecent+2 {
		cut := SafeCut(ms, len(ms)-KeepRecent)
		if cut > 1 {
			middle := append([]llm.Message{}, ms[1:cut]...)
			summary := FoldSummary(middle, labelOf)
			next := ms[cut]
			rest := append([]llm.Message{}, ms[cut:]...)
			ms = append([]llm.Message{ms[0]}, rest...)
			if next.Role == "user" {
				// 折叠摘要不能造出两条连着的 user：紧跟 user 就并进它开头。
				ms[1].Content = summary + "\n\n" + next.Content
			} else {
				ms = append([]llm.Message{ms[0], {Role: "user", Content: summary}}, ms[1:]...)
			}
			jsonStr = toJSON(ms)
		}
	}
	for jsonLen(jsonStr) > MaxMessagesChars && len(ms) > 6 {
		cut := SafeCut(ms, 3)
		if cut <= 1 {
			break
		}
		ms = append([]llm.Message{ms[0]}, ms[cut:]...)
		jsonStr = toJSON(ms)
	}
	return jsonStr
}
