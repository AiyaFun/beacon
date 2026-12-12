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
	hot, _ := ad.ListAgentHot(r.Context(), 20)
	existing, _ := ad.ListAgentTopics(r.Context(), s.AccountID, "", 20)
	// 完整粗排（轮23-2，含轮22-1 fit）：heat 批内归一×0.30 + fit×0.40 + 饱和倒U×0.15 + 时效×0.15 + 平台亲和 0.08。
	if ps, ok := a.Store.(store.PersonaReadStore); ok {
		if raw, _, err := ps.AccountPersonaRaw(r.Context(), s.AccountID); err == nil {
			card := parsePersonaCard(raw)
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
	var hb, eb strings.Builder
	for _, h := range hot {
		hb.WriteString("- " + h.Source + " " + h.Title + "\n")
	}
	for _, t := range existing {
		eb.WriteString("- " + t.Title + "（" + t.State + "）\n")
	}
	instruction := map[string]string{
		"generate":  "基于热榜与账号已有选题，生成 6 条新选题，不要与已有重复。",
		"replenish": "为账号补充 4 条常青储备选题（evergreen 向，何时做都行）。",
	}[mode]
	raw, ok2 := a.llmCall(w, r, s, "generation",
		"你是选题策划。只输出 JSON：{\"topics\":[{\"id\":\"重评分时填已有id\",\"title\":\"\",\"angle\":\"差异化切入角\",\"totalScore\":0}]}。不编造热榜里没有的事实热度。",
		instruction+"\n\n热榜：\n"+hb.String()+"\n已有选题：\n"+eb.String(), 0.6, true)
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
		score, _ := m["totalScore"].(float64)
		angle, _ := m["angle"].(string)
		rows = append(rows, store.AgentTopicRow{Title: title, Angle: angle, TotalScore: score, State: "recommended"})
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
