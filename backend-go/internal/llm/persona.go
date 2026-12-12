package llm

// 人设卡与记忆注入的纯逻辑：对位 TS lib/persona.ts 的 readPersona /
// personaPromptBlock / isPersonaBlank / personaCompleteness 与
// lib/memory/core.ts buildMemoryContext 的拼装尾（召回本身依赖 DB/向量，未迁）。

import (
	"encoding/json"
	"strings"
)

// PersonaCard 对位 TS PersonaCard。
type PersonaCard struct {
	Identity  string   `json:"identity"`
	Audience  string   `json:"audience"`
	ValueProp string   `json:"valueProp"`
	CanDo     []string `json:"canDo"`
	CantDo    []string `json:"cantDo"`
	Tone      string   `json:"tone"`
	Platforms []string `json:"platforms"`
	Niche     string   `json:"niche,omitempty"`
}

// EmptyPersona 对位 emptyPersona（数组恒非 nil，下游 join 不炸）。
func EmptyPersona() PersonaCard {
	return PersonaCard{CanDo: []string{}, CantDo: []string{}, Platforms: []string{}}
}

// ReadPersona 对位 readPersona：非法/非对象 JSON 回完整空人设；对象合并到空人设上。
func ReadPersona(raw string) PersonaCard {
	p := EmptyPersona()
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return p
	}
	var m map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &m) != nil || m == nil {
		return p
	}
	// 先整体解到空人设上（字段缺省保持空值），数组字段单独兜 nil。
	_ = json.Unmarshal([]byte(raw), &p)
	if p.CanDo == nil {
		p.CanDo = []string{}
	}
	if p.CantDo == nil {
		p.CantDo = []string{}
	}
	if p.Platforms == nil {
		p.Platforms = []string{}
	}
	return p
}

// IsPersonaBlank 对位 isPersonaBlank：只看 identity/audience/valueProp 三核心。
func IsPersonaBlank(p PersonaCard) bool {
	return strings.TrimSpace(p.Identity) == "" && strings.TrimSpace(p.Audience) == "" && strings.TrimSpace(p.ValueProp) == ""
}

// PersonaCompleteness 对位 personaCompleteness：5 字段 + 3 列表加成 /8。
func PersonaCompleteness(p PersonaCard) int {
	filled := 0
	for _, f := range []string{p.Identity, p.Audience, p.ValueProp, p.Tone, p.Niche} {
		if strings.TrimSpace(f) != "" {
			filled++
		}
	}
	bonus := 0
	if len(p.CanDo) > 0 {
		bonus++
	}
	if len(p.CantDo) > 0 {
		bonus++
	}
	if len(p.Platforms) > 0 {
		bonus++
	}
	return (filled + bonus) * 100 / 8
}

func joinOr(list []string, def string) string {
	if len(list) == 0 {
		return def
	}
	return strings.Join(list, "、")
}

func orDef(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// PersonaPromptBlock 对位 personaPromptBlock（逐行同文）。
func PersonaPromptBlock(p PersonaCard) string {
	lines := []string{
		"【账号人设】",
		"身份：" + orDef(p.Identity, "（未填）"),
		"受众：" + orDef(p.Audience, "（未填）"),
		"价值主张：" + orDef(p.ValueProp, "（未填）"),
		"赛道：" + orDef(p.Niche, "（未填）"),
		"能做：" + joinOr(p.CanDo, "（未定义）"),
		"不能做：" + joinOr(p.CantDo, "（未定义）"),
		"语气风格：" + orDef(p.Tone, "（未填）"),
		"主战平台：" + joinOr(p.Platforms, "（未填）"),
	}
	return strings.Join(lines, "\n")
}

// MemoryContextBlock 对位 buildMemoryContext 的拼装尾：lines 为已召回的记忆行，
// 空则返回 ""。约束文案逐字移植（含「不点名任何格式」的实测教训，不得改写）。
func MemoryContextBlock(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	parts := []string{"【账号长期记忆（越用越懂，仅供参考，可能过时）】"}
	parts = append(parts, lines...)
	parts = append(parts,
		"",
		"每行开头方括号里是元信息（记忆类型 · 学到的时间 · 被重复验证的次数），不是事实内容本身。",
		"使用要求：当你的建议确实基于上面某条记忆时，把依据点明，让用户能核对这条建议的来历——",
		"用那条记忆自己的说法复述它讲的事实，并带上它那一行方括号里的时间词（如「上月」「本周」「更早」）。",
		"硬性约束：",
		"（1）不许出现尖括号占位符；",
		"（2）不许写具体日期——方括号里没有年月日，你写出的任何日期都是编的；",
		"（3）不许照抄本说明里的任何字句当成用户的事实；",
		"（4）只能引用上面真实列出的记忆行，一条都不许自己造；",
		"（5）不要把「偏好记忆」这类类型名念进句子里；",
		"（6）不许把方括号那段标注原样抄进回答——它是给你看的元信息，不是正文的一部分。",
		"没有真正用到记忆就**不要**硬凑这句话（编造引用比不引用更糟）；",
		"记忆与当前事实冲突时以当前事实为准，并直说「与此前记录不同」。",
		"以上只影响你**行文措辞**，不改变本次任务原有的输出格式与结构要求。",
	)
	return strings.Join(parts, "\n")
}
