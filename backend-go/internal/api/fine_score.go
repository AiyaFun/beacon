package api

// finePrompt 精排 Go 口径（轮17 A2/A3 共用）：对位 lib/topic/scoring.ts finePrompt。
//
// 逐项对位：关联度闸（relevant=false 是被鼓励的正确答案）→ 结构判定五型（仅 relevant
// 且有真角度时落）→ 六维默认分（60/60/55/50/75/55）→ 加权总分
// （traffic .25/personaFit .25/differentiation .20/monetization .15/compliance .10/cost .05）
// → degraded 时 rationale 尾注「（默认分：AI 返回异常，本条排序参考性低）」。
// degraded（真渠道失败被兜底）重试一次；mocked（无真模型）不重试——与 TS 同判据。
// 无渠道：ready=false 交调用方走各自兜底（如实标，不假装评过）。

import (
	"encoding/json"
	"math"
	"net/http"
	"strings"

	"iyunci.cn/beacon/internal/httpx"

	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
)

var angleShapes = []string{"definition", "comparison", "list", "process", "judgment"}

var angleShapeLabels = map[string]string{
	"definition": "定义型", "comparison": "对比型", "list": "清单型", "process": "流程型", "judgment": "判断型",
}

var angleShapeRules = map[string]string{
	"definition": "必须划出边界——它是什么，更要说清它不是什么",
	"comparison": "必须点名对比的双方/多方，并给出至少两个对比维度（成本、门槛、适用人群……）",
	"list":       "必须给出条目数，并说清这些条目的并列口径（按什么切分、彼此为什么不重叠）",
	"process":    "必须给出步骤边界——从哪一步开始、到哪一步为止、中间大致几步",
	"judgment":   "必须给出结论方向（该/不该、值/不值）和支撑它的判据，不许骑墙",
}

func normalizeAngleShape(raw string) *string {
	t := strings.TrimSpace(raw)
	lower := strings.ToLower(t)
	for _, s := range angleShapes {
		if lower == s || t == angleShapeLabels[s] {
			return &s
		}
	}
	return nil
}

type fineCandidate struct {
	Title, SourceType string
	SourceRef         *string
	Evidence          *string
	WindowHint        *string
	BlueSea           *float64
}

type fineResult struct {
	Angle      string
	AngleShape *string
	Rationale  string
	Scores     map[string]float64
	TotalScore float64
	Relevant   bool
	Mocked     bool
	Degraded   bool
}

func (a *App) finePersonaContext(r *http.Request, s *store.Session) (personaText, extra string) {
	ps, ok := a.Store.(store.PersonaReadStore)
	if !ok {
		return "", ""
	}
	raw, fp, _ := ps.AccountPersonaRaw(r.Context(), s.AccountID)
	card := parsePersonaCard(raw)
	var b strings.Builder
	add := func(label, v string) {
		if strings.TrimSpace(v) != "" {
			b.WriteString(label + "：" + strings.TrimSpace(v) + "\n")
		}
	}
	add("身份", card.Identity)
	add("赛道", card.Niche)
	add("价值主张", card.ValueProp)
	add("受众", card.Audience)
	add("语气", card.Tone)
	if len(card.CanDo) > 0 {
		b.WriteString("能做的：" + strings.Join(card.CanDo, "、") + "\n")
	}
	if len(card.CantDo) > 0 {
		b.WriteString("不做的：" + strings.Join(card.CantDo, "、") + "\n")
	}
	extra = strings.TrimSpace(fp)
	if len([]rune(extra)) > 1500 {
		extra = string([]rune(extra)[:1500])
	}
	// 记忆块：取 active 高置信前几条原文（非向量口径；语义召回未迁如实不装）。
	if mems, err := ps.PersonaMemories(r.Context(), s.WorkspaceID, s.AccountID); err == nil {
		var lines []string
		for _, m := range mems {
			if m.Active && !memoryThreat(m.Content) {
				lines = append(lines, m.Content)
			}
			if len(lines) >= 6 {
				break
			}
		}
		if len(lines) > 0 {
			if extra != "" {
				extra += "\n\n"
			}
			extra += "【账号记忆】\n" + strings.Join(lines, "\n")
		}
	}
	return b.String(), extra
}

// fineComplete 带 degraded 的完成口径（Fn=scoring, temp 0.5, JSON）。
func (a *App) fineComplete(r *http.Request, s *store.Session, sys, usr string) (text string, mocked, degraded, ready bool) {
	req := llm.Request{Fn: "scoring", Temperature: 0.5, JSON: true,
		Messages: []llm.Message{{Role: "system", Content: sys}, {Role: "user", Content: usr}}}
	if llmUpstreamOverride != nil {
		t, err := llmUpstreamOverride.Complete(r.Context(), req)
		if err != nil {
			return "", true, true, true
		}
		return t, true, false, true
	}
	gw, res, ok := a.gatewayParts(r.Context(), s)
	if !ok {
		return "", false, false, false
	}
	out, err := gw.Complete(r.Context(), s.TenantID, res, req, "scoring")
	if err != nil {
		return "", true, true, true
	}
	return out.Text, out.Mocked, out.Degraded, true
}

func (a *App) fineScoreGo(r *http.Request, s *store.Session, cand fineCandidate) (fineResult, bool) {
	personaText, extra := a.finePersonaContext(r, s)
	var shapeLines []string
	for _, k := range angleShapes {
		shapeLines = append(shapeLines, "· "+angleShapeLabels[k]+"（angleShape=\""+k+"\"）："+angleShapeRules[k])
	}
	sysParts := []string{
		"你是资深内容选题策划。请对给定热点/选题，结合账号人设、风格指纹、真实数据基线与记忆，输出一个\"差异化切入角\"和六维评分(0-100)。",
		"差异化切入角是强制字段：必须给出一个避开同质化红海的独特角度。",
		"但在给角度之前先判定关联度：如果这条热点跟这个账号只能靠**硬凑**才联系得上（要绕两层才扯到账号的领域，或者只能泛泛谈\"对普通人的启示\"），就把 relevant 设为 false。",
		"relevant=false 是被鼓励的正确答案，不是失败——宁可这一轮少推一条，也不要为了凑数编一个牵强的切入角。",
		"relevant=false 时其余字段照常填（格式要完整），并在 rationale 里一句话说明为什么不适合这个账号。",
		"如果 relevant=true、你确实要给角度：先判定这个角度属于下面哪一种答案结构，再按那一种的形状把角度写实。\n" + strings.Join(shapeLines, "\n") + "\n「从XX角度切入」「结合账号特点解读」这类没有形状的空话不算切入角。\n如果这条角度天然不属于以上任何一种，angleShape 填 \"other\"，不要硬套。\nrelevant=false 时不必判定结构，angleShape 直接填 \"other\"——这条题已经不推荐了，不用再为它设计形状。",
		"评分要参考账号真实数据基线：若该方向贴近账号已被数据验证的擅长切入角，personaFit/traffic 应相应上调；反之保守。",
		"personaFit 要如实反映「这条跟这个账号有多贴」——不要因为你已经想出了一个角度就把它调高。",
	}
	if cand.Evidence != nil && strings.TrimSpace(*cand.Evidence) != "" {
		sysParts = append(sysParts, "用户消息里给出的「已知事实」来自账号历史数据、热榜时间线与读者评论，必须在 rationale 里引用它来解释评分，不得无视；也不得编造事实里没有的数据。")
	}
	if personaText != "" {
		sysParts = append(sysParts, "【账号人设】\n"+personaText)
	}
	if extra != "" {
		sysParts = append(sysParts, extra)
		sysParts = append(sysParts, "若账号的风格指纹/真实数据基线里显示某一种结构在这个账号跑得更好，优先沿用那一种；基线里没有这个信息就按选题本身的性质判，不要凭空断言账号擅长某种结构。")
	}
	sysParts = append(sysParts, "严格输出 JSON：{\"relevant\":true,\"angleShape\":\"definition|comparison|list|process|judgment|other\",\"angle\":\"...\",\"scores\":{\"traffic\":0,\"personaFit\":0,\"cost\":0,\"monetization\":0,\"compliance\":0,\"differentiation\":0},\"rationale\":\"...\"}")
	sys := strings.Join(sysParts, "\n\n")
	var ub strings.Builder
	ub.WriteString("选题：" + cand.Title)
	if cand.Evidence != nil && strings.TrimSpace(*cand.Evidence) != "" {
		ub.WriteString("\n已知事实（来自账号历史数据/热榜时间线/读者评论，不是推测）：" + *cand.Evidence)
	}
	if cand.WindowHint != nil && strings.TrimSpace(*cand.WindowHint) != "" {
		ub.WriteString("\n时间窗口：" + *cand.WindowHint)
	}
	text, mocked, degraded, ready := a.fineComplete(r, s, sys, ub.String())
	if !ready {
		return fineResult{}, false
	}
	// degraded 才重试一次（mocked 不重试，与 TS 同判据；Go 侧不再叠退避睡眠，墙钟口径在响应注记）。
	if degraded && !mocked {
		if t2, m2, d2, ok2 := a.fineComplete(r, s, sys, ub.String()); ok2 && !d2 {
			text, mocked, degraded = t2, m2, d2
		}
	}
	var parsed struct {
		Relevant   *bool               `json:"relevant"`
		AngleShape string              `json:"angleShape"`
		Angle      string              `json:"angle"`
		Scores     *map[string]float64 `json:"scores"`
		Rationale  string              `json:"rationale"`
	}
	_ = json.Unmarshal([]byte(extractJSONObj(text)), &parsed)
	noScores := parsed.Scores == nil
	scores := map[string]float64{"traffic": 60, "personaFit": 60, "cost": 55, "monetization": 50, "compliance": 75, "differentiation": 55}
	if parsed.Scores != nil {
		for k, v := range *parsed.Scores {
			if _, known := scores[k]; known {
				if v < 0 {
					v = 0
				}
				if v > 100 {
					v = 100
				}
				scores[k] = v
			}
		}
	}
	relevant := parsed.Relevant == nil || *parsed.Relevant
	angle := strings.TrimSpace(parsed.Angle)
	var shape *string
	if relevant && angle != "" {
		shape = normalizeAngleShape(parsed.AngleShape)
	}
	if angle == "" {
		angle = "差异化切入角（待补充）"
	}
	rationale := strings.TrimSpace(parsed.Rationale)
	if noScores {
		rationale += "（默认分：AI 返回异常，本条排序参考性低）"
	}
	total := math.Round(scores["traffic"]*0.25 + scores["personaFit"]*0.25 + scores["differentiation"]*0.2 + scores["monetization"]*0.15 + scores["compliance"]*0.1 + scores["cost"]*0.05)
	return fineResult{
		Angle: angle, AngleShape: shape, Rationale: rationale, Scores: scores,
		TotalScore: total, Relevant: relevant, Mocked: mocked, Degraded: degraded || noScores,
	}, true
}

// topicsRescore 对位 actRescoreTopic：单条重新评分并落库（轮17 A2 取代旧 rescore 空转口径）。
func (a *App) topicsRescore(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "topic.manage") {
		return
	}
	if !demoGuard(w, s) {
		return
	}
	var body struct {
		TopicID string `json:"topicId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	rs, ok := a.Store.(store.TopicsReadStore)
	if !ok {
		notMigrated(w, "topics store")
		return
	}
	topic, _ := rs.TopicFullByID(r.Context(), s.AccountID, strings.TrimSpace(body.TopicID))
	if topic == nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "选题不存在或不属于当前账号"})
		return
	}
	scored, ready := a.fineScoreGo(r, s, fineCandidate{
		Title: topic.Title, SourceType: topic.SourceType, SourceRef: topic.SourceRef,
		Evidence: topic.Evidence, WindowHint: topic.WindowHint, BlueSea: topic.BlueSea,
	})
	if !ready {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "未配置模型渠道，重新评分未执行（原分数未改动，不假装评过）"})
		return
	}
	scoresJSON, _ := json.Marshal(scored.Scores)
	done, err := rs.TopicRescoreUpdate(r.Context(), s.AccountID, topic.ID, scored.Angle, scored.AngleShape,
		scored.Rationale, string(scoresJSON), scored.TotalScore, scored.Mocked, scored.Degraded)
	if err != nil || !done {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "stillDegraded": scored.Mocked || scored.Degraded, "persisted": true,
		"totalScore": scored.TotalScore, "scores": scored.Scores, "angle": scored.Angle,
		"note": "六维评分已落库（TopicIdea 同步更新，读面回读一致）；证据字段原样带回未改动",
	})
}
