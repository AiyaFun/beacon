package api

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── skills 域 ──
// 已迁：install/uninstall/create/export（beaconPack:1）、ai-tools status/delete、procedures delete、recipes delete。
// 501 闸门：import-url（外网拉取+LLM 生成）、market fetch/install/check-updates（外网目录）、
// procedures distill/run（提炼/重放引擎）、recipes run-now（本机浏览器 CDP + learnFromSkeleton）、capability probe（渠道真发测试消息/模型路由）。

func truncRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func (a *App) skillsStore(w http.ResponseWriter) (store.SkillsStore, bool) {
	ss, ok := a.Store.(store.SkillsStore)
	if !ok {
		notMigrated(w, "skills store")
		return nil, false
	}
	return ss, true
}

func (a *App) skillsInstall(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		SkillID string `json:"skillId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.skillsStore(w)
	if !ok {
		return
	}
	skill, _ := ss.GetSkill(r.Context(), body.SkillID)
	if skill == nil || !skill.Enabled {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "这个技能不存在或已下架"})
		return
	}
	if skill.TenantID != nil && *skill.TenantID != s.TenantID {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "不能安装其他团队的自定义技能"})
		return
	}
	if err := ss.InstallSkill(r.Context(), s.TenantID, body.SkillID); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) skillsUninstall(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		SkillID string `json:"skillId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.skillsStore(w)
	if !ok {
		return
	}
	_ = ss.UninstallSkill(r.Context(), s.TenantID, body.SkillID)
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

var contentPlaceholderRe = regexp.MustCompile(`\{\{\s*content\s*\}\}`)

func (a *App) skillsCreate(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		Name           string `json:"name"`
		Description    string `json:"description"`
		Platform       string `json:"platform"`
		PromptTemplate string `json:"promptTemplate"`
		OutputKind     string `json:"outputKind"`
		Emoji          string `json:"emoji"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	name := strings.TrimSpace(body.Name)
	desc := strings.TrimSpace(body.Description)
	tpl := strings.TrimSpace(body.PromptTemplate)
	fail := func(msg string) { httpx.JSON(w, 200, map[string]any{"ok": false, "error": msg}) }
	if name == "" {
		fail("给技能起个名字吧")
		return
	}
	if desc == "" {
		fail("用一句话描述这个技能是干什么的")
		return
	}
	if tpl == "" {
		fail("提示词模板不能为空")
		return
	}
	if !contentPlaceholderRe.MatchString(tpl) {
		fail("提示词模板里需要包含 {{content}} 占位符（代表你的正文），否则 AI 拿不到你的内容")
		return
	}
	if body.OutputKind != "markdown" && body.OutputKind != "html" && body.OutputKind != "text" {
		fail("输出形态只能是 markdown / html / text")
		return
	}
	ss, ok := a.skillsStore(w)
	if !ok {
		return
	}
	rb := make([]byte, 6)
	_, _ = rand.Read(rb)
	slug := "custom-c" + strconv.FormatInt(time.Now().UnixMilli(), 36) + hex.EncodeToString(rb)
	emoji := strings.TrimSpace(body.Emoji)
	emoji = truncRunes(emoji, 8)
	if emoji == "" {
		emoji = "✨"
	}
	platform := strings.TrimSpace(body.Platform)
	if platform == "" {
		platform = "generic"
	}
	tenant := s.TenantID
	id, err := ss.CreateSkill(r.Context(), store.ContentSkillRec{
		TenantID: &tenant, Slug: slug, Name: truncRunes(name, 40), Description: truncRunes(desc, 200),
		Emoji: emoji, Platform: platform, Category: "format", PromptTemplate: truncRunes(tpl, 6000), OutputKind: body.OutputKind,
	})
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	_ = ss.InstallSkill(r.Context(), s.TenantID, id)
	httpx.JSON(w, 200, map[string]any{"ok": true, "id": id})
}

func (a *App) skillsExport(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		SkillID string `json:"skillId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.skillsStore(w)
	if !ok {
		return
	}
	sk, _ := ss.ExportSkill(r.Context(), s.TenantID, body.SkillID)
	if sk == nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "技能不存在，或不属于这个工作区"})
		return
	}
	slug := sk.Slug
	for _, p := range []string{"mkt-", "custom-"} {
		slug = strings.TrimPrefix(slug, p)
	}
	slug = truncRunes(slug, 48)
	if slug == "" {
		rb := make([]byte, 3)
		_, _ = rand.Read(rb)
		slug = "skill-" + hex.EncodeToString(rb)
	}
	ver := sk.Version
	if !strings.Contains(ver, ".") {
		ver += ".0"
	}
	author := ""
	if sk.SourceAuthor != nil {
		author = *sk.SourceAuthor
	}
	pack := map[string]any{
		"beaconPack": 1,
		"pack": map[string]any{
			"kind": "skill", "slug": slug, "name": sk.Name, "description": sk.Description, "emoji": sk.Emoji,
			"version": ver, "author": author, "platform": sk.Platform, "outputKind": sk.OutputKind,
			"promptTemplate": sk.PromptTemplate, "params": []any{},
		},
	}
	b, _ := json.MarshalIndent(pack, "", "  ")
	httpx.JSON(w, 200, map[string]any{"ok": true, "json": string(b)})
}

func (a *App) skillsAiToolStatus(w http.ResponseWriter, r *http.Request, _ map[string]string) {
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
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.Status != "draft" && body.Status != "enabled" && body.Status != "disabled" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "状态不合法"})
		return
	}
	ss, ok := a.skillsStore(w)
	if !ok {
		return
	}
	// 与 TS setAiToolStatus 一致：enabled 时版本不支持（edition=saas 无 aiAuthoredTools）或工具不存在都报版本文案。
	if body.Status == "enabled" && a.Cfg.Edition != "appliance" && a.Cfg.Edition != "private" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "这个版本不提供 AI 自写工具，或工具不存在"})
		return
	}
	done, _ := ss.SetAiToolStatus(r.Context(), s.WorkspaceID, body.ID, body.Status)
	if !done {
		msg := "工具不存在"
		if body.Status == "enabled" {
			msg = "这个版本不提供 AI 自写工具，或工具不存在"
		}
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": msg})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) skillsAiToolDelete(w http.ResponseWriter, r *http.Request, _ map[string]string) {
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
		ID string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.skillsStore(w)
	if !ok {
		return
	}
	done, _ := ss.DeleteAiTool(r.Context(), s.WorkspaceID, body.ID)
	if !done {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "工具不存在"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) skillsProcedureDelete(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.skillsStore(w)
	if !ok {
		return
	}
	done, _ := ss.DeleteProcedure(r.Context(), s.WorkspaceID, body.ID)
	if !done {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "找不到这个技能"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) skillsRecipeDelete(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.skillsStore(w)
	if !ok {
		return
	}
	done, _ := ss.DeleteRecipe(r.Context(), s.WorkspaceID, body.ID)
	if !done {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "找不到这个配方"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}
