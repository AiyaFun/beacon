package api

// persona LLM 三件套编排（轮16 组2）：冷启动两步（追问/扩写）、风格分析、记忆优化+人设建议。
// 对位 app/(app)/persona/actions.ts actAskPersonaQuestions/actExpandPersona/actAnalyzeStyle/actOptimizeMemory
// 与 lib/persona.ts、lib/style.ts、lib/memory/optimize.ts。
// 降级口径同 TS：追问失败/无渠道 → 固定五问（fallback 标）；扩写失败 → 本地规则草稿（degraded 标，只搬用户原话）；
// 风格分析无渠道 501 如实（不编造风格标签）；优化为确定性卫生（无 LLM），向量补算依赖 BEACON_EMBED_* 未配如实跳过。

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/embed"
	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
)

var personaQuestionKeys = []string{"what", "who", "why", "edge", "platform"}

var defaultPersonaQuestions = []map[string]any{
	{"key": "what", "question": "你打算持续输出什么内容？", "hint": "卖什么 · 越具体越好，如「用 AI 工具接单做副业的实操教程」"},
	{"key": "who", "question": "你想讲给谁听？", "hint": "给谁 · 如「想搞副业但没整块时间的职场新人」"},
	{"key": "why", "question": "凭什么是你？你的独特经历或优势是什么？", "hint": "凭什么 · 如「自己用 AI 接单半年，从 0 做到月入 2 万」"},
	{"key": "edge", "question": "有什么是你绝对不碰的内容？希望用什么语气说话？", "hint": "如「不碰荐股、不承诺收入；像朋友聊天，不端着」"},
	{"key": "platform", "question": "你主要在哪些平台发内容？", "hint": "可选：抖音 / 小红书 / 公众号 / B站 / 视频号 / X / YouTube / TikTok / 微博 / 知乎 / 头条号 / 百家号 / 快手"},
}

var questionFields = map[string][]string{
	"what": {"identity", "niche", "canDo"}, "who": {"audience"}, "why": {"valueProp"},
	"edge": {"cantDo", "tone"}, "platform": {"platforms"},
}

var personaFieldKeys = []string{"identity", "audience", "valueProp", "niche", "tone", "canDo", "cantDo", "platforms"}

var platformKeySet = map[string]bool{
	"douyin": true, "xiaohongshu": true, "wechat": true, "bilibili": true, "shipinhao": true,
	"x": true, "youtube": true, "tiktok": true, "weibo": true, "zhihu": true,
	"toutiao": true, "baijiahao": true, "kuaishou": true, "multi": true,
}

var personaPlatformAliases = map[string]string{
	"微信公众号": "wechat", "公众号": "wechat", "微信": "wechat",
	"哔哩哔哩": "bilibili", "b站": "bilibili", "b 站": "bilibili",
	"twitter": "x", "推特": "x", "抖音": "douyin", "小红书": "xiaohongshu",
	"视频号": "shipinhao", "微博": "weibo", "知乎": "zhihu", "头条号": "toutiao",
	"百家号": "baijiahao", "快手": "kuaishou", "油管": "youtube",
}

func detectPlatformsGo(values []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, v := range values {
		k := strings.TrimSpace(v)
		if !platformKeySet[k] {
			if a, ok := personaPlatformAliases[k]; ok {
				k = a
			} else if a, ok := personaPlatformAliases[strings.ToLower(k)]; ok {
				k = a
			} else {
				continue
			}
		}
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}

func cleanSentence(raw string) string {
	t := strings.TrimSpace(raw)
	if rr := []rune(t); len(rr) > 200 {
		t = string(rr[:200])
	}
	return t
}

// personaLLMComplete fn 路由名同 TS llmComplete 第二参（chat/generation/compliance）。
func (a *App) personaLLMComplete(r *http.Request, s *store.Session, fn, sys, usr string, temp float64) (string, bool, bool) {
	req := llm.Request{Fn: fn, Temperature: temp, JSON: true,
		Messages: []llm.Message{{Role: "system", Content: sys}, {Role: "user", Content: usr}}}
	if llmUpstreamOverride != nil {
		text, err := llmUpstreamOverride.Complete(r.Context(), req)
		if err != nil {
			return "", true, true
		}
		return text, true, true
	}
	gw, res, ok := a.gatewayParts(r.Context(), s)
	if !ok {
		return "", false, false
	}
	out, err := gw.Complete(r.Context(), s.TenantID, res, req, fn)
	if err != nil {
		return "", true, true
	}
	return out.Text, out.Mocked, true
}

func stripJSONFence(text string) string {
	if i := strings.Index(text, "```"); i >= 0 {
		rest := text[i+3:]
		rest = strings.TrimPrefix(rest, "json")
		if j := strings.Index(rest, "```"); j >= 0 {
			rest = rest[:j]
		}
		return strings.TrimSpace(rest)
	}
	return strings.TrimSpace(text)
}

func (a *App) personaAskQuestions(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.personaGuard(w, r)
	if !ok {
		return
	}
	var body struct {
		Sentence string `json:"sentence"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	one := cleanSentence(body.Sentence)
	if len([]rune(one)) < 4 {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "请先用一句话介绍你的账号（至少 4 个字）"})
		return
	}
	sys := "你是资深账号定位顾问。用户给你一句话自我介绍，你要提出 3–5 个最关键的追问，帮他把账号人设讲清楚。\n必问三件事：卖什么（what）、给谁（who）、凭什么是他（why）；可选再问内容红线与语气（edge）、主战平台（platform）。\nkey 只能取这五个值之一，不得自创，不得重复。问题要结合他那句话具体化，不要问放之四海皆准的空话。\n严格输出 JSON，不要解释、不要代码块：{\"questions\":[{\"key\":\"what\",\"question\":\"...\",\"hint\":\"...\"}]}"
	text, mocked, ready := a.personaLLMComplete(r, s, "chat", sys, "一句话自我介绍："+one, 0.6)
	if ready {
		var parsed struct {
			Questions []struct {
				Key      string `json:"key"`
				Question string `json:"question"`
				Hint     string `json:"hint"`
			} `json:"questions"`
		}
		valid := []map[string]any{}
		seen := map[string]bool{}
		if json.Unmarshal([]byte(stripJSONFence(text)), &parsed) == nil {
			for _, q := range parsed.Questions {
				keyOK := false
				for _, k := range personaQuestionKeys {
					if q.Key == k {
						keyOK = true
					}
				}
				qtext := strings.TrimSpace(q.Question)
				if !keyOK || seen[q.Key] || len([]rune(qtext)) < 4 {
					continue
				}
				seen[q.Key] = true
				if rr := []rune(qtext); len(rr) > 80 {
					qtext = string(rr[:80])
				}
				hint := strings.TrimSpace(q.Hint)
				if rr := []rune(hint); len(rr) > 80 {
					hint = string(rr[:80])
				}
				valid = append(valid, map[string]any{"key": q.Key, "question": qtext, "hint": hint})
			}
		}
		if len(valid) >= 3 {
			if len(valid) > 5 {
				valid = valid[:5]
			}
			httpx.JSON(w, 200, map[string]any{"ok": true, "questions": valid, "mocked": mocked, "fallback": false})
			return
		}
	}
	// 追问失败/无渠道不卡死冷启动：固定五问 + fallback 如实标（同 TS）
	httpx.JSON(w, 200, map[string]any{"ok": true, "questions": defaultPersonaQuestions, "mocked": false, "fallback": true})
}

type personaAnswer struct {
	Key      string `json:"key"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
	Skipped  bool   `json:"skipped"`
}

func validatePersonaDraft(raw string) (personaCard, []string) {
	var v map[string]any
	if json.Unmarshal([]byte(stripJSONFence(raw)), &v) != nil || v == nil {
		return personaCard{}, []string{"模型没有返回 JSON（可能返回了大段自然语言或空响应）"}
	}
	str := func(k string, max int) string {
		s, _ := v[k].(string)
		s = strings.TrimSpace(s)
		if rr := []rune(s); len(rr) > max {
			s = string(rr[:max])
		}
		return s
	}
	list := func(k string) []string {
		arr, _ := v[k].([]any)
		out := []string{}
		for _, x := range arr {
			if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
				s = strings.TrimSpace(s)
				if rr := []rune(s); len(rr) > 60 {
					s = string(rr[:60])
				}
				out = append(out, s)
			}
		}
		return out
	}
	card := personaCard{
		Identity: str("identity", 120), Audience: str("audience", 120), ValueProp: str("valueProp", 200),
		Niche: str("niche", 60), Tone: str("tone", 120), CanDo: list("canDo"), CantDo: list("cantDo"),
	}
	plats, _ := v["platforms"].([]any)
	var pstr []string
	for _, x := range plats {
		if s, ok := x.(string); ok {
			pstr = append(pstr, s)
		}
	}
	card.Platforms = detectPlatformsGo(pstr)
	var issues []string
	if card.Identity == "" {
		issues = append(issues, "identity：不能为空")
	}
	if card.Audience == "" {
		issues = append(issues, "audience：不能为空")
	}
	if card.ValueProp == "" {
		issues = append(issues, "valueProp：不能为空")
	}
	if card.Niche == "" {
		issues = append(issues, "niche：不能为空")
	}
	if card.Tone == "" {
		issues = append(issues, "tone：不能为空")
	}
	if len(card.CanDo) < 1 || len(card.CanDo) > 8 {
		issues = append(issues, "canDo：至少 1 条、最多 8 条")
	}
	if len(card.CantDo) < 1 || len(card.CantDo) > 8 {
		issues = append(issues, "cantDo：至少 1 条、最多 8 条")
	}
	if len(issues) > 6 {
		issues = issues[:6]
	}
	return card, issues
}

func localPersonaDraftGo(sentence string, answers []personaAnswer) personaCard {
	ans := func(k string) string {
		for _, a := range answers {
			if a.Key == k && !a.Skipped && strings.TrimSpace(a.Answer) != "" {
				return strings.TrimSpace(a.Answer)
			}
		}
		return ""
	}
	what, edge := ans("what"), ans("edge")
	cut := func(s string, max int) string {
		if rr := []rune(s); len(rr) > max {
			return string(rr[:max])
		}
		return s
	}
	card := personaCard{
		Identity: cut(sentence, 120), Audience: ans("who"), ValueProp: ans("why"),
		Niche: cut(what, 60), Tone: edge, Platforms: detectPlatformsGo([]string{ans("platform")}),
	}
	if what != "" {
		card.CanDo = []string{cut(what, 60)}
	}
	if edge != "" {
		card.CantDo = []string{cut(edge, 60)}
	}
	if card.CanDo == nil {
		card.CanDo = []string{}
	}
	if card.CantDo == nil {
		card.CantDo = []string{}
	}
	if card.Platforms == nil {
		card.Platforms = []string{}
	}
	return card
}

func buildFieldStatesGo(answers []personaAnswer, degraded bool) map[string]any {
	out := map[string]any{}
	for _, k := range personaFieldKeys {
		if degraded {
			out[k] = map[string]any{"confidence": 0.2, "source": "local", "note": "本地草稿，未经 AI 扩写"}
		} else {
			out[k] = map[string]any{"confidence": 0.6, "source": "sentence"}
		}
	}
	for _, q := range answers {
		for _, f := range questionFields[q.Key] {
			if degraded {
				continue
			}
			if q.Skipped {
				out[f] = map[string]any{"confidence": 0.35, "source": "ai-guess", "note": "你跳过了这个问题，这是 AI 填的保守默认值"}
			} else {
				out[f] = map[string]any{"confidence": 0.9, "source": "answer"}
			}
		}
	}
	return out
}

func (a *App) personaExpand(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.personaGuard(w, r)
	if !ok {
		return
	}
	var body struct {
		Sentence string          `json:"sentence"`
		Answers  []personaAnswer `json:"answers"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	one := cleanSentence(body.Sentence)
	if len([]rune(one)) < 4 {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "请先用一句话介绍你的账号（至少 4 个字）"})
		return
	}
	answers := []personaAnswer{}
	for _, an := range body.Answers {
		keyOK := false
		for _, k := range personaQuestionKeys {
			if an.Key == k {
				keyOK = true
			}
		}
		if !keyOK {
			continue
		}
		q := an.Question
		if rr := []rune(q); len(rr) > 80 {
			q = string(rr[:80])
		}
		ans := strings.TrimSpace(an.Answer)
		if rr := []rune(ans); len(rr) > 300 {
			ans = string(rr[:300])
		}
		answers = append(answers, personaAnswer{Key: an.Key, Question: q, Answer: ans, Skipped: an.Skipped || ans == ""})
		if len(answers) >= 5 {
			break
		}
	}
	qaBlock := "（用户未回答任何追问，请仅依据那句话保守推断）"
	if len(answers) > 0 {
		var lines []string
		for i, an := range answers {
			if an.Skipped {
				lines = append(lines, fmt.Sprintf("%d. %s\n   →（用户跳过，请用保守的通用默认值填充，不要编造具体事实）", i+1, an.Question))
			} else {
				lines = append(lines, fmt.Sprintf("%d. %s\n   → %s", i+1, an.Question, an.Answer))
			}
		}
		qaBlock = strings.Join(lines, "\n")
	}
	sys := "你是资深账号定位顾问。把用户的一句话自我介绍与追问回答，扩写成一张完整的账号人设卡。\n\n硬性要求：\n1. 只依据用户提供的信息推断。禁止编造用户没提过的经历、收入数字、粉丝量、职称与背书。\n2. 用户跳过的问题，给保守的通用默认值，不要编造具体事实。\n3. cantDo 是内容红线，要结合赛道给出真实可执行的红线（如医疗建议、金融荐股、收入承诺）。\n4. platforms 只能从这些里选：douyin(抖音)、xiaohongshu(小红书)、wechat(公众号)、bilibili(B站)、shipinhao(视频号)、x(X)、youtube(YouTube)、tiktok(TikTok)、weibo(微博)、zhihu(知乎)、toutiao(头条号)、baijiahao(百家号)、kuaishou(快手)；拿不准就给空数组。\n5. identity/audience/valueProp/niche/tone 均为非空短句；canDo 与 cantDo 各 3–5 条，每条不超过 20 字。\n\n严格输出 JSON，不要任何解释文字、不要 markdown 代码块：\n{\"identity\":\"\",\"audience\":\"\",\"valueProp\":\"\",\"niche\":\"\",\"tone\":\"\",\"canDo\":[\"\"],\"cantDo\":[\"\"],\"platforms\":[\"\"]}"
	usr := "一句话自我介绍：" + one + "\n\n追问与回答：\n" + qaBlock

	text, mocked, ready := a.personaLLMComplete(r, s, "generation", sys, usr, 0.6)
	var issues []string
	if ready {
		card, iss := validatePersonaDraft(text)
		if len(iss) == 0 {
			httpx.JSON(w, 200, map[string]any{"ok": true, "draft": map[string]any{
				"card": card, "fields": buildFieldStatesGo(answers, false), "mocked": mocked, "degraded": false, "issues": []string{},
			}})
			return
		}
		issues = iss
		// 一次修复重试（Mock 确定性重试无意义，同 TS 跳过）
		if !mocked {
			retrySys := sys
			retryUsr := usr + "\n\n上次输出不合要求：" + strings.Join(iss, "；") + "。请只输出符合要求的 JSON，不要任何其他文字。"
			text2, mocked2, ready2 := a.personaLLMComplete(r, s, "generation", retrySys, retryUsr, 0.2)
			if ready2 {
				if card2, iss2 := validatePersonaDraft(text2); len(iss2) == 0 {
					httpx.JSON(w, 200, map[string]any{"ok": true, "draft": map[string]any{
						"card": card2, "fields": buildFieldStatesGo(answers, false), "mocked": mocked2, "degraded": false, "issues": []string{},
					}})
					return
				} else {
					issues = iss2
				}
			}
		}
	} else {
		issues = []string{"模型渠道未配置"}
	}
	// 降级：本地规则草稿（只搬用户原话，degraded 如实标，同 TS）
	httpx.JSON(w, 200, map[string]any{"ok": true, "draft": map[string]any{
		"card": localPersonaDraftGo(one, answers), "fields": buildFieldStatesGo(answers, true),
		"mocked": mocked, "degraded": true, "issues": issues,
	}})
}

type fpItem struct {
	Tag   string  `json:"tag"`
	Score float64 `json:"score"`
	Count int     `json:"count"`
}

func parseFPItems(raw any) []fpItem {
	arr, _ := raw.([]any)
	out := []fpItem{}
	for _, x := range arr {
		m, ok := x.(map[string]any)
		if !ok {
			continue
		}
		tag, _ := m["tag"].(string)
		if strings.TrimSpace(tag) == "" {
			continue
		}
		if rr := []rune(tag); len(rr) > 20 {
			tag = string(rr[:20])
		}
		score := 0.5
		if v, ok := m["score"].(float64); ok {
			score = math.Max(0, math.Min(1, v))
		}
		out = append(out, fpItem{Tag: tag, Score: score, Count: 1})
		if len(out) >= 6 {
			break
		}
	}
	return out
}

func mergeFPLayer(existing, incoming []fpItem) []fpItem {
	byTag := map[string]*fpItem{}
	order := []string{}
	for _, it := range existing {
		cp := it
		byTag[it.Tag] = &cp
		order = append(order, it.Tag)
	}
	for _, it := range incoming {
		if prev, ok := byTag[it.Tag]; ok {
			prev.Count += it.Count
			prev.Score = math.Min(1, prev.Score+0.1)
		} else {
			cp := it
			byTag[it.Tag] = &cp
			order = append(order, it.Tag)
		}
	}
	out := []fpItem{}
	for _, k := range order {
		out = append(out, *byTag[k])
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Count > out[j].Count
	})
	if len(out) > 6 {
		out = out[:6]
	}
	return out
}

func (a *App) personaAnalyzeStyle(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.personaGuard(w, r)
	if !ok {
		return
	}
	pw, ok := a.personaWriteStore(w)
	if !ok {
		return
	}
	rs, rok := a.Store.(store.StudioReadStore)
	if !rok {
		notMigrated(w, "studio read store")
		return
	}
	ctx := r.Context()
	drafts, _ := rs.DraftsListLite(ctx, s.AccountID)
	var texts []string
	for i, d := range drafts {
		if i >= 10 {
			break
		}
		text := ""
		if versions, err := rs.VersionsRecent(ctx, d.ID, 1); err == nil && len(versions) > 0 {
			text = versions[0].Content
		}
		if text == "" {
			text = d.Title
		}
		if len([]rune(text)) > 20 {
			texts = append(texts, text)
		}
	}
	if len(texts) < 2 {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "至少需要 2 条草稿/作品才能提取风格"})
		return
	}
	samples := texts
	if len(samples) > 5 {
		samples = samples[:5]
	}
	var parts []string
	for _, t := range samples {
		if rr := []rune(t); len(rr) > 500 {
			t = string(rr[:500])
		}
		parts = append(parts, t)
	}
	sys := "你是内容风格分析引擎。分析以下内容样本，提取稳定的风格特征。\n\n语气层 voice（最多 6 个标签）：\n关注表达方式，如：幽默、专业、口语化、毒舌、温暖、犀利、克制、煽情、理性、故事感\n\n结构层 format（最多 6 个标签）：\n关注内容组织方式，如：列表体、教程式、故事线、对比测评、问答体、金句体、数据驱动、碎碎念\n\n输出 JSON：\n{\"voice\":[{\"tag\":\"标签\",\"score\":0.8}],\"format\":[{\"tag\":\"标签\",\"score\":0.7}]}\n\nscore 为 0-1 的置信度（出现在多个样本中=高分）。只提取确信的特征，宁缺毋滥。"
	text, mocked, ready := a.personaLLMComplete(r, s, "compliance", sys, strings.Join(parts, "\n---\n"), 0.2)
	if !ready {
		httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_configured", "error": "未配置模型渠道，风格分析未跑（不编造风格标签）；配置后重试"})
		return
	}
	var parsed map[string]any
	_ = json.Unmarshal([]byte(stripJSONFence(text)), &parsed)
	voice := parseFPItems(parsed["voice"])
	format := parseFPItems(parsed["format"])
	// 合并既有指纹（topic 层保留）
	var existing struct {
		Voice  []fpItem `json:"voice"`
		Format []fpItem `json:"format"`
		Topic  []fpItem `json:"topic"`
	}
	if ps, ok := a.Store.(store.PersonaReadStore); ok {
		_, fpRaw, _ := ps.AccountPersonaRaw(ctx, s.AccountID)
		_ = json.Unmarshal([]byte(fpRaw), &existing)
	}
	if existing.Voice == nil {
		existing.Voice = []fpItem{}
	}
	if existing.Format == nil {
		existing.Format = []fpItem{}
	}
	if existing.Topic == nil {
		existing.Topic = []fpItem{}
	}
	merged := map[string]any{
		"voice": mergeFPLayer(existing.Voice, voice), "format": mergeFPLayer(existing.Format, format), "topic": existing.Topic,
	}
	fpJSON, _ := json.Marshal(merged)
	if err := pw.SetStyleFingerprint(ctx, s.AccountID, string(fpJSON)); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "mocked": mocked, "voice": merged["voice"], "format": merged["format"]})
}

// personaLearningProposals 对位 optimize.ts 纯规则建议（零 LLM、只提议）。
func personaLearningProposals(memories []store.JobMemory) []map[string]any {
	strong := []store.JobMemory{}
	for _, m := range memories {
		if m.Active && m.HitCount >= 2 {
			strong = append(strong, m)
		}
	}
	byType := func(t string) []store.JobMemory {
		var out []store.JobMemory
		for _, m := range strong {
			if m.Type == t {
				out = append(out, m)
			}
		}
		return out
	}
	evidence := func(ms []store.JobMemory) string {
		var cs []string
		for i, m := range ms {
			if i >= 3 {
				break
			}
			cs = append(cs, m.Content)
		}
		return strings.Join(cs, "；")
	}
	proposals := []map[string]any{}
	if prefs := byType("preference"); len(prefs) >= 2 {
		proposals = append(proposals, map[string]any{"kind": "persona", "text": "你的改稿口味已稳定成形，考虑把这些偏好写进人设卡的「风格」，让每次生成默认就对味。", "evidence": evidence(prefs)})
	}
	if perf := byType("performance"); len(perf) >= 2 {
		proposals = append(proposals, map[string]any{"kind": "direction", "text": "有几类内容你的数据反复验证跑得好，考虑把它固化成账号的「擅长方向」，选题引擎会更聚焦。", "evidence": evidence(perf)})
	}
	if facts := byType("fact"); len(facts) >= 3 {
		proposals = append(proposals, map[string]any{"kind": "audience", "text": "沉淀了不少行业/粉丝画像事实，考虑核对并补进人设卡的「目标受众」，会诊与生成会更精准。", "evidence": evidence(facts)})
	}
	return proposals
}

func (a *App) personaOptimize(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.personaGuard(w, r)
	if !ok {
		return
	}
	jc, ok := a.jobStore()
	if !ok {
		notMigrated(w, "job channels store")
		return
	}
	ctx := r.Context()
	all, err := jc.MemoriesByWorkspace(ctx, s.WorkspaceID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	// 确定性卫生（与 JobOptimizeMemory 同口径，限定本工作区）
	groups := map[string][]store.JobMemory{}
	var keys []string
	for _, m := range all {
		acc := "ws"
		if m.AccountID != nil {
			acc = *m.AccountID
		}
		k := acc + "|" + m.Type + "|" + normMemoryContent(m.Content)
		if _, seen := groups[k]; !seen {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], m)
	}
	merged, promoted, retired := 0, 0, 0
	var survivors []store.JobMemory
	for _, k := range keys {
		g := groups[k]
		if len(g) == 1 {
			survivors = append(survivors, g[0])
			continue
		}
		sort.Slice(g, func(i, j int) bool {
			if g[i].Confidence != g[j].Confidence {
				return g[i].Confidence > g[j].Confidence
			}
			if g[i].HitCount != g[j].HitCount {
				return g[i].HitCount > g[j].HitCount
			}
			return g[i].ID < g[j].ID
		})
		keep := g[0]
		sumHits, maxConf := 0, 0.0
		var dupIDs []string
		for _, m := range g {
			sumHits += m.HitCount
			maxConf = math.Max(maxConf, m.Confidence)
		}
		for _, m := range g[1:] {
			dupIDs = append(dupIDs, m.ID)
		}
		active := keep.Type == "persona" || sumHits >= 2 || maxConf >= 0.7
		_ = jc.UpdateMemory(ctx, keep.ID, sumHits, math.Min(1, maxConf), active)
		_ = jc.DeleteMemories(ctx, dupIDs)
		merged += len(dupIDs)
		keep.HitCount, keep.Confidence, keep.Active = sumHits, math.Min(1, maxConf), active
		survivors = append(survivors, keep)
	}
	now := time.Now()
	for _, m := range survivors {
		shouldActive := m.Type == "persona" || m.HitCount >= 2 || m.Confidence >= 0.7
		if shouldActive && !m.Active {
			_ = jc.UpdateMemory(ctx, m.ID, m.HitCount, m.Confidence, true)
			promoted++
			continue
		}
		ageDays := now.Sub(m.UpdatedAt).Hours() / 24
		recency := math.Max(0.2, math.Pow(0.5, ageDays/30))
		if m.Active && m.Type != "persona" && m.HitCount <= 1 && m.Confidence < 0.35 && ageDays > 45 && recency <= 0.2 {
			_ = jc.UpdateMemory(ctx, m.ID, m.HitCount, m.Confidence, false)
			retired++
		}
	}
	total := len(survivors)
	active := 0
	for _, m := range survivors {
		if m.Type == "persona" || m.HitCount >= 2 || m.Confidence >= 0.7 {
			active++
		}
	}
	var parts []string
	if merged > 0 {
		parts = append(parts, fmt.Sprintf("合并重复 %d 条", merged))
	}
	if promoted > 0 {
		parts = append(parts, fmt.Sprintf("新生效 %d 条", promoted))
	}
	if retired > 0 {
		parts = append(parts, fmt.Sprintf("降权遗忘 %d 条", retired))
	}
	summary := fmt.Sprintf("记忆已是最优（共 %d 条，%d 条生效），无需调整。", total, active)
	if len(parts) > 0 {
		summary = fmt.Sprintf("%s；当前 %d/%d 条记忆生效。", strings.Join(parts, "，"), active, total)
	}
	// 向量补算（轮21-C）：配了远端 embedder 才真补算，未配如实跳过（不假装补算）
	embedded := 0
	embedNote := "未配置嵌入渠道（BEACON_EMBED_*），向量补算跳过；记忆卫生本体不受影响"
	if e := embed.FromEnv(); !e.Mocked() {
		n, _ := a.backfillMemoryEmbeddings(ctx, s.WorkspaceID, 200)
		embedded = n
		embedNote = fmt.Sprintf("向量补算已执行（%s/%s）：本轮补 %d 条，缺向量的下轮继续", e.Name(), e.Model(), n)
	}
	after, _ := jc.MemoriesByWorkspace(ctx, s.WorkspaceID)
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "summary": summary, "merged": merged, "promoted": promoted, "retired": retired,
		"embedded": embedded, "embedNote": embedNote, "proposals": personaLearningProposals(after),
	})
}
