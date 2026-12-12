package api

// 智囊团会诊面板（轮16 组1）：对位 lib/advisor/panel.ts convene/speakAs 与 advisor/actions.ts。
// 读面（人物卡 + 最近场次 + 六维体检）、发起（选题会诊/草稿会诊，启用人物并行独立发言）、
// 逐条检验（采纳/否决：人物计数→权重→经验笔记→记忆→转选题）、人物管理（增删改/启停）。
// 无渠道 501 如实闸门（不假装出结论）；单席失败/解析失败给兜底意见并在 summary 标 ⚠（同 TS）。
// 提案转选题走 fineScoreGo 精排（轮17 A3）；失败/无渠道退 TS 兜底 75 分 + mocked 标并在 rationale 明说。
// 按采纳意见改一版已迁（轮17 A3）；人物专属数据块差异化下发已迁（轮18-4）；方舟视频理解已迁（轮18-1）。

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"iyunci.cn/beacon/internal/embed"
	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
)

const maxEnabledPersonas = 16

type learnedNote struct {
	Verdict string `json:"verdict"`
	Text    string `json:"text"`
	At      string `json:"at"`
}

// advisorWeight 对位 weight.ts：采纳 +0.12/否决 -0.08 + 数据校准，豁免下限 1，全局钳 0.3–2.0。
func advisorWeight(adopted, rejected int, key string, dataDelta float64) float64 {
	raw := 1 + 0.12*float64(adopted) - 0.08*float64(rejected) + dataDelta
	lo := 0.3
	if key == "expert_contrarian" || key == "expert_compliance" {
		lo = 1
	}
	return math.Min(2, math.Max(lo, math.Round(raw*100)/100))
}

func dataDeltaFromNotes(notes []learnedNote) float64 {
	var d float64
	for _, n := range notes {
		switch n.Verdict {
		case "data_proven":
			d += 0.06
		case "data_failed":
			d -= 0.05
		}
	}
	return math.Max(-0.3, math.Min(0.3, math.Round(d*100)/100))
}

func parseLearnedNotes(raw string) []learnedNote {
	var notes []learnedNote
	if json.Unmarshal([]byte(raw), &notes) != nil || notes == nil {
		return []learnedNote{}
	}
	return notes
}

// growthBlock 对位 panel.ts growthBlock：历史战绩注入人物下次发言。
func growthBlock(p store.AdvisorPersonaRow) string {
	notes := parseLearnedNotes(p.LearnedNotes)
	total := p.AdoptedCount + p.RejectedCount
	var proven, failed []string
	for _, n := range notes {
		if n.Verdict == "data_proven" {
			proven = append(proven, n.Text)
		}
		if n.Verdict == "data_failed" {
			failed = append(failed, n.Text)
		}
	}
	if total == 0 && len(proven)+len(failed) == 0 {
		return ""
	}
	lines := []string{}
	if total > 0 {
		lines = append(lines, fmt.Sprintf("【你的历史战绩】过往提案被检验 %d 次：采纳 %d 次、否决 %d 次（采纳率 %d%%）。", total, p.AdoptedCount, p.RejectedCount, (p.AdoptedCount*100+total/2)/total))
		var ad, rj []string
		for _, n := range notes {
			if n.Verdict == "adopted" {
				ad = append(ad, n.Text)
			}
			if n.Verdict == "rejected" {
				rj = append(rj, n.Text)
			}
		}
		if len(ad) > 3 {
			ad = ad[len(ad)-3:]
		}
		if len(rj) > 3 {
			rj = rj[len(rj)-3:]
		}
		if len(ad) > 0 {
			lines = append(lines, "近期被采纳的方向："+quoteJoin(ad))
		}
		if len(rj) > 0 {
			lines = append(lines, "近期被否决的方向："+quoteJoin(rj))
		}
	}
	if len(proven)+len(failed) > 0 {
		lines = append(lines, fmt.Sprintf("【你的提案上线后的真实数据】跑赢账号基线 %d 次、跑输 %d 次（这是发布回流数据算的，不是用户的主观判断）。", len(proven), len(failed)))
		if len(proven) > 0 {
			lines = append(lines, "被数据验证有效："+quoteJoin(lastN(proven, 3)))
		}
		if len(failed) > 0 {
			lines = append(lines, "未跑出基线："+quoteJoin(lastN(failed, 3)))
		}
	}
	lines = append(lines, "请吸取以上经验：靠近被采纳、被数据验证有效的风格与颗粒度，避免重蹈被否决与跑输的类型，但不要因此放弃你的人物立场。")
	return strings.Join(lines, "\n")
}

func lastN(xs []string, n int) []string {
	if len(xs) > n {
		return xs[len(xs)-n:]
	}
	return xs
}

func quoteJoin(xs []string) string {
	parts := make([]string, len(xs))
	for i, x := range xs {
		parts[i] = "「" + x + "」"
	}
	return strings.Join(parts, "；")
}

func (a *App) advisorStore(w http.ResponseWriter) (store.AdvisorStore, bool) {
	st, ok := a.Store.(store.AdvisorStore)
	if !ok {
		notMigrated(w, "advisor store")
		return nil, false
	}
	return st, true
}

func ensureAdvisorPersonas(ctx context.Context, st store.AdvisorStore, accountID string) ([]store.AdvisorPersonaRow, error) {
	rows, err := st.AdvisorPersonas(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		for _, b := range store.BuiltinAdvisorPanel {
			if _, err := st.AdvisorPersonaCreate(ctx, accountID, b); err != nil {
				return nil, err
			}
		}
		rows, err = st.AdvisorPersonas(ctx, accountID)
	}
	return rows, err
}

func personaView(p store.AdvisorPersonaRow) map[string]any {
	return map[string]any{
		"id": p.ID, "key": p.Key, "name": p.Name, "role": p.Role, "emoji": p.Emoji, "stance": p.Stance,
		"focus": p.Focus, "source": p.Source, "enabled": p.Enabled, "weight": p.Weight,
		"adoptedCount": p.AdoptedCount, "rejectedCount": p.RejectedCount,
	}
}

var advisorTriggerLabel = map[string]string{
	"manual": "主动召唤", "cold_start": "冷启动", "repeated_reject": "连续被拒", "draft_review": "草稿会诊",
}

func (a *App) advisorPanel(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	st, ok := a.advisorStore(w)
	if !ok {
		return
	}
	ctx := r.Context()
	personas, err := ensureAdvisorPersonas(ctx, st, s.AccountID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	weightOf := map[string]float64{}
	emojiOf := map[string]string{}
	pViews := []any{}
	enabled := 0
	for _, p := range personas {
		weightOf[p.Key] = p.Weight
		emojiOf[p.Key] = p.Emoji
		pViews = append(pViews, personaView(p))
		if p.Enabled {
			enabled++
		}
	}
	panelSize := enabled
	if panelSize > maxEnabledPersonas {
		panelSize = maxEnabledPersonas
	}
	var sessionView any
	sess, opinions, _ := st.AdvisorLatestSession(ctx, s.AccountID)
	if sess != nil {
		sortByWeight := func(ops []store.AdvisorOpinionFull) {
			sort.SliceStable(ops, func(i, j int) bool { return weightOf[ops[i].PersonaKey] > weightOf[ops[j].PersonaKey] })
		}
		var aud, exp []store.AdvisorOpinionFull
		adopted, rejected, pending := 0, 0, 0
		for _, o := range opinions {
			if o.PersonaRole == "audience" {
				aud = append(aud, o)
			} else {
				exp = append(exp, o)
			}
			if o.Adopted == nil {
				pending++
			} else if *o.Adopted {
				adopted++
			} else {
				rejected++
			}
		}
		sortByWeight(aud)
		sortByWeight(exp)
		opView := func(o store.AdvisorOpinionFull) map[string]any {
			emoji := emojiOf[o.PersonaKey]
			if emoji == "" {
				if o.PersonaRole == "audience" {
					emoji = "🧑"
				} else {
					emoji = "🧠"
				}
			}
			return map[string]any{
				"id": o.ID, "personaKey": o.PersonaKey, "personaName": o.PersonaName, "personaRole": o.PersonaRole,
				"stance": o.Stance, "suggestion": o.Suggestion, "rationale": o.Rationale, "adopted": o.Adopted,
				"emoji": emoji, "weight": weightOf[o.PersonaKey], "createdAt": o.CreatedAt,
			}
		}
		audV, expV := []any{}, []any{}
		for _, o := range aud {
			audV = append(audV, opView(o))
		}
		for _, o := range exp {
			expV = append(expV, opView(o))
		}
		sessionView = map[string]any{
			"id": sess.ID, "trigger": sess.Trigger, "triggerLabel": advisorTriggerLabel[sess.Trigger],
			"topicSeed": sess.TopicSeed, "draftRef": sess.DraftRef, "summary": sess.Summary, "createdAt": sess.CreatedAt,
			"audience": audV, "expert": expV,
			"counts": map[string]any{"adopted": adopted, "rejected": rejected, "pending": pending},
		}
	}
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "personas": pViews, "panelSize": panelSize, "enabledCount": enabled,
		"session": sessionView, "scorecard": a.advisorScorecard(ctx, s.AccountID),
		"unmigrated":   []string{},
		"migratedNote": "提案精排（finePrompt 口径）与按采纳意见改稿（actReviseByAdvice）已迁（轮17 A3）；精排无渠道/失败时仍退占位 75 分并如实标 mocked。人物专属数据块差异化下发已迁（轮18-4）：数据席（数据分析师/算法官）看真实基线+体检结论、竞对席（竞对席/拆解手）看订阅竞对高热作品，其余席位不下发；方舟视频理解已迁（轮18-1）；素材块与会诊连续性回顾块已迁（轮19-2，全员共享），单平台基线块已在草稿会诊时给数据席追加目标平台基线（轮19-2）；指纹块与长期记忆块已迁（轮20-2）；长期记忆语义召回已接（轮21-D：配远端 embedder 时以议题/草稿标题语义召回、命中才用，未配/失败/无命中回落置信×衰减召回）",
	})
}

// advisorScorecard 六维体检，对位 accountHealth + sixDimScorecard。
func (a *App) advisorScorecard(ctx context.Context, accountID string) map[string]any {
	st, ok := a.Store.(store.AdvisorStore)
	if !ok {
		return nil
	}
	var card personaCard
	if ps, ok := a.Store.(store.PersonaReadStore); ok {
		raw, _, _ := ps.AccountPersonaRaw(ctx, accountID)
		card = parsePersonaCard(raw)
	}
	posts, records, _ := st.AdvisorHealthInputs(ctx, accountID)
	scores := accountHealthScores(card, posts, records)
	dims := []struct{ key, name string }{
		{"positioning", "定位清晰度"}, {"quality", "内容质量稳定度"}, {"algoFit", "算法适配度"},
		{"audience", "粉丝结构"}, {"monetization", "变现潜力"}, {"risk", "风险敞口"},
	}
	total := 0.0
	weakest, strongest := dims[0], dims[0]
	wScore, sScore := scores[dims[0].key], scores[dims[0].key]
	scoreView := map[string]any{}
	for _, d := range dims {
		v := scores[d.key]
		scoreView[d.key] = v
		total += float64(v)
		if v < wScore {
			wScore, weakest = v, d
		}
		if v > sScore {
			sScore, strongest = v, d
		}
	}
	totalF := clampScore(total / 6)
	grade := "需要重塑"
	switch {
	case totalF >= 80:
		grade = "基本盘扎实"
	case totalF >= 65:
		grade = "稳中有短板"
	case totalF >= 50:
		grade = "及格待打磨"
	}
	verdict := fmt.Sprintf("综合体检 %d 分（%s）。最强项是「%s」，最该补的是「%s」——建议就这一维召开专项会诊或采纳对应人物提案。", totalF, grade, strongest.name, weakest.name)
	return map[string]any{
		"scores": scoreView, "total": totalF, "verdict": verdict,
		"weakest":   map[string]any{"key": weakest.key, "name": weakest.name, "score": wScore},
		"strongest": map[string]any{"key": strongest.key, "name": strongest.name, "score": sScore},
	}
}

func clampScore(n float64) int {
	return int(math.Max(0, math.Min(100, math.Round(n))))
}

func meanF(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	sum := 0.0
	for _, x := range xs {
		sum += x
	}
	return sum / float64(len(xs))
}

func stabilityScore(xs []float64) float64 {
	if len(xs) < 2 {
		return 60
	}
	m := meanF(xs)
	if m <= 0 {
		return 40
	}
	varSum := 0.0
	for _, x := range xs {
		varSum += (x - m) * (x - m)
	}
	cv := math.Sqrt(varSum/float64(len(xs))) / m
	return float64(clampScore(100 - cv*120))
}

func accountHealthScores(card personaCard, posts, records []store.AdvisorMetricRow) map[string]int {
	boundaryBonus := 0.0
	if len(card.CanDo) > 0 {
		boundaryBonus += 8
	}
	if len(card.CantDo) > 0 {
		boundaryBonus += 8
	}
	positioning := clampScore(float64(personaCompleteness(card))*0.84 + boundaryBonus)

	var engs, completions []float64
	for _, p := range posts {
		m := bParseMetrics(p.Metrics)
		if e := bEngagementRate(m); e != nil {
			engs = append(engs, *e)
		}
		if c, ok := bMetricNum(m, "completion"); ok && c > 0 {
			completions = append(completions, c)
		}
	}
	quality := 45
	if len(posts) > 0 {
		quality = clampScore(stabilityScore(engs)*0.6 + meanF(completions)*100*0.4 + 8)
	}
	platformSet := map[string]bool{}
	for _, p := range posts {
		if p.Platform != "" {
			platformSet[p.Platform] = true
		}
	}
	for _, p := range records {
		if p.Platform != "" {
			platformSet[p.Platform] = true
		}
	}
	for _, p := range card.Platforms {
		platformSet[p] = true
	}
	coverage := math.Min(3, float64(len(platformSet))) / 3
	compMean := meanF(completions) * 100
	if compMean == 0 {
		compMean = 42
	}
	algoFit := clampScore(compMean*0.7 + coverage*30)

	var prEngs, ratios []float64
	fromRec := 0
	for _, rec := range records {
		m := bParseMetrics(rec.Metrics)
		if e := bEngagementRate(m); e != nil {
			prEngs = append(prEngs, *e)
		}
		inter := 0.0
		for _, k := range []string{"likes", "comments", "shares", "collects"} {
			if v, ok := bMetricNum(m, k); ok {
				inter += v
			}
		}
		ratio := 0.0
		if inter > 0 {
			if c, ok := bMetricNum(m, "comments"); ok {
				ratio = c / inter
			}
		}
		ratios = append(ratios, ratio)
		if rec.FromRecommend {
			fromRec++
		}
	}
	prEng := meanF(prEngs)
	audience := 40
	if len(records) > 0 {
		audience = clampScore(prEng*100*6 + meanF(ratios)*100*1.5 + 30)
	}
	hasBiz := 0.0
	if strings.TrimSpace(card.ValueProp) != "" {
		hasBiz = 30
	}
	fromRatio := 0.0
	if len(records) > 0 {
		fromRatio = float64(fromRec) / float64(len(records))
	}
	monetization := clampScore(hasBiz + fromRatio*25 + coverage*25 + prEng*100*2 + 10)

	redlineGuard := 5.0
	if len(card.CantDo) >= 2 {
		redlineGuard = 30
	} else if len(card.CantDo) == 1 {
		redlineGuard = 18
	}
	concentration := 0.0
	if len(platformSet) > 1 {
		concentration = math.Min(1, float64(len(platformSet)-1)/2)
	}
	risk := clampScore(40 + redlineGuard + concentration*25)

	return map[string]int{
		"positioning": positioning, "quality": quality, "algoFit": algoFit,
		"audience": audience, "monetization": monetization, "risk": risk,
	}
}

// advisorComplete 单席发言：假上游注入点与网关同 semantic 口径。
func (a *App) advisorComplete(r *http.Request, s *store.Session, sys, usr string) (string, bool, bool) {
	req := llm.Request{Fn: "advisor", Temperature: 0.7, JSON: true,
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
	out, err := gw.Complete(r.Context(), s.TenantID, res, req, "advisor")
	if err != nil {
		return "", true, true
	}
	return out.Text, out.Mocked, true
}

func (a *App) advisorChannelReady(r *http.Request, s *store.Session) bool {
	if llmUpstreamOverride != nil {
		return true
	}
	_, _, ok := a.gatewayParts(r.Context(), s)
	return ok
}

func parseOpinionDraft(text string) (suggestion, rationale string, ok bool) {
	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return "", "", false
	}
	var v struct {
		Suggestion string `json:"suggestion"`
		Rationale  string `json:"rationale"`
	}
	if json.Unmarshal([]byte(text[start:end+1]), &v) != nil || strings.TrimSpace(v.Suggestion) == "" {
		return "", "", false
	}
	return strings.TrimSpace(v.Suggestion), strings.TrimSpace(v.Rationale), true
}

// conveneCore 并行会诊：每席独立调用，失败/解析失败走兜底（mocked 标记进 summary）。
// ── 人物专属数据块差异化下发（轮18-4，对位 panel.ts P0-6）──
// 只有需要真实数据的席位在场时才取数；数据只发对应席位，不全员广播（并发 token 成本）。

var advisorDataPersonaKeys = map[string]bool{"expert_data_analyst": true, "expert_algo_officer": true}
var advisorCompetitorPersonaKeys = map[string]bool{"expert_competitor": true, "expert_deconstructor": true}

func pctStr(x float64) string { return fmt.Sprintf("%.1f%%", x*100) }

// advisorBaselineBlock 对位 accountPlatformProfiles + accountBaselineBlock（跨平台版）：
// 只累计真的有播放量的样本（缺席不许当 0），按均播放降序各平台一行。
func advisorBaselineBlock(posts, records []store.AdvisorMetricRow) string {
	type prof struct {
		platform string
		sample   int
		avgViews float64
		avgComp  *float64
		engage   *float64
	}
	byPlat := map[string][]map[string]float64{}
	var order []string
	for _, row := range append(append([]store.AdvisorMetricRow{}, records...), posts...) {
		m := parseMetricsMap(row.Metrics)
		v, ok := m["views"]
		if !ok || v <= 0 {
			continue
		}
		if _, seen := byPlat[row.Platform]; !seen {
			order = append(order, row.Platform)
		}
		byPlat[row.Platform] = append(byPlat[row.Platform], m)
	}
	var profs []prof
	for _, plat := range order {
		list := byPlat[plat]
		var vSum, cSum float64
		cN := 0
		var lS, cS, sS, kS float64
		for _, m := range list {
			v := m["views"]
			vSum += v
			lS += m["likes"] / v
			cS += m["comments"] / v
			sS += m["shares"] / v
			kS += m["collects"] / v
			if comp, ok := m["completion"]; ok {
				cSum += comp
				cN++
			}
		}
		n := float64(len(list))
		pr := prof{platform: plat, sample: len(list), avgViews: math.Round(vSum / n)}
		if cN > 0 {
			c := cSum / float64(cN)
			pr.avgComp = &c
		}
		// 四率任一缺（该平台无此数据）整体 null——parseMetricsMap 缺席即不存在，四率在本口径下由 views>0 样本逐项累加；
		// 与 TS 一致：任一率算不出（无 views 样本已过滤）不出现此情形，故直接给出互动率。
		e := (lS + cS + sS + kS) / n
		pr.engage = &e
		profs = append(profs, pr)
	}
	sort.Slice(profs, func(i, j int) bool { return profs[i].avgViews > profs[j].avgViews })
	if len(profs) == 0 {
		return ""
	}
	lines := []string{"【账号真实数据基线（各平台历史表现）】"}
	for _, pr := range profs {
		comp := "无"
		if pr.avgComp != nil {
			comp = pctStr(*pr.avgComp)
		}
		line := fmt.Sprintf("%s：近 %d 条均播放 %d，完播/完读 %s", platformNameOf(pr.platform), pr.sample, int64(pr.avgViews), comp)
		if pr.engage != nil {
			line += "，互动率 " + pctStr(*pr.engage)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// buildAdvisorDataBlock 对位 buildAdvisorDataBlock：基线 + 体检结论，无数据返回空串（不喂占位噪声）。
func (a *App) buildAdvisorDataBlock(ctx context.Context, s *store.Session, st store.AdvisorStore) string {
	posts, records, err := st.AdvisorHealthInputs(ctx, s.AccountID)
	if err != nil {
		return ""
	}
	var parts []string
	if b := advisorBaselineBlock(posts, records); b != "" {
		parts = append(parts, b)
	}
	if len(posts)+len(records) > 0 {
		if sc := a.advisorScorecard(ctx, s.AccountID); sc != nil {
			if v, _ := sc["verdict"].(string); v != "" {
				parts = append(parts, "【账号体检结论】"+v)
			}
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(append([]string{"【真实数据参考（仅你的专家席位可见，请据此发言而非空谈）】"}, parts...), "\n")
}

// buildAdvisorCompetitorBlock 对位 competitorContextBlock：按互动量排（不用 views/20000 的假热度），取 8。
func (a *App) buildAdvisorCompetitorBlock(ctx context.Context, s *store.Session) string {
	cs, ok := a.Store.(store.CompetitorsReadStore)
	if !ok {
		return ""
	}
	posts, err := cs.CompPostsForAdvisor(ctx, s.WorkspaceID, 60)
	if err != nil || len(posts) == 0 {
		return ""
	}
	type ranked struct {
		p    store.CompPostFull
		heat float64
		m    map[string]float64
	}
	var rs []ranked
	for _, p := range posts {
		m := parseMetricsMap(p.Metrics)
		heat := -1.0
		if v := interactionTotal(parseMetricsJSON(p.Metrics)); v != nil {
			heat = *v
		}
		rs = append(rs, ranked{p, heat, m})
	}
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].heat > rs[j].heat })
	if len(rs) > 8 {
		rs = rs[:8]
	}
	lines := []string{"【订阅竞对近期高热作品】"}
	for _, r := range rs {
		var bits []string
		if v, ok := r.m["views"]; ok && v > 0 {
			bits = append(bits, fmt.Sprintf("播放 %d", int64(v)))
		}
		if v, ok := r.m["likes"]; ok && v > 0 {
			bits = append(bits, fmt.Sprintf("点赞 %d", int64(v)))
		}
		if v, ok := r.m["comments"]; ok && v > 0 {
			bits = append(bits, fmt.Sprintf("评论 %d", int64(v)))
		}
		line := "- 【" + platformNameOf(r.p.Platform) + "】" + r.p.Title
		if len(bits) > 0 {
			line += "（" + strings.Join(bits, "，") + "）"
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// ── 轮19-2：advisor 剩余共享块（素材 / 会诊连续性回顾）与单平台基线块调用点 ──

var advisorMaterialTypes = map[string]bool{"experience": true, "case": true, "opinion": true}

// advisorMaterialBlock 对位 materialPromptBlock + loadMaterials：只收经历/案例/观点，内容截 300 rune。
func (a *App) advisorMaterialBlock(ctx context.Context, s *store.Session) string {
	ms, ok := a.Store.(store.MediaPagesStore)
	if !ok {
		return ""
	}
	rows, err := ms.MaterialsFull(ctx, s.AccountID)
	if err != nil {
		return ""
	}
	var lines []string
	for _, mt := range rows {
		if !advisorMaterialTypes[mt.Type] {
			continue
		}
		content := mt.Content
		if rr := []rune(content); len(rr) > 300 {
			content = string(rr[:300])
		}
		line := "- 【" + materialTypeLabels[mt.Type] + "】" + content
		var tags []string
		if json.Unmarshal([]byte(mt.Tags), &tags) == nil && len(tags) > 0 {
			line += " [" + strings.Join(tags, ", ") + "]"
		}
		lines = append(lines, line)
		if len(lines) >= 40 {
			break
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "【素材库】以下是用户的真实经历与观点素材，生成内容时可引用以增强差异化与真实感：\n" + strings.Join(lines, "\n")
}

var advisorCST = time.FixedZone("CST", 8*3600)

// advisorRecentSessionsBlock 对位 recentSessionsBlock：近 2 场已完成会诊（多取过滤 Mock 场），只报已采纳方向。
func (a *App) advisorRecentSessionsBlock(ctx context.Context, s *store.Session, st store.AdvisorStore) string {
	sessions, err := st.AdvisorRecentSessions(ctx, s.AccountID, 5)
	if err != nil {
		return ""
	}
	var lines []string
	for _, rs := range sessions {
		if rs.Session.Summary != nil && strings.HasPrefix(*rs.Session.Summary, "⚠") {
			continue
		}
		seed := "开放式议题"
		if rs.Session.TopicSeed != nil && strings.TrimSpace(*rs.Session.TopicSeed) != "" {
			seed = *rs.Session.TopicSeed
		}
		day := rs.Session.CreatedAt.In(advisorCST).Format("2006-01-02")
		line := "- " + day + " 议题「" + seed + "」："
		if len(rs.Adopted) == 0 {
			line += "当时没有任何提案被采纳"
		} else {
			var quoted []string
			for _, sg := range rs.Adopted {
				if rr := []rune(sg); len(rr) > 40 {
					sg = string(rr[:40])
				}
				quoted = append(quoted, "「"+sg+"」")
			}
			line += "已采纳 " + strings.Join(quoted, "；")
		}
		lines = append(lines, line)
		if len(lines) >= 2 {
			break
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "【近期会诊回顾】\n" + strings.Join(lines, "\n") + "\n请在此基础上推进：已被采纳的方向不要原样重复（可以深化或指出后续风险），当时无人被采纳说明那一轮的角度都没打动账号主，请换思路。"
}

// advisorPlatformBaselineBlock 对位 accountBaselineBlock 单平台版 + buildBaseline：
// 只累计 views>0 的真样本算率；该平台无播放量样本时如实注明率不可得，绝不用缺席当 0。
func advisorPlatformBaselineBlock(posts, records []store.AdvisorMetricRow, platform string) string {
	var rows []map[string]float64
	total := 0
	for _, row := range append(append([]store.AdvisorMetricRow{}, records...), posts...) {
		if row.Platform != platform {
			continue
		}
		total++
		m := parseMetricsMap(row.Metrics)
		if v, ok := m["views"]; ok && v > 0 {
			rows = append(rows, m)
		}
	}
	if total == 0 {
		return ""
	}
	head := "【账号真实数据基线】\n" + platformNameOf(platform) + "："
	if len(rows) == 0 {
		return head + fmt.Sprintf("近 %d 条（该平台公开页不提供播放量，率类指标不可得；点赞/评论/收藏/转发的绝对数是真实的）", total)
	}
	var vSum float64
	rate := func(key string) *float64 {
		var sum float64
		n := 0
		for _, m := range rows {
			if v, ok := m[key]; ok {
				sum += v / m["views"]
				n++
			}
		}
		if n == 0 {
			return nil
		}
		r := sum / float64(n)
		return &r
	}
	for _, m := range rows {
		vSum += m["views"]
	}
	avgViews := int64(math.Round(vSum / float64(len(rows))))
	parts := []string{fmt.Sprintf("近 %d 条", len(rows)), fmt.Sprintf("均播放 %d", avgViews)}
	var cSum float64
	cN := 0
	for _, m := range rows {
		if c, ok := m["completion"]; ok {
			cSum += c
			cN++
		}
	}
	if cN > 0 {
		parts = append(parts, "完播/完读 "+pctStr(cSum/float64(cN)))
	}
	if r := rate("likes"); r != nil {
		parts = append(parts, "点赞率 "+pctStr(*r))
	}
	if r := rate("comments"); r != nil {
		parts = append(parts, "评论率 "+pctStr(*r))
	}
	if r := rate("collects"); r != nil {
		parts = append(parts, "收藏率 "+pctStr(*r))
	}
	return head + strings.Join(parts, "，")
}

// ── 轮20-2：advisor 共享背景最后两块（风格指纹 / 账号长期记忆）──

type advisorFPItem struct {
	Tag   string
	Score float64
}

// advisorFingerprintBlock 对位 lib/style.ts fingerprintPromptBlock + readFingerprint/normalizeLayer。
func advisorFingerprintBlock(raw string) string {
	var parsed map[string][]json.RawMessage
	if json.Unmarshal([]byte(raw), &parsed) != nil {
		return ""
	}
	layer := func(key string) []advisorFPItem {
		var out []advisorFPItem
		for _, it := range parsed[key] {
			var s string
			if json.Unmarshal(it, &s) == nil {
				out = append(out, advisorFPItem{Tag: s, Score: 0.5})
				continue
			}
			var obj struct {
				Tag   string   `json:"tag"`
				Score *float64 `json:"score"`
			}
			if json.Unmarshal(it, &obj) == nil && obj.Tag != "" {
				sc := 0.5
				if obj.Score != nil {
					sc = *obj.Score
				}
				out = append(out, advisorFPItem{Tag: obj.Tag, Score: sc})
			}
		}
		return out
	}
	var lines []string
	if v := layer("voice"); len(v) > 0 {
		var tags []string
		for _, it := range v {
			tags = append(tags, fmt.Sprintf("%s(%d%%)", it.Tag, int64(math.Round(it.Score*100))))
		}
		lines = append(lines, "语气风格："+strings.Join(tags, "、"))
	}
	if v := layer("format"); len(v) > 0 {
		var tags []string
		for _, it := range v {
			tags = append(tags, fmt.Sprintf("%s(%d%%)", it.Tag, int64(math.Round(it.Score*100))))
		}
		lines = append(lines, "结构偏好："+strings.Join(tags, "、"))
	}
	if v := layer("topic"); len(v) > 0 {
		var tags []string
		for _, it := range v {
			tags = append(tags, it.Tag)
		}
		lines = append(lines, "擅长选题："+strings.Join(tags, "、"))
	}
	if len(lines) == 0 {
		return ""
	}
	return "【风格指纹】\n" + strings.Join(lines, "\n")
}

var advisorMemoryTypeNames = map[string]string{
	"persona": "人设记忆", "preference": "偏好记忆", "performance": "绩效记忆", "fact": "事实记忆",
}

// advisorRelativeAge 对位 lib/memory/core.ts relativeAge。
func advisorRelativeAge(updatedAt, now time.Time) string {
	days := int(now.Sub(updatedAt).Hours() / 24)
	switch {
	case days <= 0:
		return "今天"
	case days == 1:
		return "昨天"
	case days < 7:
		return fmt.Sprintf("%d天前", days)
	case days < 14:
		return "上周"
	case days < 35:
		return "上月"
	case days < 90:
		return fmt.Sprintf("%d个月前", int64(math.Round(float64(days)/30)))
	default:
		return "更早"
	}
}

// advisorMemoryBlock 对位 buildMemoryContext：有 query 且配了远端 embedder 时先语义召回
// （命中才用、threat 跳过），失败/无命中/未配一律回落置信召回（TS 同口径）；置信路径为
// active 过 threat → confidence×30天半衰（下限0.2）排序 → 取 12；memoryLine 格式 + 使用说明逐字。
// 无可用记忆时 TS 回空、convene 侧补「（暂无长期记忆）」，故此处空回空串由调用方补。
func (a *App) advisorMemoryBlock(ctx context.Context, s *store.Session, query string) string {
	if strings.TrimSpace(query) != "" {
		if e := embed.FromEnv(); !e.Mocked() {
			if vs, ok := a.Store.(store.MemoryVectorStore); ok {
				if qv, err := e.Embed(ctx, []string{query}); err == nil && len(qv) == 1 {
					if hits, herr := vs.MemorySemanticSearch(ctx, s.WorkspaceID, s.AccountID, qv[0], 12); herr == nil && len(hits) > 0 {
						var lines []string
						for _, h := range hits {
							if memoryThreat(h.Row.Content) {
								continue
							}
							lines = append(lines, advisorMemoryLine(h.Row, time.Now()))
						}
						if len(lines) > 0 {
							return advisorMemoryBlockFromLines(lines)
						}
					}
				}
			}
		}
	}
	ps, ok := a.Store.(store.PersonaReadStore)
	if !ok {
		return ""
	}
	mems, err := ps.PersonaMemories(ctx, s.WorkspaceID, s.AccountID)
	if err != nil {
		return ""
	}
	now := time.Now()
	type scored struct {
		m     store.PersonaMemoryRow
		score float64
	}
	var kept []scored
	for _, m := range mems {
		if !m.Active || memoryThreat(m.Content) {
			continue
		}
		ageDays := now.Sub(m.UpdatedAt).Hours() / 24
		if ageDays < 0 {
			ageDays = 0
		}
		factor := math.Pow(0.5, ageDays/30)
		if factor < 0.2 {
			factor = 0.2
		}
		kept = append(kept, scored{m, m.Confidence * factor})
	}
	sort.SliceStable(kept, func(i, j int) bool {
		if kept[i].score != kept[j].score {
			return kept[i].score > kept[j].score
		}
		return kept[i].m.HitCount > kept[j].m.HitCount
	})
	var lines []string
	for i, k := range kept {
		if i >= 12 {
			break
		}
		lines = append(lines, advisorMemoryLine(k.m, now))
	}
	if len(lines) == 0 {
		return ""
	}
	return advisorMemoryBlockFromLines(lines)
}

// advisorMemoryLine 对位 memoryLine：[类型名 · 相对时间（· 已重复验证N次）] 内容。
func advisorMemoryLine(m store.PersonaMemoryRow, now time.Time) string {
	name := advisorMemoryTypeNames[m.Type]
	if name == "" {
		name = m.Type
	}
	line := "[" + name + " · " + advisorRelativeAge(m.UpdatedAt, now)
	if m.HitCount > 1 {
		line += fmt.Sprintf(" · 已重复验证%d次", m.HitCount)
	}
	return line + "] " + m.Content
}

// advisorMemoryBlockFromLines 记忆行 → 完整块（头 + 使用说明逐字，对位 buildMemoryContext 尾段）。
func advisorMemoryBlockFromLines(lines []string) string {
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

func (a *App) conveneCore(w http.ResponseWriter, r *http.Request, s *store.Session, st store.AdvisorStore, seed string, draftID string) {
	ctx := r.Context()
	personas, err := ensureAdvisorPersonas(ctx, st, s.AccountID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	var panel []store.AdvisorPersonaRow
	for _, p := range personas {
		if p.Enabled {
			panel = append(panel, p)
		}
	}
	if len(panel) > maxEnabledPersonas {
		panel = panel[:maxEnabledPersonas]
	}
	if len(panel) == 0 {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "没有启用的人物，先在人物管理里启用至少 1 位"})
		return
	}
	draftMode := draftID != ""
	draftTitle := ""
	draftPlatform := ""
	draftBlock := ""
	if draftMode {
		ss, ok := a.Store.(store.StudioStore)
		rs, rok := a.Store.(store.StudioReadStore)
		if !ok || !rok {
			notMigrated(w, "studio store")
			return
		}
		draft, derr := ss.DraftByAccount(ctx, s.AccountID, draftID)
		if derr != nil || draft == nil {
			httpx.JSON(w, 400, map[string]any{"ok": false, "error": "草稿不存在或还没有正文——先生成一版初稿再开会诊"})
			return
		}
		versions, _ := rs.VersionsRecent(ctx, draftID, 1)
		content := ""
		if len(versions) > 0 {
			content = versions[0].Content
		}
		if strings.TrimSpace(content) == "" {
			httpx.JSON(w, 400, map[string]any{"ok": false, "error": "草稿不存在或还没有正文——先生成一版初稿再开会诊"})
			return
		}
		draftTitle = draft.Title
		draftPlatform = draft.Platform
		excerpt := content
		if rr := []rune(excerpt); len(rr) > 2000 {
			excerpt = string(rr[:2000])
		}
		draftBlock = "【待评草稿】《" + draftTitle + "》\n正文如下：\n" + excerpt
	}
	if !a.advisorChannelReady(r, s) {
		httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_configured", "error": "未配置模型渠道，会诊未发起（不假装出结论）；配置租户模型或平台渠道后重试"})
		return
	}
	// 人物专属数据块：只有对应席位在场才取数（P0-6 差异化下发）。
	needData, needCompetitor := false, false
	for _, p := range panel {
		if advisorDataPersonaKeys[p.Key] {
			needData = true
		}
		if advisorCompetitorPersonaKeys[p.Key] {
			needCompetitor = true
		}
	}
	dataBlock, competitorBlock := "", ""
	if needData {
		dataBlock = a.buildAdvisorDataBlock(ctx, s, st)
	}
	if needCompetitor {
		competitorBlock = a.buildAdvisorCompetitorBlock(ctx, s)
	}
	// 单平台基线块调用点（轮19-2）：草稿会诊时给数据席追加草稿目标平台的单平台基线行。
	if draftMode && needData && draftPlatform != "" {
		if posts, records, err := st.AdvisorHealthInputs(ctx, s.AccountID); err == nil {
			if b := advisorPlatformBaselineBlock(posts, records, draftPlatform); b != "" {
				if dataBlock != "" {
					dataBlock += "\n" + b
				} else {
					dataBlock = b
				}
			}
		}
	}
	roleContextFor := func(key string) string {
		if advisorDataPersonaKeys[key] {
			return dataBlock
		}
		if advisorCompetitorPersonaKeys[key] {
			return competitorBlock
		}
		return ""
	}
	// 共享背景：人设卡原文 + 草稿块
	shared := "【会诊背景】以下是本账号的人设与长期记忆，所有人物共享同一份背景，但彼此看不到对方发言。"
	fingerprint := ""
	if ps, ok := a.Store.(store.PersonaReadStore); ok {
		if raw, fp, err := ps.AccountPersonaRaw(ctx, s.AccountID); err == nil {
			if strings.TrimSpace(raw) != "" && raw != "{}" {
				shared += "\n人设卡：" + raw
			}
			fingerprint = fp
		}
	}
	if fb := advisorFingerprintBlock(fingerprint); fb != "" {
		shared += "\n" + fb
	}
	if mb := a.advisorMaterialBlock(ctx, s); mb != "" {
		shared += "\n" + mb
	}
	if rb := a.advisorRecentSessionsBlock(ctx, s, st); rb != "" {
		shared += "\n" + rb
	}
	memQuery := seed
	if memQuery == "" {
		memQuery = draftTitle
	}
	if meb := a.advisorMemoryBlock(ctx, s, memQuery); meb != "" {
		shared += "\n" + meb
	} else {
		shared += "\n（暂无长期记忆）"
	}
	if draftBlock != "" {
		shared += "\n" + draftBlock
	}
	type result struct {
		persona    store.AdvisorPersonaRow
		suggestion string
		rationale  string
		mocked     bool
	}
	results := make([]result, len(panel))
	var wg sync.WaitGroup
	for i, p := range panel {
		wg.Add(1)
		go func(i int, p store.AdvisorPersonaRow) {
			defer wg.Done()
			roleLabel := "专业顾问"
			note := "注意：请从你的专业维度给出结构化判断，紧扣你的关注点。"
			if p.Role == "audience" {
				roleLabel = "典型受众/粉丝画像"
				note = "注意：你是被模拟的粉丝画像，只能表达「我作为这类观众预计会怎么反应」，不能代表真实用户调研。"
			}
			sys := "你正在参加一次内容账号的选题智囊团会诊。你扮演的人物视角是「" + p.Name + "」（" + roleLabel + "）。\n你的立场：" + p.Stance + "\n你打量选题时最在意：" + strings.Join(p.Focus, "、")
			if g := growthBlock(p); g != "" {
				sys += "\n" + g
			}
			sys += "\n" + note
			var usr string
			if rc := roleContextFor(p.Key); rc != "" {
				usr = shared + "\n" + rc + "\n"
			} else {
				usr = shared + "\n"
			}
			if draftMode {
				usr += "【本次议题】评这篇已写好的草稿"
				if seed != "" {
					usr += "（补充要求：" + seed + "）"
				}
				usr += "——不是想新选题，是让它更好。\n请只以「" + p.Name + "」这一个人物视角，针对上面的草稿正文给出 1 条最该改的修改意见（具体到改哪里、怎么改），不要重写全文。"
			} else {
				if seed != "" {
					usr += "【本次议题】" + seed
				} else {
					usr += "【本次议题】开放式——帮这个账号想选题方向。"
				}
				usr += "\n请只以「" + p.Name + "」这一个人物视角，给出 1 条你最想推荐的选题方向和理由。"
			}
			if roleContextFor(p.Key) != "" {
				usr += "\n你手上有上方的真实数据，请让你的建议明确建立在这些数据之上，不要空谈。"
			}
			if draftMode {
				usr += "\n严格输出 JSON：{\"suggestion\":\"一句话修改意见（指明改动位置与改法）\",\"rationale\":\"为什么这么改（结合你的立场与关注点）\"}"
			} else {
				usr += "\n严格输出 JSON：{\"suggestion\":\"一句话选题方向（具体可执行）\",\"rationale\":\"你之所以这么建议的理由（结合你的立场与关注点）\"}"
			}
			text, mocked, ready := a.advisorComplete(r, s, sys, usr)
			sug, rat, pok := "", "", false
			if ready {
				sug, rat, pok = parseOpinionDraft(text)
			}
			if !pok {
				// 一路失败降级：兜底意见 + mocked 标（同 TS catch 口径）
				if draftMode {
					sug = "（" + p.Name + "本次发言未能生成，已按其立场给出兜底意见）请按其关注点再过一遍这篇草稿。"
				} else {
					sug = "（" + p.Name + "本次发言未能生成，已按其立场给出兜底方向）围绕账号强项做一条更具体的选题。"
				}
				rat = p.Stance
				mocked = true
			}
			results[i] = result{persona: p, suggestion: sug, rationale: rat, mocked: mocked}
		}(i, p)
	}
	wg.Wait()

	audienceCount, expertCount, anyMocked := 0, 0, false
	opinions := make([]store.AdvisorOpinionFull, 0, len(results))
	for _, res := range results {
		if res.persona.Role == "audience" {
			audienceCount++
		} else {
			expertCount++
		}
		if res.mocked {
			anyMocked = true
		}
		rat := res.rationale
		opinions = append(opinions, store.AdvisorOpinionFull{
			PersonaKey: res.persona.Key, PersonaName: res.persona.Name, PersonaRole: res.persona.Role,
			Stance: res.persona.Stance, Suggestion: res.suggestion, Rationale: &rat,
		})
	}
	mockNote := ""
	if anyMocked {
		mockNote = "⚠ 本次部分人物为演示内容（AI 未接入或未能生成结构化结果），请勿当作真实会诊结论。 "
	}
	summary := ""
	trigger := "manual"
	if draftMode {
		trigger = "draft_review"
		summary = fmt.Sprintf("%s%d 位人物读完草稿《%s》并各提了 1 条修改意见：受众侧 %d 席说读感，专家侧 %d 席挑毛病。采纳的意见可一键改进正文（在创作工坊生成新版本）。", mockNote, len(results), draftTitle, audienceCount, expertCount)
	} else {
		rejected, accepted, published, _ := st.AdvisorTriggerInputs(ctx, s.AccountID)
		total := rejected + accepted
		switch {
		case total >= 5 && float64(accepted)/float64(total) < 0.15:
			trigger = "repeated_reject"
		case published == 0:
			trigger = "cold_start"
		}
		summary = fmt.Sprintf("%s%d 位人物完成并行会诊：受众侧 %d 席给出第一反应，专家侧 %d 席多维把关。逐条采纳或否决——结果会写入记忆、更新人物权重与经验，人物在下次会诊中据此成长。", mockNote, len(results), audienceCount, expertCount)
	}
	var seedPtr, draftPtr *string
	if seed != "" {
		seedPtr = &seed
	}
	if draftMode {
		draftPtr = &draftID
	}
	sessionID, err := st.AdvisorSessionCreate(ctx, s.AccountID, trigger, seedPtr, draftPtr, summary, opinions)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "sessionId": sessionID, "trigger": trigger, "opinions": len(opinions), "anyMocked": anyMocked})
}

func (a *App) advisorConvene(w http.ResponseWriter, r *http.Request, _ map[string]string) {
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
	st, ok := a.advisorStore(w)
	if !ok {
		return
	}
	var body struct {
		Seed string `json:"seed"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	a.conveneCore(w, r, s, st, strings.TrimSpace(body.Seed), "")
}

func (a *App) advisorConveneDraft(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	if !demoGuard(w, s) {
		return
	}
	st, ok := a.advisorStore(w)
	if !ok {
		return
	}
	var body struct {
		DraftID string `json:"draftId"`
		Seed    string `json:"seed"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if strings.TrimSpace(body.DraftID) == "" {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "草稿不存在或还没有正文——先生成一版初稿再开会诊"})
		return
	}
	a.conveneCore(w, r, s, st, strings.TrimSpace(body.Seed), body.DraftID)
}

func (a *App) advisorVerdict(w http.ResponseWriter, r *http.Request, _ map[string]string) {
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
	st, ok := a.advisorStore(w)
	if !ok {
		return
	}
	var body struct {
		OpinionID string `json:"opinionId"`
		Adopted   bool   `json:"adopted"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ctx := r.Context()
	opinion, draftRef, err := st.AdvisorOpinionLookup(ctx, s.AccountID, body.OpinionID)
	if err != nil || opinion == nil {
		httpx.JSON(w, 404, map[string]any{"ok": false, "error": "意见不存在"})
		return
	}
	adopted := body.Adopted
	prev := opinion.Adopted
	if prev != nil && *prev == adopted {
		httpx.JSON(w, 200, map[string]any{"ok": true, "adopted": adopted})
		return
	}
	if err := st.AdvisorOpinionSetAdopted(ctx, opinion.ID, adopted); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	isDraftAdvice := draftRef != nil && *draftRef != ""
	// 人物自学习：计数回滚旧判 → 新判 → 权重 → 经验笔记（留最近 20 条）
	if personas, err := st.AdvisorPersonas(ctx, s.AccountID); err == nil {
		for _, p := range personas {
			if p.Key != opinion.PersonaKey {
				continue
			}
			ac, rc := p.AdoptedCount, p.RejectedCount
			if prev != nil && *prev {
				ac = max(0, ac-1)
			}
			if prev != nil && !*prev {
				rc = max(0, rc-1)
			}
			if adopted {
				ac++
			} else {
				rc++
			}
			notes := parseLearnedNotes(p.LearnedNotes)
			verdict := "rejected"
			if adopted {
				verdict = "adopted"
			}
			text := opinion.Suggestion
			if rr := []rune(text); len(rr) > 80 {
				text = string(rr[:80])
			}
			notes = append(notes, learnedNote{Verdict: verdict, Text: text, At: time.Now().Format(time.RFC3339)})
			if len(notes) > 20 {
				notes = notes[len(notes)-20:]
			}
			notesJSON, _ := json.Marshal(notes)
			_, _ = st.AdvisorPersonaLearning(ctx, s.AccountID, p.Key, ac, rc, advisorWeight(ac, rc, p.Key, dataDeltaFromNotes(notes)), string(notesJSON))
			break
		}
	}
	// 记忆学习（双向）：走既有 writeMemory 口径
	kind := "选题方向"
	if isDraftAdvice {
		kind = "改稿意见"
	}
	if adopted {
		a.writeMemoryWithEmbed(ctx, s.WorkspaceID, s.AccountID, "preference", fmt.Sprintf("智囊团中「%s」的%s被采纳：%s", opinion.PersonaName, kind, opinion.Suggestion), 0.5)
		a.writeMemoryWithEmbed(ctx, s.WorkspaceID, s.AccountID, "fact", fmt.Sprintf("人物「%s」的建议历史上被采纳过", opinion.PersonaName), 0.4)
	} else {
		a.writeMemoryWithEmbed(ctx, s.WorkspaceID, s.AccountID, "preference", fmt.Sprintf("智囊团中「%s」的%s被否决：%s", opinion.PersonaName, kind, opinion.Suggestion), 0.4)
	}
	// 采纳闭环：转选题（草稿意见不进选题池）。轮17 A3：先走精排（fineScoreGo，同一套
	// 六维口径与账号上下文）；无渠道/精排不可用才退 TS 兜底（占位 75 + mocked + 明说）。
	topicNote := ""
	if !isDraftAdvice {
		title := opinion.Suggestion
		if rr := []rune(title); len(rr) > 60 {
			title = string(rr[:60])
		}
		rationale := ""
		if opinion.Rationale != nil {
			rationale = *opinion.Rationale
		}
		proposalTopic := func() {
			scored, ready := a.fineScoreGo(r, s, fineCandidate{Title: title, SourceType: "advisor", SourceRef: &opinion.ID})
			if !ready {
				full := strings.TrimSpace(rationale + "\n\n（本条为智囊团提案，精排评分未能生成，分数仅为占位，排序参考性低）")
				_, _ = st.AdvisorTopicUpsert(ctx, s.AccountID, opinion.ID, title, opinion.Suggestion, full, "{}", 75, true, false)
				topicNote = "已转选题（精排无渠道，占位 75 分如实标）"
				return
			}
			parts := []string{}
			if strings.TrimSpace(rationale) != "" {
				parts = append(parts, strings.TrimSpace(rationale))
			}
			if strings.TrimSpace(scored.Rationale) != "" {
				parts = append(parts, strings.TrimSpace(scored.Rationale))
			}
			scoresJSON, _ := json.Marshal(scored.Scores)
			_, _ = st.AdvisorTopicUpsert(ctx, s.AccountID, opinion.ID, title, scored.Angle, strings.Join(parts, "\n\n"), string(scoresJSON), int(scored.TotalScore), scored.Mocked, scored.Degraded)
			topicNote = fmt.Sprintf("已转选题（精排 %d 分，六维已落库）", int(scored.TotalScore))
		}
		switch {
		case adopted && prev == nil:
			proposalTopic()
		case !adopted && prev != nil && *prev:
			reason := "智囊团提案被改判否决"
			_, _ = st.AdvisorTopicSetState(ctx, s.AccountID, opinion.ID, "rejected", &reason)
			topicNote = "选题已同步改判否决"
		case adopted && prev != nil && !*prev:
			n, _ := st.AdvisorTopicSetState(ctx, s.AccountID, opinion.ID, "accepted", nil)
			if n == 0 {
				proposalTopic()
			} else {
				topicNote = "选题已恢复采纳"
			}
		}
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "adopted": adopted, "topicNote": topicNote})
}

func (a *App) advisorPersonaUpsert(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "persona.edit") {
		return
	}
	if !demoGuard(w, s) {
		return
	}
	st, ok := a.advisorStore(w)
	if !ok {
		return
	}
	var body struct {
		ID     string   `json:"id"`
		Name   string   `json:"name"`
		Role   string   `json:"role"`
		Emoji  string   `json:"emoji"`
		Stance string   `json:"stance"`
		Focus  []string `json:"focus"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	name := strings.TrimSpace(body.Name)
	stance := strings.TrimSpace(body.Stance)
	emoji := strings.TrimSpace(body.Emoji)
	if emoji == "" {
		emoji = "🧑"
	}
	focus := []string{}
	for _, f := range body.Focus {
		if f = strings.TrimSpace(f); f != "" {
			focus = append(focus, f)
		}
	}
	if len(focus) > 6 {
		focus = focus[:6]
	}
	if name == "" || stance == "" {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "名字与立场必填"})
		return
	}
	if body.Role != "audience" && body.Role != "expert" {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "角色不合法"})
		return
	}
	ctx := r.Context()
	focusB, _ := json.Marshal(focus)
	if body.ID != "" {
		done, err := st.AdvisorPersonaUpdateFields(ctx, s.AccountID, body.ID, name, body.Role, emoji, stance, string(focusB))
		if err != nil || !done {
			httpx.JSON(w, 404, map[string]any{"ok": false, "error": "人物不存在"})
			return
		}
		httpx.JSON(w, 200, map[string]any{"ok": true})
		return
	}
	personas, err := ensureAdvisorPersonas(ctx, st, s.AccountID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	enabled := 0
	for _, p := range personas {
		if p.Enabled {
			enabled++
		}
	}
	if enabled >= maxEnabledPersonas {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": fmt.Sprintf("启用人物已达上限 %d 席，请先停用部分人物", maxEnabledPersonas)})
		return
	}
	id, err := st.AdvisorPersonaCreate(ctx, s.AccountID, store.AdvisorPersonaRow{
		Key: fmt.Sprintf("custom_%x", time.Now().UnixNano()), Name: name, Role: body.Role, Emoji: emoji,
		Stance: stance, Focus: focus, Source: "custom", Enabled: true, Weight: 1,
	})
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "id": id})
}

func (a *App) advisorPersonaToggle(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "persona.edit") {
		return
	}
	if !demoGuard(w, s) {
		return
	}
	st, ok := a.advisorStore(w)
	if !ok {
		return
	}
	var body struct {
		ID      string `json:"id"`
		Enabled bool   `json:"enabled"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ctx := r.Context()
	personas, _ := ensureAdvisorPersonas(ctx, st, s.AccountID)
	enabled := 0
	for _, p := range personas {
		if p.Enabled {
			enabled++
		}
	}
	if body.Enabled && enabled >= maxEnabledPersonas {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": fmt.Sprintf("启用人物已达上限 %d 席", maxEnabledPersonas)})
		return
	}
	if !body.Enabled && enabled <= 3 {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "至少保留 3 位启用人物，会诊才有多样性"})
		return
	}
	done, err := st.AdvisorPersonaSetEnabled(ctx, s.AccountID, body.ID, body.Enabled)
	if err != nil || !done {
		httpx.JSON(w, 404, map[string]any{"ok": false, "error": "人物不存在"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) advisorPersonaDelete(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "persona.edit") {
		return
	}
	if !demoGuard(w, s) {
		return
	}
	st, ok := a.advisorStore(w)
	if !ok {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ctx := r.Context()
	personas, _ := ensureAdvisorPersonas(ctx, st, s.AccountID)
	for _, p := range personas {
		if p.ID != body.ID {
			continue
		}
		if p.Source == "builtin" {
			// 内置人物降级为停用（模板可随时重新启用）
			_, _ = st.AdvisorPersonaSetEnabled(ctx, s.AccountID, p.ID, false)
			httpx.JSON(w, 200, map[string]any{"ok": true, "downgraded": true})
			return
		}
		_, _ = st.AdvisorPersonaDelete(ctx, s.AccountID, p.ID)
		httpx.JSON(w, 200, map[string]any{"ok": true, "downgraded": false})
		return
	}
	httpx.JSON(w, 404, map[string]any{"ok": false, "error": "人物不存在"})
}

// advisorRevise 对位 actReviseByAdvice（轮17 A3）：只吃 adopted 意见，定向改一版落新版本。
// 无渠道如实闸门（不假装改稿）；原版本一条不动。
func (a *App) advisorRevise(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	if !demoGuard(w, s) {
		return
	}
	var body struct {
		DraftID string `json:"draftId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ctx := r.Context()
	ss, ok := a.Store.(store.StudioStore)
	if !ok {
		notMigrated(w, "studio store")
		return
	}
	draft, _ := ss.DraftByAccount(ctx, s.AccountID, strings.TrimSpace(body.DraftID))
	if draft == nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "未找到草稿"})
		return
	}
	rs, rok := a.Store.(store.StudioReadStore)
	if !rok {
		notMigrated(w, "studio read store")
		return
	}
	versions, _ := rs.VersionsRecent(ctx, draft.ID, 1)
	if len(versions) == 0 || strings.TrimSpace(versions[0].Content) == "" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "这篇草稿还没有正文"})
		return
	}
	source := versions[0]
	st, ok := a.Store.(store.AdvisorStore)
	if !ok {
		notMigrated(w, "advisor store")
		return
	}
	opinions, _ := st.AdvisorAdoptedForDraft(ctx, s.AccountID, draft.ID, 12)
	if len(opinions) == 0 {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "还没有采纳任何会诊意见——先在智囊团里逐条采纳，再回来改稿"})
		return
	}
	var advice strings.Builder
	for i, o := range opinions {
		advice.WriteString(fmt.Sprintf("%d. 【%s】%s", i+1, o.PersonaName, o.Suggestion))
		if o.Rationale != nil && strings.TrimSpace(*o.Rationale) != "" {
			advice.WriteString("（理由：" + strings.TrimSpace(*o.Rationale) + "）")
		}
		advice.WriteString("\n")
	}
	personaText, _ := a.finePersonaContext(r, s)
	sysParts := []string{"你是一位内容编辑，正在按智囊团会诊结论定向修改一篇稿件。只输出修改后的完整正文，不要解释。"}
	if personaText != "" {
		sysParts = append(sysParts, "【账号人设】\n"+personaText)
	}
	sysParts = append(sysParts, "【必须落实的修改意见（均已被采纳）】\n"+advice.String(),
		"要求：保留原文结构、事实与人设语气，只针对上述意见做定向修改；不要新增未经核实的数据或案例。")
	text, mocked, ready := a.personaLLMComplete(r, s, "generation", strings.Join(sysParts, "\n\n"), source.Content, 0.6)
	if !ready {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "未配置模型渠道，改稿未执行（正文未改动，不假装改稿）"})
		return
	}
	revised := strings.TrimSpace(text)
	if revised == "" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "AI 未返回内容，请重试"})
		return
	}
	seq := source.Seq + 1
	diff := fmt.Sprintf("按智囊团会诊采纳的 %d 条意见定向修改（第%d版）", len(opinions), seq)
	if err := ss.VersionCreate(ctx, draft.ID, seq, "ai", revised, diff); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "seq": seq, "applied": len(opinions), "mocked": mocked,
		"note": "已落新版本，原版本保留可回退；只落实已采纳意见，未采纳的不动正文"})
}
