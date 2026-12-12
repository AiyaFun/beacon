package api

// 批1 studio/topics/data/ingest/extension 的 LLM 面：对照 TS actions 移植业务逻辑。
// 统一口径：先 RBAC，再装载草稿/账号上下文，再经 llm 网关（BYOK/env/chatgpt 渠道）真调用；
// 无可用渠道时由 llmGatewayFor 判 ready=false，本层回 501 not_migrated 并写明缺配置名，绝不假成功。
// 结构化输出（title-matrix/illustrations/topics/review）要求上游 JSON，解析失败明确报错不编造。

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
	"iyunci.cn/beacon/internal/studio"
)

// llmCall 是本域统一真调用入口；ready=false 表示无渠道（调用方已回 501）。
func (a *App) llmCall(w http.ResponseWriter, r *http.Request, s *store.Session, fn, system, user string, temp float64, jsonMode bool) (string, bool) {
	upstream, ready := a.llmGatewayFor(r.Context(), s)
	if !ready {
		httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_migrated",
			"error": "无可用模型渠道：需配置 BEACON_DEFAULT_LLM_API_KEY/BEACON_DEFAULT_LLM_BASE_URL/BEACON_DEFAULT_LLM_MODEL 或租户 BYOK 渠道（含 vendor=chatgpt 的 Responses 渠道）"})
		return "", false
	}
	text, err := upstream.Complete(r.Context(), llm.Request{Fn: fn, Temperature: temp, JSON: jsonMode,
		Messages: []llm.Message{{Role: "system", Content: system}, {Role: "user", Content: user}}})
	if err != nil {
		studioFail(w, "模型调用失败："+truncRunes(err.Error(), 200))
		return "", false
	}
	text = strings.TrimSpace(text)
	if text == "" {
		studioFail(w, "模型没返回内容，请重试")
		return "", false
	}
	return text, true
}

type studioLLMBody struct {
	DraftID  string `json:"draftId"`
	Text     string `json:"text"`
	Content  string `json:"content"`
	Platform string `json:"platform"`
	Title    string `json:"title"`
	Advice   string `json:"advice"`
	Format   string `json:"format"`
	Count    int    `json:"count"`
	Deep     bool   `json:"deep"`
	TopicID  string `json:"topicId"`
	Idea     string `json:"idea"`
}

// loadDraftText 取草稿最新版正文与草稿行（draftId 空时返回空正文不报错，供纯文本类路由用）。
func (a *App) loadDraftText(ctx context.Context, s *store.Session, draftID string) (*store.DraftRec, string) {
	if draftID == "" {
		return nil, ""
	}
	ss, ok := a.Store.(store.StudioStore)
	if !ok {
		return nil, ""
	}
	d, _ := ss.DraftByAccount(ctx, s.AccountID, draftID)
	if d == nil {
		return nil, ""
	}
	_, c, _, _ := ss.LastVersion(ctx, d.ID)
	return d, c
}

func (a *App) accountCtxText(ctx context.Context, s *store.Session) string {
	ds, ok := a.Store.(store.StudioDraftStore)
	if !ok {
		return ""
	}
	acc, _ := ds.AccountForStudio(ctx, s.AccountID)
	if acc == nil {
		return ""
	}
	persona := llm.PersonaPromptBlock(llm.ReadPersona(acc.PersonaCard))
	return strings.Join(nonEmpty(persona, a.studioAccountText(ctx, s, acc.StyleFingerprint, 1500)), "\n\n")
}

func nonEmpty(ss ...string) []string {
	var out []string
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

// studioTextLLM 是纯文本类路由的共用骨架：正文优先 body，其次草稿最新版。
func (a *App) studioTextLLM(w http.ResponseWriter, r *http.Request, kind string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var b studioLLMBody
	_ = json.NewDecoder(r.Body).Decode(&b)
	draft, draftText := a.loadDraftText(r.Context(), s, b.DraftID)
	body := firstNonEmpty(b.Text, b.Content, draftText)
	platform := firstNonEmpty(b.Platform, draftPlatform(draft))
	title := firstNonEmpty(b.Title, draftTitle(draft))
	if strings.TrimSpace(body) == "" && kind != "draft" {
		studioFail(w, "正文为空")
		return
	}
	ctxText := a.accountCtxText(r.Context(), s)
	var system, user, outKey string
	temp := 0.7
	switch kind {
	case "rewrite":
		system = joinSys("你是资深内容改写编辑。把正文改写为适配「"+platform+"」的版本，保留原有事实与人设语气，不新增原文没有的事实、数据或案例。只输出改写后的正文。", ctxText)
		user, outKey = body, "rewritten"
	case "deflavor":
		system = joinSys("你是去 AI 味编辑。删套话、空话与机械排比，换成自然口语与具体表达，保留原意与事实。只输出处理后的正文。", ctxText)
		user, outKey = body, "text"
	case "coach":
		system = joinSys("你是「"+platform+"」平台算法教练兼资深编辑。针对正文做一键优化：保留信息与人设，不虚构事实、不夸大承诺。只输出优化后的正文。", ctxText)
		user, outKey = body, "optimized"
	case "revise":
		system = joinSys("你是资深编辑。按修改建议修订正文，保留未被建议涉及的内容与事实。只输出修订后的正文。", ctxText)
		user = "修改建议：\n" + b.Advice + "\n\n正文：\n" + body
		outKey = "revised"
	case "derive":
		system = joinSys("你是多平台内容衍生编辑。把正文衍生成适配「"+platform+"」的独立成稿，保留核心事实、按该平台语感重写。只输出衍生稿正文。", ctxText)
		user, outKey = body, "derived"
	case "draft":
		topic := firstNonEmpty(b.Idea, b.TopicID, title, body)
		if strings.TrimSpace(topic) == "" {
			studioFail(w, "没有可用选题或想法")
			return
		}
		system = joinSys("你是资深内容作者。围绕选题写一篇可直接发布的成稿，结构完整、口语自然，不编造事实数据。只输出正文。", ctxText)
		user = "选题/想法：" + topic + "\n目标平台：" + platform
		if body != "" && b.DraftID == "" {
			user += "\n参考素材：\n" + body
		}
		outKey = "content"
		temp = 0.8
	}
	text, ok2 := a.llmCall(w, r, s, "generation", system, user, temp, false)
	if !ok2 {
		return
	}
	resp := map[string]any{"ok": true, outKey: text, "platform": platform, "mocked": false}
	// draft 落新版本（对位 actDraft persistDraftVersion）；其余纯文本类不落库（与 TS 一致，采纳时另存）。
	if kind == "draft" && draft != nil {
		if ss, ok3 := a.Store.(store.StudioStore); ok3 {
			seq, _, found, _ := ss.LastVersion(r.Context(), draft.ID)
			nseq := 1
			if found {
				nseq = seq + 1
			}
			if err := ss.VersionCreate(r.Context(), draft.ID, nseq, "ai", text, "AI 初稿（Go）"); err == nil {
				_ = ss.DraftTouch(r.Context(), draft.ID)
				resp["draftId"] = draft.ID
				resp["seq"] = nseq
			}
		}
	}
	httpx.JSON(w, 200, resp)
}

func draftPlatform(d *store.DraftRec) string {
	if d == nil {
		return ""
	}
	return d.Platform
}
func draftTitle(d *store.DraftRec) string {
	if d == nil {
		return ""
	}
	return d.Title
}
func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}
func joinSys(base, ctx string) string {
	if strings.TrimSpace(ctx) == "" {
		return base
	}
	return base + "\n\n" + ctx
}

// studioJSONLLM 结构化类路由：title-matrix / illustrations plan。
func (a *App) studioJSONLLM(w http.ResponseWriter, r *http.Request, kind string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	action := "content.create"
	if kind == "coach-diagnose" {
		action = "content.view"
	}
	if !a.requireAction(w, s, action) {
		return
	}
	var b studioLLMBody
	_ = json.NewDecoder(r.Body).Decode(&b)
	draft, draftText := a.loadDraftText(r.Context(), s, b.DraftID)
	body := firstNonEmpty(b.Text, b.Content, draftText)
	if strings.TrimSpace(body) == "" {
		studioFail(w, "正文为空")
		return
	}
	platform := firstNonEmpty(b.Platform, draftPlatform(draft))
	var system, user string
	switch kind {
	case "title-matrix":
		system = "你是标题策划。只输出 JSON：{\"titles\":[{\"title\":\"\",\"angle\":\"\",\"coverMain\":\"\",\"coverSub\":\"\"}]}，给 6-8 条，角度互不重复，不夸大承诺。"
		user = "平台：" + platform + "\n标题：" + draftTitle(draft) + "\n正文：\n" + truncRunes(body, 4000)
	case "illustrations-plan":
		n := b.Count
		if n <= 0 || n > 8 {
			n = 3
		}
		system = fmt.Sprintf("你是图文配图策划。只输出 JSON：{\"scenes\":[{\"after\":\"该场景出现在哪段后\",\"prompt\":\"出图提示词\",\"caption\":\"图注\"}]}，共 %d 个场景，提示词具体可画、不含文字水印要求。", n)
		user = "正文：\n" + truncRunes(body, 5000)
	case "coach-diagnose":
		system = "你是内容诊断官（结构化版）。只输出 JSON：{\"findings\":[{\"dimension\":\"\",\"finding\":\"\",\"advice\":\"\",\"severity\":\"high|mid|low\"}],\"score\":0,\"scoreNote\":\"\"}，score 为 0-100 或 null。"
		user = "平台：" + platform + "\n标题：" + b.Title + "\n正文：\n" + truncRunes(body, 4000)
	}
	raw, ok2 := a.llmCall(w, r, s, "generation", system, user, 0.5, true)
	if !ok2 {
		return
	}
	parsed := parseLLMJSON(raw)
	if parsed == nil {
		studioFail(w, "模型返回的结构化结果解析失败，请重试")
		return
	}
	parsed["ok"] = true
	httpx.JSON(w, 200, parsed)
}

// parseLLMJSON 剥围栏后解析 JSON 对象；失败回 nil（调用方明确报错，不编造）。
func parseLLMJSON(raw string) map[string]any {
	t := strings.TrimSpace(raw)
	t = strings.TrimPrefix(t, "```json")
	t = strings.TrimPrefix(t, "```")
	t = strings.TrimSuffix(strings.TrimSpace(t), "```")
	i, j := strings.Index(t, "{"), strings.LastIndex(t, "}")
	if i < 0 || j <= i {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(t[i:j+1]), &m); err != nil {
		return nil
	}
	return m
}

// studioExportDeliverable 本地渲染交付物（对位 TS 无 Key 本地渲染路）：docx=最小 OOXML zip，
// 其余格式回带 AIGC 标识的 Markdown 字节 base64。AIGC 标识强制进正文（法定义务口）。
func (a *App) studioExport(w http.ResponseWriter, r *http.Request, cards bool) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var b studioLLMBody
	_ = json.NewDecoder(r.Body).Decode(&b)
	draft, draftText := a.loadDraftText(r.Context(), s, b.DraftID)
	content := firstNonEmpty(b.Content, b.Text, draftText)
	if strings.TrimSpace(content) == "" {
		studioFail(w, "草稿暂无内容")
		return
	}
	title := firstNonEmpty(b.Title, draftTitle(draft), "未命名稿件")
	labeled := ensureAIGCGo(content)
	if cards {
		// 图文卡：服务端只算排版指令（切段），PNG 由客户端 canvas 绘制（与 TS 同分工）。
		cards := splitCards(labeled)
		httpx.JSON(w, 200, map[string]any{"ok": true, "title": title,
			"cards": cards, "produceId": s.TenantID + "-" + b.DraftID,
			"aigcMetadata": "AIGC: generated-with-ai; producer=" + s.TenantID})
		return
	}
	format := strings.ToLower(firstNonEmpty(b.Format, "docx"))
	if format == "docx" {
		data, err := renderDocx(title, labeled)
		if err != nil {
			studioFail(w, "渲染失败："+err.Error())
			return
		}
		httpx.JSON(w, 200, map[string]any{"ok": true, "filename": title + ".docx", "labelVerified": true,
			"dataBase64": base64.StdEncoding.EncodeToString(data)})
		return
	}
	if format == "pptx" {
		data, err := renderPptx(title, labeled)
		if err != nil {
			studioFail(w, "渲染失败："+err.Error())
			return
		}
		httpx.JSON(w, 200, map[string]any{"ok": true, "filename": title + ".pptx", "labelVerified": true,
			"dataBase64": base64.StdEncoding.EncodeToString(data)})
		return
	}
	studioFail(w, "该格式暂不支持导出：当前仅支持 Word / 演示文稿。")
}

const aigcLabelGo = "\n\n（本文由 AI 辅助生成）"

func ensureAIGCGo(c string) string {
	if strings.Contains(c, "AI 辅助生成") || strings.Contains(c, "AI生成") {
		return c
	}
	return strings.TrimRight(c, "\n") + aigcLabelGo
}

func splitCards(content string) []map[string]any {
	var cards []map[string]any
	var cur []string
	flush := func() {
		if len(cur) > 0 {
			cards = append(cards, map[string]any{"text": strings.Join(cur, "\n")})
			cur = nil
		}
	}
	for _, line := range strings.Split(content, "\n") {
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		cur = append(cur, line)
		if len([]rune(strings.Join(cur, ""))) > 220 {
			flush()
		}
	}
	flush()
	if len(cards) == 0 {
		cards = append(cards, map[string]any{"text": content})
	}
	return cards
}

// illustrations/run：经出图引擎逐场景出图；无出图配置闸门（见 coverEngineFor）。
func (a *App) studioIllustrationsRun(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var b struct {
		DraftID string `json:"draftId"`
		Scenes  []struct {
			Prompt  string `json:"prompt"`
			Caption string `json:"caption"`
		} `json:"scenes"`
	}
	_ = json.NewDecoder(r.Body).Decode(&b)
	if len(b.Scenes) == 0 {
		studioFail(w, "先规划配图场景")
		return
	}
	engine, ready := a.imageEngineFor(w, r, s)
	if !ready {
		return
	}
	var images []map[string]any
	for _, sc := range b.Scenes {
		img, model, err := engine.Generate(r.Context(), sc.Prompt, studio.CoverSpec{Size: specSizeDefault})
		if err != nil {
			studioFail(w, "出图失败："+truncRunes(err.Error(), 200))
			return
		}
		tagged, mime, aigcEmb := a.tagImageAIGC(s.TenantID, "cover", img)
		images = append(images, map[string]any{"caption": sc.Caption, "model": model, "aigcEmbedded": aigcEmb,
			"image": "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(tagged)})
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "images": images})
}

const specSizeDefault = "1728x2304"
