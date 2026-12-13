package api

// studio 三条 SSE 路由的上下文装载迁移（对位 draft-core/cover run/video analyze）：
// 鉴权、草稿/选题定位、账号上下文装载、提示装配、事件序、落库口径均已迁；
// draft 走 llm 上游层（无渠道 501）；cover/video 的真引擎（出图/方舟）保持
// CoverEngine/VideoAnalyzer 接口闸门 + fake 注入，生产无引擎仍 501，绝不假成功。
// 未迁标注：platform-format 数据表与禁用词全表、humanize 改写（finishDraft）、
// COVER_STYLES 长表、xhs-cover 技能模板查库（用 FALLBACK 原文）、视频大文件转存与真分析。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
	"iyunci.cn/beacon/internal/studio"
)

// coverEngineOverride 供测试注入 fake（生产恒 nil）；视频分析注入点见 video_analyze.go。
var coverEngineOverride studio.CoverEngine

// studioDraftDeps 取三条路由需要的 store 面（任一缺失回 501，不假装）。
func (a *App) studioDraftDeps(w http.ResponseWriter) (store.StudioDraftStore, bool) {
	ds, ok := a.Store.(store.StudioDraftStore)
	if !ok {
		notMigrated(w, "studio 上下文 store")
		return nil, false
	}
	return ds, true
}

// studioAccountText 装账号上下文文本（指纹/素材/口头禅/记忆）。
func (a *App) studioAccountText(ctx context.Context, s *store.Session, fingerprint string, maxChars int) string {
	ad, ok := a.Store.(store.AgentData)
	if !ok {
		return ""
	}
	data := studio.ContextData{StyleFingerprint: fingerprint}
	if mats, err := ad.ListAgentMaterials(ctx, s.AccountID); err == nil {
		for _, m := range mats {
			data.Materials = append(data.Materials, studio.ContextMaterial{Type: m.Type, Content: m.Content})
		}
	}
	if mems, err := ad.ListPersonaMemories(ctx, s.WorkspaceID, s.AccountID); err == nil {
		for _, m := range mems {
			if m.Confidence >= 0.5 {
				data.Memories = append(data.Memories, m.Content)
			}
		}
	}
	return studio.BuildAccountText(data, maxChars)
}

func planText(t *studio.DraftTopic) string {
	if t == nil {
		return ""
	}
	return studio.BuildPlanBlock(*t, nil)
}

// draft/stream 打通：定位草稿/选题 → 装上下文 → 流式生成 → tidy 清洗 → 落新版本。
func (a *App) draftStream(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !canRole(s.Role, "content.create") {
		sseJSONErr(w, 403, "当前角色没有创作权限")
		return
	}
	var body struct {
		DraftID *string `json:"draftId"`
		TopicID *string `json:"topicId"`
		Angle   string  `json:"angle"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	upstream, ready := a.llmGatewayFor(r.Context(), s)
	if !ready {
		notMigrated(w, "studio/draft/stream（无可用模型渠道）")
		return
	}
	ds, ok2 := a.studioDraftDeps(w)
	if !ok2 {
		return
	}
	ss, ok3 := a.studioStore(w)
	if !ok3 {
		return
	}
	ctx := r.Context()
	account, _ := ds.AccountForStudio(ctx, s.AccountID)
	if account == nil {
		sseJSONErr(w, 400, "未找到账号")
		return
	}
	persona := llm.ReadPersona(account.PersonaCard)
	platforms, _, _ := ss.AccountPersonaPlatforms(ctx, s.AccountID)
	persona.Platforms = platforms

	var draft *store.AgentDraftRow
	var topic *store.StudioTopicRow
	if body.DraftID != nil && strings.TrimSpace(*body.DraftID) != "" {
		d, t, _ := ds.DraftTopicForStudio(ctx, s.AccountID, *body.DraftID)
		draft, topic = d, t
	}
	var topicID string
	if body.TopicID != nil {
		topicID = *body.TopicID
	}
	if topic == nil && topicID != "" {
		topic, _ = ds.TopicForStudio(ctx, s.AccountID, topicID)
	}
	if topic == nil && draft == nil {
		topic, _ = ds.BestTopicForStudio(ctx, s.AccountID)
	}
	if draft == nil && topic == nil {
		sseJSONErr(w, 400, "没有可用选题，请先到选题中心采纳一个方向")
		return
	}
	platform := ""
	if draft != nil {
		platform = draft.Platform
	}
	platform = studio.ResolvePlatform(platform, "", platforms)
	draftID := ""
	if draft != nil {
		draftID = draft.ID
	} else {
		id, err := ds.CreateDraftForTopic(ctx, s.AccountID, topic.ID, topic.Title, platform)
		if err != nil {
			sseJSONErr(w, 500, "建草稿失败，请重试")
			return
		}
		draftID = id
	}
	var dtopic *studio.DraftTopic
	var opinion *studio.AdvisorOpinion
	if topic != nil {
		dtopic = &studio.DraftTopic{
			Title: topic.Title, Angle: topic.Angle, AngleShape: topic.AngleShape,
			Rationale: topic.Rationale, Evidence: topic.Evidence, WindowHint: topic.WindowHint,
			Scores: topic.Scores, SourceType: topic.SourceType,
		}
		if topic.SourceType == "advisor" && topic.SourceRef != nil {
			if pn, sug, rat, found, _ := ds.AdvisorOpinionForStudio(ctx, *topic.SourceRef); found {
				opinion = &studio.AdvisorOpinion{PersonaName: pn, Suggestion: sug, Rationale: rat}
			}
		}
	}
	topicTitle := ""
	topicAngle := strings.TrimSpace(body.Angle)
	if topic != nil {
		topicTitle = topic.Title
		if topicAngle == "" {
			topicAngle = topic.Angle
		}
	} else if draft != nil {
		topicTitle = draft.Title
	}
	target := studio.DraftTarget{
		Persona:    persona,
		Platform:   platform,
		Topic:      dtopic,
		TopicTitle: topicTitle,
		TopicAngle: topicAngle,
	}
	selText := ""
	if topic != nil {
		selText = studio.BuildSelectionText(dtopic, opinion)
	}
	draftCtx := studio.DraftContext{
		AccountText:   a.studioAccountText(ctx, s, account.StyleFingerprint, 0),
		SelectionText: selText,
		PlanText:      planText(dtopic),
	}
	msgs, _ := studio.BuildDraftMessages(target, draftCtx, "", "", "")
	llmMsgs := make([]llm.Message, 0, len(msgs))
	for _, m := range msgs {
		llmMsgs = append(llmMsgs, llm.Message{Role: m.Role, Content: m.Content})
	}

	sw, ok := newSSEWriter(w)
	if !ok {
		return
	}
	title := draftID
	if topic != nil {
		title = topic.Title
	}
	sw.event("meta", map[string]any{"draftId": draftID, "title": title})
	ch, err := upstream.Stream(ctx, llm.Request{Messages: llmMsgs})
	if err != nil {
		sw.event("error", map[string]any{"error": "生成中断：" + err.Error()})
		return
	}
	var full strings.Builder
	for delta := range ch {
		full.WriteString(delta)
		sw.event("delta", map[string]any{"text": delta})
	}
	content := studio.TidyDraft(full.String())
	if strings.TrimSpace(content) == "" {
		sw.event("error", map[string]any{"error": "生成失败：模型没有返回内容，换个选题或稍后再试。"})
		return
	}
	// 落库：新版本（authorType=ai）+ 草稿回编辑中 + 一条偏好记忆（置信 0.3）。
	lastSeq, _, hasLast, _ := ss.LastVersion(ctx, draftID)
	seq := studio.NextSeq(lastSeq, hasLast)
	diff := ""
	if topic != nil {
		label := "AI 生成初稿"
		if hasLast {
			label = "AI 重新生成"
		}
		diff = studio.PersistDiffText(label, topic.Title, seq, hasLast)
	}
	if err := ss.VersionCreate(ctx, draftID, seq, "ai", content, diff); err != nil {
		sw.event("error", map[string]any{"error": "保存失败：这一版没存下来，请重试。"})
		return
	}
	_ = ss.DraftSetStatus(ctx, draftID, "editing")
	if topic != nil {
		a.writeMemoryWithEmbed(ctx, s.WorkspaceID, s.AccountID, "preference",
			fmt.Sprintf("用户为选题「%s」触发了 AI 初稿生成", topic.Title), 0.3)
	}
	done := map[string]any{"draftId": draftID, "seq": seq}
	if topic != nil {
		src := topic.Title + "\n" + topic.Rationale + "\n" + topic.Evidence
		if warning := studio.CheckFactDrift(src, content); warning != "" {
			done["warning"] = warning
		}
	}
	sw.event("done", done)
}

// coverGenerate：上下文装载 + 文案抽取（LLM fake 可验）+ 出图引擎闸门。
func (a *App) coverGenerate(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !canRole(s.Role, "content.create") {
		sseJSONErr(w, 403, "当前角色没有创作权限")
		return
	}
	if r.ContentLength > 4_400_000 {
		sseJSONErr(w, 413, "参考图太大：单张请控制在 1MB 以内（页面会自动压缩，换张小点的试试）")
		return
	}
	var body struct {
		DraftID   string   `json:"draftId"`
		MainTitle string   `json:"mainTitle"`
		SubTitle  string   `json:"subTitle"`
		ExtraText string   `json:"extraText"`
		Reference []string `json:"referenceImages"`
		Subjects  []string `json:"subjectImages"`
		StyleKey  string   `json:"styleKey"`
		FontKey   string   `json:"fontKey"`
		Spec      string   `json:"spec"`
		Textless  bool     `json:"textless"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4_400_000)).Decode(&body)
	if strings.TrimSpace(body.DraftID) == "" {
		sseJSONErr(w, 400, "缺少草稿")
		return
	}
	ss, ok2 := a.studioStore(w)
	if !ok2 {
		return
	}
	ctx := r.Context()
	draft, _ := ss.DraftByAccount(ctx, s.AccountID, body.DraftID)
	if draft == nil {
		sseJSONErr(w, 404, "草稿不存在")
		return
	}
	ds, ok3 := a.studioDraftDeps(w)
	if !ok3 {
		return
	}
	account, _ := ds.AccountForStudio(ctx, s.AccountID)
	_, content, _, _ := ss.LastVersion(ctx, draft.ID)
	mainTitle := strings.TrimSpace(body.MainTitle)
	if mainTitle == "" && strings.TrimSpace(content) == "" {
		sseJSONErr(w, 400, "这份草稿还没有正文：先写一版，或直接填一个封面大字再生成")
		return
	}
	spec := studio.CoverSpecFor(body.Spec)
	if body.Spec == "" {
		spec = studio.SpecForPlatform(draft.Platform)
	}
	// 参考图红线校验（格式/大小/张数，纯逻辑已迁）。
	refs, rerr := studio.CheckReferenceList(body.Reference, 4, "参考图", 1_000_000)
	if rerr != nil {
		sseJSONErr(w, 400, rerr.Error())
		return
	}
	subjects, serr := studio.CheckReferenceList(body.Subjects, 2, "主体图", 1_000_000)
	if serr != nil {
		sseJSONErr(w, 400, serr.Error())
		return
	}
	engine, ready := a.imageEngineFor(w, r, s)
	if !ready {
		return
	}
	fingerprint := ""
	if account != nil {
		fingerprint = account.StyleFingerprint
	}
	accountCtx := a.studioAccountText(ctx, s, fingerprint, 1500)
	// 文案：用户给了大字就用用户的；没给走 LLM 抽文案（DeriveSystemPrompt/ShapeCoverMeta）。
	meta := studio.CoverMeta{MainTitle: mainTitle, SubTitle: body.SubTitle}
	metaFromUser := mainTitle != ""
	if !metaFromUser {
		upstream, ready := a.llmGatewayFor(ctx, s)
		if ready && strings.TrimSpace(content) != "" {
			raw, cerr := upstream.Complete(ctx, llm.Request{Messages: []llm.Message{
				{Role: "system", Content: studio.DeriveSystemPrompt(spec)},
				{Role: "user", Content: content},
			}})
			if cerr == nil {
				meta = studio.ShapeCoverMeta(raw, draft.Title, spec)
			}
		}
		if meta.MainTitle == "" {
			meta.MainTitle = draft.Title
		}
	}
	if onImg := studio.OnImageText(meta); onImg != "" {
		if words, werr := ss.RedlineWords(ctx); werr == nil {
			for _, wd := range words {
				if wd.Word != "" && strings.Contains(onImg, wd.Word) {
					sseJSONErr(w, 400, "封面文字触发红线词："+wd.Word)
					return
				}
			}
		}
	}
	_ = accountCtx
	styleName, styleDesc := studio.CoverStyleFor(body.StyleKey)
	customStyleName, customStyleDesc := "", ""
	if strings.TrimSpace(body.StyleKey) != "" {
		if presets, err := ss.StyleList(ctx, s.WorkspaceID); err == nil {
			for _, p := range presets {
				if p.ID == body.StyleKey || p.Name == body.StyleKey {
					customStyleName, customStyleDesc = p.Name, p.Description
					break
				}
			}
		}
	}
	prompt := studio.BuildCoverPrompt(studio.BuildCoverPromptInput{
		Spec: spec, Meta: meta, StyleName: styleName, StyleDesc: styleDesc,
		CustomStyleName: customStyleName, CustomStyleDesc: customStyleDesc,
		FontKey: body.FontKey, Extra: body.ExtraText,
		SubjectCount: len(subjects), BackgroundCount: len(refs),
		HasReference: len(refs) > 0 || len(subjects) > 0, Textless: body.Textless,
	})
	img, model, err := engine.Generate(ctx, prompt, spec)
	sw, ok := newSSEWriter(w)
	if !ok {
		return
	}
	sw.event("start", map[string]any{"hint": "正在生成封面…"})
	if err != nil {
		sw.event("failed", map[string]any{"ok": false, "error": err.Error()})
		return
	}
	tagged, mime, _ := a.tagImageAIGC(s.TenantID, "cover", img)
	assetID := ""
	metaBytes, _ := json.Marshal(map[string]any{
		"styleKey": body.StyleKey, "specKey": spec.Key, "fontKey": body.FontKey,
		"mainTitle": meta.MainTitle, "subTitle": meta.SubTitle, "model": model,
	})
	accID := s.AccountID
	dID := draft.ID
	lbl := truncRunes(meta.MainTitle, 40)
	if id, merr := ss.MediaCreate(ctx, store.MediaCreateRec{
		WorkspaceID: s.WorkspaceID, AccountID: &accID, DraftID: &dID,
		Kind: "cover", Mime: mime, Data: tagged, Size: len(tagged),
		Label: &lbl, Meta: string(metaBytes),
	}); merr == nil {
		assetID = id
	}
	sw.event("done", map[string]any{
		"ok": true, "images": []string{fmt.Sprintf("data:%s;base64,%s", mime, b64(tagged))},
		"assetId": assetID, "meta": meta, "metaFromUser": metaFromUser,
		"spec":     map[string]any{"key": spec.Key, "label": spec.Label, "aspect": spec.Ratio, "fileStem": spec.FileStem},
		"styleKey": body.StyleKey, "mocked": model == "fake", "model": model, "draftId": draft.ID,
	})
}

func b64(b []byte) string {
	const table = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	var sb strings.Builder
	for i := 0; i < len(b); i += 3 {
		var n uint32
		rem := len(b) - i
		n = uint32(b[i]) << 16
		if rem > 1 {
			n |= uint32(b[i+1]) << 8
		}
		if rem > 2 {
			n |= uint32(b[i+2])
		}
		sb.WriteByte(table[(n>>18)&63])
		sb.WriteByte(table[(n>>12)&63])
		if rem > 1 {
			sb.WriteByte(table[(n>>6)&63])
		} else {
			sb.WriteByte('=')
		}
		if rem > 2 {
			sb.WriteByte(table[n&63])
		} else {
			sb.WriteByte('=')
		}
	}
	return sb.String()
}
