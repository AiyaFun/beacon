package api

// 批1 topics/data/ingest/extension/parser 的 LLM 面（见 studio_llm.go 统一口径）。

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// topicsLLM generate/replenish：装载热榜+已有选题上下文 → LLM 结构化生成 → 落 TopicIdea。
// 单条 rescore 已独立为 topicsRescore（fine_score.go，六维落库，不再走本批量口径）。
func (a *App) topicsLLM(w http.ResponseWriter, r *http.Request, mode string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "topic.manage") {
		return
	}
	ad, ok := a.Store.(store.AgentData)
	if !ok {
		notMigrated(w, "topics store")
		return
	}
	var reqBody struct {
		Mix *struct {
			ShortPost   int `json:"shortPost"`
			LongArticle int `json:"longArticle"`
			Video       int `json:"video"`
		} `json:"mix"`
	}
	_ = json.NewDecoder(r.Body).Decode(&reqBody)
	hot, _ := ad.ListAgentHot(r.Context(), 20)
	existing, _ := ad.ListAgentTopics(r.Context(), s.AccountID, "", 20)
	libItems, _, _ := ad.SearchAgentLibrary(r.Context(), s.WorkspaceID, s.AccountID, "", 12)
	rivals, _ := ad.ListAgentCompetitors(r.Context(), s.WorkspaceID)
	materials, _ := ad.ListAgentMaterials(r.Context(), s.AccountID)
	memories, _ := ad.ListPersonaMemories(r.Context(), s.WorkspaceID, s.AccountID)
	// 完整粗排（轮23-2，含轮22-1 fit）：heat 批内归一×0.30 + fit×0.40 + 饱和倒U×0.15 + 时效×0.15 + 平台亲和 0.08。
	personaSummary := ""
	if ps, ok := a.Store.(store.PersonaReadStore); ok {
		if raw, _, err := ps.AccountPersonaRaw(r.Context(), s.AccountID); err == nil {
			card := parsePersonaCard(raw)
			personaSummary = strings.TrimSpace(card.Identity + " / " + card.Niche + " / " + card.Audience)
			titles := make([]string, len(hot))
			rawHeat := make([]float64, len(hot))
			for i, hh := range hot {
				titles[i] = hh.Title
				rawHeat[i] = hh.Heat
			}
			heat := normalizeHeat(rawHeat)
			var clusterCounts map[string]int
			if cs, ok := a.Store.(store.CoarseDataStore); ok {
				clusterCounts, _ = cs.HotClusterCounts(r.Context())
			}
			cands := make([]coarseCandidate, len(hot))
			for i, hh := range hot {
				var fs *time.Time
				if !hh.FirstSeenAt.IsZero() {
					t := hh.FirstSeenAt
					fs = &t
				}
				sc := 1
				if hh.ClusterID != "" && clusterCounts != nil && clusterCounts[hh.ClusterID] > 0 {
					sc = clusterCounts[hh.ClusterID]
				}
				hours := 0.0
				if !hh.FirstSeenAt.IsZero() && !hh.LastSeenAt.IsZero() {
					hours = hh.LastSeenAt.Sub(hh.FirstSeenAt).Hours()
				}
				cands[i] = coarseCandidate{Title: hh.Title, Heat: heat[i], SourceType: hh.Source, Lifecycle: hh.Lifecycle, FirstSeenAt: fs, Platform: hh.Source, Demand: demandProxy(hours, sc)}
			}
			order := coarseRankCandidates(cands, card, a.coarseSaturation(r.Context(), titles, card), a.semanticPersonaFit(r.Context(), titles, card), time.Now())
			ordered := make([]store.AgentHotRow, len(hot))
			for i, oi := range order {
				ordered[i] = hot[oi]
			}
			hot = ordered
		}
	}
	var hb, eb, multiBuf strings.Builder
	for _, h := range hot {
		hb.WriteString("- [" + h.Source + "|" + h.Lifecycle + "] " + h.Title + "\n")
	}
	for _, t := range existing {
		eb.WriteString("- " + t.Title + "（" + t.State + "）\n")
	}
	if len(libItems) > 0 {
		multiBuf.WriteString("\n灵感剪藏与评论区提问：\n")
		for _, it := range libItems {
			multiBuf.WriteString("- [" + it.Source + "] " + it.Title + "\n")
		}
	}
	if len(rivals) > 0 {
		multiBuf.WriteString("\n关注的对标账号：\n")
		for i, rv := range rivals {
			if i >= 6 {
				break
			}
			multiBuf.WriteString("- " + rv.Platform + " " + rv.Name + "\n")
		}
	}
	if len(materials) > 0 {
		multiBuf.WriteString("\n创作者真实经历素材：\n")
		for i, m := range materials {
			if i >= 5 {
				break
			}
			multiBuf.WriteString("- [" + m.Type + "] " + truncRunes(m.Content, 80) + "\n")
		}
	}
	if len(memories) > 0 {
		multiBuf.WriteString("\n账号历史复盘与偏好记忆：\n")
		for i, mem := range memories {
			if i >= 5 {
				break
			}
			if !memoryThreat(mem.Content) {
				multiBuf.WriteString("- " + truncRunes(mem.Content, 80) + "\n")
			}
		}
	}
	instruction := map[string]string{
		"generate":  "综合全网热榜、灵感/评论区提问、账号人设与个人经历素材，生成 6 条高差异化新选题，不要与已有重复。",
		"replenish": "为账号补充 4 条常青储备选题（queue=evergreen，sourceType=evergreen，何时做都行）。",
	}[mode]
	if mode == "generate" && reqBody.Mix != nil {
		total := reqBody.Mix.ShortPost + reqBody.Mix.LongArticle + reqBody.Mix.Video
		if total > 0 && total <= 12 {
			instruction += "\n本次体裁配比要求："
			if reqBody.Mix.ShortPost > 0 {
				instruction += "短帖 " + strings.TrimSpace(string(rune('0'+min(reqBody.Mix.ShortPost, 9)))) + " 条、"
			}
			if reqBody.Mix.LongArticle > 0 {
				instruction += "长文 " + strings.TrimSpace(string(rune('0'+min(reqBody.Mix.LongArticle, 9)))) + " 条、"
			}
			if reqBody.Mix.Video > 0 {
				instruction += "视频脚本 " + strings.TrimSpace(string(rune('0'+min(reqBody.Mix.Video, 9)))) + " 条。"
			}
		}
	}
	raw, ok2 := a.llmCall(w, r, s, "scoring",
		"你是资深新媒体选题总编。严格只输出 JSON：{\"topics\":[{\"title\":\"选题标题\",\"angle\":\"差异化切入角\",\"angleShape\":\"definition|comparison|list|process|judgment\",\"rationale\":\"为什么值得现在做（1-2句）\",\"evidence\":\"来源依据\",\"windowHint\":\"抢跑窗口提示（如还在涨/峰值窗口/常青）\",\"sourceType\":\"hot|competitor|comment|inspiration|gap|evergreen\",\"queue\":\"today|week|evergreen\",\"blueSea\":0.75,\"scores\":{\"traffic\":80,\"personaFit\":85,\"differentiation\":78,\"monetization\":70,\"compliance\":90,\"cost\":75}}]}。严禁编造热榜里没有的事实数据。",
		"账号定位："+personaSummary+"\n"+instruction+"\n\n热榜（已按热度×人设×蓝海粗排）：\n"+hb.String()+multiBuf.String()+"\n已有选题（请避重）：\n"+eb.String(), 0.55, true)
	if !ok2 {
		return
	}
	parsed := parseLLMJSON(raw)
	if parsed == nil {
		studioFail(w, "选题生成结果解析失败，请重试")
		return
	}
	arr, _ := parsed["topics"].([]any)
	var rows []store.AgentTopicRow
	for _, it := range arr {
		m, _ := it.(map[string]any)
		title, _ := m["title"].(string)
		if strings.TrimSpace(title) == "" {
			continue
		}
		angle, _ := m["angle"].(string)
		rationale, _ := m["rationale"].(string)
		evidence, _ := m["evidence"].(string)
		windowHint, _ := m["windowHint"].(string)
		sourceType, _ := m["sourceType"].(string)
		queue, _ := m["queue"].(string)
		shapeStr, _ := m["angleShape"].(string)
		if mode == "replenish" {
			queue = "evergreen"
			sourceType = "evergreen"
		}
		if queue != "today" && queue != "week" && queue != "evergreen" {
			queue = "today"
		}
		if sourceType == "" {
			sourceType = "hot"
		}
		scoresMap := map[string]float64{
			"traffic": 65, "personaFit": 65, "differentiation": 60,
			"monetization": 55, "compliance": 80, "cost": 60,
		}
		if sm, ok := m["scores"].(map[string]any); ok {
			for k := range scoresMap {
				if v, ok := sm[k].(float64); ok && v >= 0 && v <= 100 {
					scoresMap[k] = v
				}
			}
		}
		totalScore := scoresMap["traffic"]*0.25 + scoresMap["personaFit"]*0.25 + scoresMap["differentiation"]*0.20 +
			scoresMap["monetization"]*0.15 + scoresMap["compliance"]*0.10 + scoresMap["cost"]*0.05
		if ts, ok := m["totalScore"].(float64); ok && ts > 0 && m["scores"] == nil {
			totalScore = ts
		}
		scoresJSON, _ := json.Marshal(scoresMap)
		var blueSeaPtr *float64
		if bs, ok := m["blueSea"].(float64); ok && bs >= 0 && bs <= 1 {
			v := bs
			blueSeaPtr = &v
		}
		normShape := ""
		if ns := normalizeAngleShape(shapeStr); ns != nil {
			normShape = *ns
		}
		rows = append(rows, store.AgentTopicRow{
			Title:      strings.TrimSpace(title),
			Angle:      strings.TrimSpace(angle),
			TotalScore: float64(int(totalScore + 0.5)),
			State:      "recommended",
			Rationale:  strings.TrimSpace(rationale),
			Scores:     string(scoresJSON),
			SourceType: sourceType,
			Queue:      queue,
			Evidence:   strings.TrimSpace(evidence),
			WindowHint: strings.TrimSpace(windowHint),
			AngleShape: normShape,
			BlueSea:    blueSeaPtr,
		})
	}
	if len(rows) == 0 {
		studioFail(w, "模型没生成可用选题，请重试")
		return
	}
	created, err := ad.CreateAgentTopics(r.Context(), s.AccountID, rows)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "mode": mode, "created": len(created), "topics": created, "persisted": true})
}

// dataReview 单篇复盘：装载发布记录指标 → LLM 结构化复盘。
func (a *App) dataReview(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.view") {
		return
	}
	var b struct {
		RecordID string `json:"recordId"`
		ID       string `json:"id"`
		Text     string `json:"text"`
	}
	_ = json.NewDecoder(r.Body).Decode(&b)
	ctxText := b.Text
	if ws, ok2 := a.Store.(store.WebAppStore); ok2 {
		id := firstNonEmpty(b.RecordID, b.ID)
		if id != "" {
			if rec, _ := ws.DataGetRecord(r.Context(), s.AccountID, id); rec != nil {
				ctxText = "平台：" + rec.Platform + "\n指标：" + rec.Metrics
			}
		}
	}
	if strings.TrimSpace(ctxText) == "" {
		studioFail(w, "缺少要复盘的作品数据")
		return
	}
	raw, ok3 := a.llmCall(w, r, s, "generation",
		"你是内容复盘官。只输出 JSON：{\"summary\":\"\",\"strengths\":[\"\"],\"weaknesses\":[\"\"],\"nextActions\":[\"\"]}，结论必须扣指标、不编造数据。",
		ctxText, 0.4, true)
	if !ok3 {
		return
	}
	parsed := parseLLMJSON(raw)
	if parsed == nil {
		studioFail(w, "复盘结果解析失败，请重试")
		return
	}
	if id := firstNonEmpty(b.RecordID, b.ID); id != "" {
		if jc, ok4 := a.jobStore(); ok4 {
			if rawBytes, merr := json.Marshal(parsed); merr == nil {
				_ = jc.CreateReview(r.Context(), s.AccountID, "article", id, "", string(rawBytes), false)
			}
		}
	}
	parsed["ok"] = true
	httpx.JSON(w, 200, parsed)
}

// ingestLLM analyze/assistant/questions：插件采集令牌鉴权后走 LLM（无渠道 501，见 llmCall 的 session 版替代）。
func (a *App) ingestLLM(w http.ResponseWriter, r *http.Request, kind string) {
	au, ok := a.requireIngest(w, r)
	if !ok {
		return
	}
	if kind == "analyze" {
		// 插件一键拆解：cover/text 档走 video_analyze.go 的 analyzeVideoGo（轮18 对位 ingest/analyze）。
		a.ingestVideoAnalyze(w, r, au)
		return
	}
	var raw map[string]any
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		httpx.CORS(w)
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	text := firstNonEmpty(strOf(raw["content"]), strOf(raw["text"]), strOf(raw["url"]), strOf(raw["title"]))
	if strings.TrimSpace(text) == "" {
		httpx.CORS(w)
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "缺少内容"})
		return
	}
	// 采集令牌无 web 会话：用工作区伪会话走网关选路（租户渠道按 workspace 所属租户在 store 侧解析不到时回 501）。
	sess := &store.Session{TenantID: au.Workspace.TenantID, WorkspaceID: au.Workspace.ID, AccountID: "", Role: "owner"}
	var system string
	switch kind {
	case "analyze":
		system = "你是资讯分析员。只输出 JSON：{\"summary\":\"\",\"points\":[\"\"],\"tags\":[\"\"]}。"
	case "assistant":
		system = "你是采集助手。针对用户给的内容回答问题，简洁、扣原文、不编造。只输出正文。"
	case "questions":
		system = "你是提问策划。只输出 JSON：{\"questions\":[\"\"]}，给 5 个值得追问的问题。"
	}
	out, ok2 := a.llmCall(w, r, sess, "generation", system, truncRunes(text, 6000), 0.5, kind != "assistant")
	httpx.CORS(w)
	if !ok2 {
		return
	}
	if kind == "assistant" {
		httpx.JSON(w, 200, map[string]any{"ok": true, "answer": out})
		return
	}
	parsed := parseLLMJSON(out)
	if parsed == nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "模型结果解析失败，请重试"})
		return
	}
	parsed["ok"] = true
	httpx.JSON(w, 200, parsed)
}

// clipSummarize extension 带正文 clip（clipCaptured 插件面，轮23-3 升级）：走 clip 同口径摘要→ClipUpsert 全字段落库
// （content/summary/points/analysis/source=clip，同 URL 更新不堆重复）；LLM 失败正文照存、摘要留空 degraded 如实。
func (a *App) clipSummarize(w http.ResponseWriter, r *http.Request, au *store.IngestAuth, title, content, url, author, platform, note string) {
	sess := &store.Session{TenantID: au.Workspace.TenantID, WorkspaceID: au.Workspace.ID, Role: "owner"}
	text := strings.TrimSpace(content)
	if rr := []rune(text); len(rr) > clipMaxStoreChars {
		text = string(rr[:clipMaxStoreChars])
	}
	art := extractedArticle{Title: title, Author: author, Text: text, Chars: len([]rune(text))}
	summary, points, analysis, degraded := "", []string{}, "", true
	if out, mocked, ready := a.clipCompleteMode(r, sess, art, "note", "", ""); ready {
		var parsed struct {
			Summary  string   `json:"summary"`
			Points   []string `json:"points"`
			Takeaway string   `json:"takeaway"`
		}
		if json.Unmarshal([]byte(extractJSONObj(out)), &parsed) == nil && (parsed.Summary != "" || len(parsed.Points) > 0) {
			summary = truncRunes(parsed.Summary, 300)
			for _, p := range parsed.Points {
				if strings.TrimSpace(p) != "" && len(points) < 5 {
					points = append(points, truncRunes(p, 60))
				}
			}
			analysis = truncRunes(parsed.Takeaway, 200)
			degraded = mocked
		}
	}
	dispTitle := title
	if dispTitle == "" {
		dispTitle = truncRunes(summary, 40)
	}
	if dispTitle == "" {
		dispTitle = "未命名剪藏"
	}
	ms, ok3 := a.Store.(store.MediaPagesStore)
	if !ok3 {
		notMigrated(w, "clip store")
		return
	}
	pointsJSON, _ := json.Marshal(points)
	var urlPtr *string
	if url != "" {
		urlPtr = &url
	}
	var platPtr *string
	if platform != "" {
		platPtr = &platform
	} else if urlPtr != nil {
		platPtr = platformOfLink(url).Key
	}
	id, dup, err := ms.ClipUpsert(r.Context(), store.ClipUpsertInput{
		WorkspaceID: au.Workspace.ID, Title: truncRunes(dispTitle, 200),
		URL: urlPtr, Platform: platPtr, Author: trimPtr(author), Note: trimPtr(note),
		Content: text, Summary: trimPtr(summary), PointsJSON: string(pointsJSON), Analysis: trimPtr(analysis),
	})
	if err != nil {
		httpx.CORS(w)
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.CORS(w)
	httpx.JSON(w, 200, map[string]any{"ok": true, "id": id, "duplicate": dup, "summary": summary, "points": points, "analysis": analysis, "degraded": degraded})
}

// parserLearn recipe learn：骨架+字段 → LLM 推断选择器规则 JSON（逐 token 验证在插件侧执行，服务端只产规则并回结构）。
func (a *App) parserLearn(w http.ResponseWriter, r *http.Request, au *store.IngestAuth, body map[string]any) {
	sess := &store.Session{TenantID: au.Workspace.TenantID, WorkspaceID: au.Workspace.ID, Role: "owner"}
	skeleton := strOf(body["skeleton"])
	if strings.TrimSpace(skeleton) == "" {
		// 兼容字段名
		if v, ok := body["html"].(string); ok {
			skeleton = v
		}
	}
	if strings.TrimSpace(skeleton) == "" {
		httpx.CORS(w)
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "缺少页面骨架"})
		return
	}
	out, ok2 := a.llmCall(w, r, sess, "generation",
		"你是采集配方学习器。只输出 JSON：{\"rules\":[{\"field\":\"\",\"selector\":\"CSS选择器\",\"attr\":\"text|href|src\"}]}，选择器必须能在给定骨架里命中，不许臆造不存在的 class。",
		truncRunes(skeleton, 8000), 0.3, true)
	httpx.CORS(w)
	if !ok2 {
		return
	}
	parsed := parseLLMJSON(out)
	if parsed == nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "配方学习结果解析失败，请重试"})
		return
	}
	parsed["ok"] = true
	parsed["learned"] = true
	httpx.JSON(w, 200, parsed)
}
