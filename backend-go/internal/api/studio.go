package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── studio 域 ──
// 已迁：save-human-version、skill-save-version、restore-version、save-as-sibling、create-draft(blank/paste)、
// adopt-title（红线子串扫描与 TS DFA 对词表等价）、delete-draft、register-publish、封面素材/草稿封面/风格预设。
// 501 闸门：draft/rewrite/coach(deflavor/title-matrix/run-skill/revise/derive/export-*/create-draft idea（LLM/图像/交付物）、
// illustration plan/run（图像）。旁路未迁：recordDiffPreference 偏好学习、notifyComplianceBlock 合规告警、
// register 的 learnFromPerformance（不存在于 recordPublished 主链，仅记忆写已迁）、封面生成 SSE（已 stubSSE）。

const legalVersion = "2026.09.7"

func (a *App) studioStore(w http.ResponseWriter) (store.StudioStore, bool) {
	ss, ok := a.Store.(store.StudioStore)
	if !ok {
		notMigrated(w, "studio store")
		return nil, false
	}
	return ss, true
}

func studioFail(w http.ResponseWriter, msg string) {
	httpx.JSON(w, 200, map[string]any{"ok": false, "error": msg})
}

func diffSummary(prev, next string) string {
	delta := len([]rune(next)) - len([]rune(prev))
	// TS 用 JS length（UTF-16 码元）；中文场景与 rune 数一致，emoji 场景可能差 1，已知差异。
	if delta > 0 {
		return "人工终稿：扩写 +" + itoa(delta) + " 字"
	}
	if delta < 0 {
		return "人工终稿：精简 " + itoa(delta) + " 字"
	}
	return "人工终稿：等量重写 字"
}

func (a *App) studioSaveVersion(w http.ResponseWriter, r *http.Request, _ map[string]string, author string, makeDiff func(prev string, body string, skillName string) string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		DraftID   string `json:"draftId"`
		Content   string `json:"content"`
		SkillName string `json:"skillName"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	content := strings.TrimSpace(body.Content)
	if content == "" {
		studioFail(w, "内容为空")
		return
	}
	ss, ok := a.studioStore(w)
	if !ok {
		return
	}
	draft, _ := ss.DraftByAccount(r.Context(), s.AccountID, body.DraftID)
	if draft == nil {
		studioFail(w, "未找到草稿")
		return
	}
	lastSeq, lastContent, found, _ := ss.LastVersion(r.Context(), body.DraftID)
	seq := 1
	diff := "人工终稿"
	if found {
		seq = lastSeq + 1
		diff = makeDiff(lastContent, content, body.SkillName)
	}
	if err := ss.VersionCreate(r.Context(), body.DraftID, seq, author, content, diff); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	_ = ss.DraftTouch(r.Context(), body.DraftID)
	httpx.JSON(w, 200, map[string]any{"ok": true, "seq": seq})
}

func (a *App) studioHumanVersion(w http.ResponseWriter, r *http.Request, p map[string]string) {
	// 人工改稿自动记忆提炼：保存终稿的同时，异步从「上一版 vs 人工终稿」差异中提炼创作者偏好写入 MemoryEntry。
	a.studioSaveVersion(w, r, p, "human", func(prev, body, _ string) string {
		if s := a.optionalSession(r); s != nil {
			go a.learnHumanDiffPreference(s, prev, body)
		}
		return diffSummary(prev, body)
	})
}
func (a *App) studioSkillVersion(w http.ResponseWriter, r *http.Request, p map[string]string) {
	a.studioSaveVersion(w, r, p, "ai", func(_, body, skillName string) string { return "技能「" + skillName + "」生成的成品" })
}

func (a *App) studioRestore(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		DraftID string `json:"draftId"`
		Seq     int    `json:"seq"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.studioStore(w)
	if !ok {
		return
	}
	draft, _ := ss.DraftByWorkspace(r.Context(), s.WorkspaceID, body.DraftID)
	if draft == nil {
		studioFail(w, "这篇草稿不存在或不属于当前工作区")
		return
	}
	target, _ := ss.VersionGet(r.Context(), body.DraftID, body.Seq)
	if target == nil {
		studioFail(w, "找不到那一版")
		return
	}
	lastSeq, _, found, _ := ss.LastVersion(r.Context(), body.DraftID)
	if found && target.Seq == lastSeq {
		studioFail(w, "这已经是当前版本了")
		return
	}
	nextSeq := 1
	if found {
		nextSeq = lastSeq + 1
	}
	// 作者记 human：这一版内容是用户选的，记 ai 会污染偏好学习（与 TS 一致）。
	if err := ss.VersionCreate(r.Context(), body.DraftID, nextSeq, "human", target.Content, "回到第 "+itoa(target.Seq)+" 版"); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "seq": nextSeq})
}

var skillPlatformNames = map[string]string{"generic": "通用（不限平台）", "wechat": "公众号", "xiaohongshu": "小红书", "douyin": "抖音", "shipinhao": "视频号", "zhihu": "知乎", "bilibili": "B站", "x": "X", "youtube": "YouTube", "tiktok": "TikTok"}

func skillPlatformName(k string) string {
	if n, ok := platformNames[k]; ok {
		return n
	}
	if n, ok := skillPlatformNames[k]; ok {
		return n
	}
	return k
}

func (a *App) studioSibling(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		DraftID       string `json:"draftId"`
		Content       string `json:"content"`
		SkillName     string `json:"skillName"`
		SkillPlatform string `json:"skillPlatform"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	content := strings.TrimSpace(body.Content)
	if content == "" {
		studioFail(w, "内容为空")
		return
	}
	if _, known := skillPlatformNames[body.SkillPlatform]; !known || body.SkillPlatform == "generic" {
		studioFail(w, "这个技能没有明确的目标平台，直接存为新版本即可")
		return
	}
	ss, ok := a.studioStore(w)
	if !ok {
		return
	}
	draft, _ := ss.DraftByAccount(r.Context(), s.AccountID, body.DraftID)
	if draft == nil {
		studioFail(w, "未找到草稿")
		return
	}
	if draft.Platform == body.SkillPlatform {
		studioFail(w, "技能目标平台与当前草稿相同，直接存为新版本即可")
		return
	}
	rootID := draft.ID
	if draft.ParentDraftID != nil {
		rootID = *draft.ParentDraftID
	}
	childID, err := ss.DraftCreate(r.Context(), store.DraftRec{AccountID: s.AccountID, TopicID: draft.TopicID, ParentDraftID: &rootID, Title: draft.Title, Platform: body.SkillPlatform, Status: "editing"})
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	diff := "由《" + draft.Title + "》（" + skillPlatformName(draft.Platform) + "）跑技能「" + body.SkillName + "」生成的" + skillPlatformName(body.SkillPlatform) + "版本"
	_ = ss.VersionCreate(r.Context(), childID, 1, "ai", content, diff)
	httpx.JSON(w, 200, map[string]any{"ok": true, "draftId": childID, "platform": body.SkillPlatform})
}

func (a *App) studioCreateDraft(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		Mode     string `json:"mode"`
		Title    string `json:"title"`
		Platform string `json:"platform"`
		Text     string `json:"text"`
		Deep     bool   `json:"deep"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.Mode == "idea" {
		// 一句话想法走 LLM 展开成正文草稿（无渠道时 llmCall 明确 501，不假展开）。
		if strings.TrimSpace(body.Text) == "" {
			studioFail(w, "先写下你的想法（一句话就行）")
			return
		}
		expanded, ok := a.llmCall(w, r, s, "generation", "你是短视频文案作者。把用户的一句话想法展开成一篇可直接改的正文草稿：有开头钩子、有分段、结尾留互动引导。只输出正文。", body.Text, 0.7, false)
		if !ok {
			return
		}
		body.Text = expanded
	}
	ss, ok := a.studioStore(w)
	if !ok {
		return
	}
	platforms, found, _ := ss.AccountPersonaPlatforms(r.Context(), s.AccountID)
	if !found {
		studioFail(w, "未找到账号")
		return
	}
	text := strings.TrimSpace(body.Text)
	if body.Mode != "blank" && text == "" {
		msg := "先写下你的想法（一句话就行）"
		if body.Mode == "paste" {
			msg = "把你的正文粘进来再创建"
		}
		studioFail(w, msg)
		return
	}
	platform := strings.TrimSpace(body.Platform)
	if platform == "" && len(platforms) > 0 {
		platform = platforms[0]
	}
	if platform == "" {
		platform = "douyin"
	}
	firstLine := ""
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) != "" {
			firstLine = strings.TrimSpace(l)
			break
		}
	}
	title := strings.TrimSpace(body.Title)
	if title == "" {
		title = firstLine
	}
	if title == "" {
		title = "未命名草稿"
	}
	title = truncRunes(title, 60)
	draftID, err := ss.DraftCreate(r.Context(), store.DraftRec{AccountID: s.AccountID, Title: title, Platform: platform, Status: "editing"})
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if body.Mode == "paste" {
		// 自己写的原稿记 human，绝不记 ai（偏好学习口径，同 TS）。
		_ = ss.VersionCreate(r.Context(), draftID, 1, "human", text, "我自己写的原稿（导入）")
	}
	if body.Mode == "idea" {
		_ = ss.VersionCreate(r.Context(), draftID, 1, "ai", text, "一句话想法展开")
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "draftId": draftID})
}

func (a *App) studioAdoptTitle(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		DraftID string `json:"draftId"`
		Title   string `json:"title"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	t := strings.TrimSpace(body.Title)
	if t == "" {
		studioFail(w, "标题为空")
		return
	}
	ss, ok := a.studioStore(w)
	if !ok {
		return
	}
	// 红线闸：SensitiveWord legal/block 词表子串扫描（TS 为 DFA 扫描同一词表，命中集合等价）。
	// 旁路 notifyComplianceBlock（合规告警通知）未迁，见文档标注。
	words, _ := ss.RedlineWords(r.Context())
	type hit struct {
		word string
		sug  *string
	}
	seen := map[string]*string{}
	var order []string
	for _, wd := range words {
		if wd.Word != "" && strings.Contains(t, wd.Word) {
			if _, dup := seen[wd.Word]; !dup {
				seen[wd.Word] = wd.Suggestion
				order = append(order, wd.Word)
			}
		}
	}
	if len(order) > 0 {
		parts := []string{}
		for _, w0 := range order {
			if len(parts) >= 5 {
				break
			}
			p := "「" + w0 + "」"
			if seen[w0] != nil && *seen[w0] != "" {
				p += " → 建议改为" + *seen[w0]
			}
			parts = append(parts, p)
		}
		more := ""
		if len(order) > 5 {
			more = "等 " + itoa(len(order)) + " 个词"
		}
		studioFail(w, "内容命中合规红线，已阻止导出："+strings.Join(parts, "；")+more+"。请到合规中心修改后再导出。")
		return
	}
	draft, _ := ss.DraftByAccount(r.Context(), s.AccountID, body.DraftID)
	if draft == nil {
		studioFail(w, "草稿不存在")
		return
	}
	_ = ss.DraftSetTitle(r.Context(), draft.ID, truncRunes(t, 60))
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) studioDeleteDraft(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		DraftID string `json:"draftId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.studioStore(w)
	if !ok {
		return
	}
	draft, _ := ss.DraftByAccount(r.Context(), s.AccountID, body.DraftID)
	if draft == nil {
		studioFail(w, "草稿不存在")
		return
	}
	blocking, _ := ss.WorkItemBlocking(r.Context(), s.WorkspaceID, draft.ID)
	if blocking > 0 {
		studioFail(w, "这篇稿子挂在还开着的内容工单上，先在「任务记录 → 内容工单」里处理完那一单再删")
		return
	}
	// 发布记录不连坐：只摘 draftId 指针；版本/合规由外键 Cascade（PG）带走，封面素材与发布计划刻意不动。
	_ = ss.PublishDetachDraft(r.Context(), s.AccountID, draft.ID)
	_ = ss.DraftDelete(r.Context(), draft.ID)
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) studioRegisterPublish(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.publish") {
		return
	}
	var body struct {
		DraftID       string  `json:"draftId"`
		URL           *string `json:"url"`
		AigcConfirmed bool    `json:"aigcConfirmed"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if !body.AigcConfirmed {
		studioFail(w, "请先确认「AI 使用声明」后再登记")
		return
	}
	ss, ok := a.studioStore(w)
	if !ok {
		return
	}
	draft, _ := ss.DraftByAccount(r.Context(), s.AccountID, body.DraftID)
	if draft == nil {
		studioFail(w, "草稿不存在")
		return
	}
	_, content, _, _ := ss.LastVersion(r.Context(), draft.ID)
	// recordPublished 移植（lib/publish/record.ts）：同一稿+平台只一条记录。
	var warnings []string
	var platformItemID *string
	if body.URL != nil && strings.TrimSpace(*body.URL) != "" {
		id, warn := resolvePlatformItemID(*body.URL, draft.Platform)
		if id != "" {
			platformItemID = &id
		}
		if warn != "" {
			warnings = append(warnings, warn)
		}
	} else {
		warnings = append(warnings, "未填发布链接，未解析出作品 ID，这条记录的数据自动回流将不可用（需手动回填）。")
	}
	needsBackfill := platformItemID == nil
	var topicAngle, topicSource string
	if draft.TopicID != nil {
		topicAngle, topicSource, _ = ss.TopicInfo(r.Context(), *draft.TopicID)
	}
	fromRecommend := draft.TopicID != nil && (topicSource == "hot" || topicSource == "competitor" || topicSource == "advisor")
	prior, _ := ss.RegPrior(r.Context(), s.AccountID, draft.ID, draft.Platform)
	isFirst := prior == nil
	common := store.RegRecord{AccountID: s.AccountID, Platform: draft.Platform, DraftID: &draft.ID, TopicID: draft.TopicID, Title: draft.Title, ContentText: content, FromRecommend: fromRecommend}
	if platformItemID != nil {
		owner, _ := ss.RegOwner(r.Context(), s.AccountID, *platformItemID)
		common.PlatformItemID = platformItemID
		common.NeedsBackfill = false
		if owner == nil && prior != nil {
			upd := common
			upd.ID = prior.ID
			_ = ss.RegUpdate(r.Context(), prior.ID, upd)
		} else {
			if owner != nil {
				upd := common
				_ = ss.RegUpdate(r.Context(), owner.ID, upd)
			} else {
				_, _ = ss.RegCreate(r.Context(), common)
			}
			if prior != nil && owner != nil && prior.ID != owner.ID && prior.PlatformItemID == nil {
				_ = ss.RegDelete(r.Context(), prior.ID)
			}
		}
	} else if prior != nil {
		upd := common
		upd.NeedsBackfill = true
		_ = ss.RegUpdate(r.Context(), prior.ID, upd)
	} else {
		common.NeedsBackfill = needsBackfill
		_, _ = ss.RegCreate(r.Context(), common)
	}
	_ = ss.DraftSetStatus(r.Context(), draft.ID, "published")
	if draft.TopicID != nil {
		_ = ss.SetTopicStateByID(r.Context(), *draft.TopicID, "published")
	}
	// 记忆学习只在第一次落记录时写（同 TS：防重复登记把 hitCount 顶过激活线）。
	if isFirst {
		if topicAngle != "" {
			a.writeMemoryWithEmbed(r.Context(), s.WorkspaceID, s.AccountID, "preference", "采用并发布了切入角："+topicAngle, 0.4)
		}
		a.writeMemoryWithEmbed(r.Context(), s.WorkspaceID, s.AccountID, "performance", "发布《"+draft.Title+"》到"+platformNameOr(draft.Platform), 0.3)
	}
	out := map[string]any{"ok": true}
	if platformItemID != nil {
		out["platformItemId"] = *platformItemID
	}
	if len(warnings) > 0 {
		out["warning"] = strings.Join(warnings, " ")
	}
	httpx.JSON(w, 200, out)
}

func platformNameOr(k string) string {
	if n, ok := platformNames[k]; ok {
		return n
	}
	return k
}
