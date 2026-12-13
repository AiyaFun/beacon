package api

import (
	"encoding/json"
	"math"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── 台账 ──

func (a *App) wfLedgerWrite(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		Slug  string `json:"slug"`
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.wfStore(w)
	if !ok {
		return
	}
	vis, _ := ss.TemplateSlugVisible(r.Context(), s.TenantID, body.Slug)
	if !vis {
		wfFail(w, "这个智能体不存在")
		return
	}
	key := truncRunes(strings.TrimSpace(body.Key), 40)
	if key == "" {
		wfFail(w, "键不能为空")
		return
	}
	value := truncRunes(strings.TrimSpace(body.Value), 4000)
	_, full, _ := ss.LedgerSet(r.Context(), s.WorkspaceID, body.Slug, key, value)
	if full {
		wfFail(w, "台账最多 30 条，先把不用的写空删掉")
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) wfLedgerClearSeen(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		Slug string `json:"slug"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.wfStore(w)
	if !ok {
		return
	}
	vis, _ := ss.TemplateSlugVisible(r.Context(), s.TenantID, body.Slug)
	if !vis {
		wfFail(w, "这个智能体不存在")
		return
	}
	cleared, _ := ss.LedgerClearSeen(r.Context(), s.WorkspaceID, body.Slug)
	httpx.JSON(w, 200, map[string]any{"ok": true, "cleared": cleared})
}

// ── 建议定时（routines）──

func (a *App) wfEnableRoutine(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		TemplateID string `json:"templateId"`
		Index      int    `json:"index"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.Index < 0 {
		body.Index = -1
	}
	ss, ok := a.wfStore(w)
	if !ok {
		return
	}
	t, _ := ss.TemplateVisible(r.Context(), s.TenantID, body.TemplateID, true)
	if t == nil {
		wfFail(w, "这个智能体不存在")
		return
	}
	if t.Mode != "autonomous" {
		wfFail(w, "只有职能型 bot 带建议定时")
		return
	}
	if t.IsBuiltin {
		inst, _ := ss.WorkflowInstallEnabled(r.Context(), s.TenantID, t.ID)
		if !inst {
			wfFail(w, "先把这个 bot 装上，再开它的定时")
			return
		}
	}
	var rawCfg any
	if t.AgentConfig != nil {
		_ = json.Unmarshal([]byte(*t.AgentConfig), &rawCfg)
	}
	cfg := parseAgentCfg(rawCfg)
	if body.Index >= len(cfg.Routines) {
		wfFail(w, "这条建议定时不存在")
		return
	}
	routine := cfg.Routines[body.Index]
	preset, _ := ss.PresetFindByTemplateTitle(r.Context(), s.WorkspaceID, t.ID, routine.Title)
	var presetID string
	if preset == nil {
		authMode := "unattended"
		if cfg.DefaultAuthMode != nil {
			authMode = *cfg.DefaultAuthMode
		}
		tid := t.ID
		created, err := ss.PresetCreate(r.Context(), store.PresetRec{
			TenantID: s.TenantID, WorkspaceID: s.WorkspaceID, Title: routine.Title, Goal: routine.Goal,
			AgentTemplateID: &tid, AuthMode: authMode, PreauthorizedTools: "[]", CreatedBy: &s.MemberID,
		})
		if err != nil {
			wfFail(w, "internal error")
			return
		}
		presetID = created
	} else {
		presetID = preset.ID
		_ = ss.PresetEnable(r.Context(), presetID)
	}
	existing, _ := ss.ScheduleFindByPreset(r.Context(), s.WorkspaceID, presetID)
	if existing != nil {
		if !existing.Enabled {
			_ = ss.ScheduleEnable(r.Context(), existing.ID)
		}
		httpx.JSON(w, 200, map[string]any{"ok": true, "presetId": presetID, "scheduleId": existing.ID})
		return
	}
	schedID, errMsg := a.createScheduleGo(r, ss, s, scheduleInput{
		TargetKind: "task", TaskPresetID: presetID, AtHour: routine.AtHour, AtMinute: 0, Weekdays: routine.Weekdays,
	})
	if errMsg != "" {
		wfFail(w, errMsg)
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "presetId": presetID, "scheduleId": schedID})
}

// ── 知识绑定 ──

var knowledgeTypes = map[string]bool{"library_item": true, "library_tag": true, "material_type": true, "memory": true}
var tagSepRe = regexp.MustCompile(`[,，\s]`)

func (a *App) wfKnowledgeBind(w http.ResponseWriter, r *http.Request, _ map[string]string) {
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
		TemplateID string `json:"templateId"`
		SourceType string `json:"sourceType"`
		SourceID   string `json:"sourceId"`
		Purpose    string `json:"purpose"`
		Priority   int    `json:"priority"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if !knowledgeTypes[body.SourceType] {
		wfFail(w, "来源类型不合法")
		return
	}
	ss, ok := a.wfStore(w)
	if !ok {
		return
	}
	tpl, _ := ss.TemplateVisible(r.Context(), s.TenantID, body.TemplateID, false)
	if tpl == nil {
		wfFail(w, "这个智能体不存在")
		return
	}
	sourceID := truncRunes(strings.TrimSpace(body.SourceID), 120)
	if sourceID == "" {
		wfFail(w, "来源不能为空")
		return
	}
	switch body.SourceType {
	case "memory":
		if sourceID != "*" {
			wfFail(w, "人设记忆只能整体绑定（sourceId 用 *）")
			return
		}
	case "library_tag":
		if tagSepRe.MatchString(sourceID) {
			wfFail(w, "标签不能含逗号或空格")
			return
		}
	case "material_type":
		if sourceID != "*" {
			has, _ := ss.KnowledgeMaterialTypeExists(r.Context(), s.WorkspaceID, sourceID)
			if !has {
				wfFail(w, "这个工作区没有类型为「"+sourceID+"」的素材")
				return
			}
		}
	case "library_item":
		has, _ := ss.KnowledgeItemExists(r.Context(), s.WorkspaceID, sourceID)
		if !has {
			wfFail(w, "这条资讯库条目不存在或不属于当前工作区")
			return
		}
	}
	id, err := ss.KnowledgeBind(r.Context(), store.KnowledgeRec{
		WorkspaceID: s.WorkspaceID, TemplateID: body.TemplateID, SourceType: body.SourceType, SourceID: sourceID,
		Purpose: truncRunes(body.Purpose, 200), Priority: body.Priority, CreatedBy: s.MemberID,
	})
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "id": id})
}

func (a *App) wfKnowledgeToggle(w http.ResponseWriter, r *http.Request, _ map[string]string) {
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
		ID      string `json:"id"`
		Enabled bool   `json:"enabled"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.wfStore(w)
	if !ok {
		return
	}
	done, _ := ss.KnowledgeSetEnabled(r.Context(), s.WorkspaceID, body.ID, body.Enabled)
	if !done {
		wfFail(w, "这条绑定不存在")
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) wfKnowledgeRemove(w http.ResponseWriter, r *http.Request, _ map[string]string) {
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
	ss, ok := a.wfStore(w)
	if !ok {
		return
	}
	done, _ := ss.KnowledgeRemove(r.Context(), s.WorkspaceID, body.ID)
	if !done {
		wfFail(w, "这条绑定不存在")
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

// ── 一键任务 preset ──

func (a *App) wfPresetSave(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		ID                 string   `json:"id"`
		Title              string   `json:"title"`
		Goal               string   `json:"goal"`
		AgentTemplateID    *string  `json:"agentTemplateId"`
		AuthMode           string   `json:"authMode"`
		PreauthorizedTools []string `json:"preauthorizedTools"`
		ProviderID         *string  `json:"providerId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.wfStore(w)
	if !ok {
		return
	}
	provider, errMsg := a.normalizeProviderChoice(r, ss, s.TenantID, body.ProviderID)
	if errMsg != "" {
		wfFail(w, errMsg)
		return
	}
	title := truncRunes(strings.TrimSpace(body.Title), 60)
	goal := truncRunes(strings.TrimSpace(body.Goal), 2000)
	if title == "" {
		wfFail(w, "给这张卡起个名字")
		return
	}
	if goal == "" {
		wfFail(w, "写清楚要它做什么")
		return
	}
	authMode := "unattended"
	if body.AuthMode == "preauthorized" || body.AuthMode == "confirm_each" {
		authMode = body.AuthMode
	}
	tools := []string{}
	if authMode == "preauthorized" {
		seen := map[string]bool{}
		for _, t := range body.PreauthorizedTools {
			if !seen[t] {
				seen[t] = true
				tools = append(tools, t)
			}
		}
	}
	toolsJSON, _ := json.Marshal(tools)
	if body.AgentTemplateID != nil && *body.AgentTemplateID != "" {
		tpl, _ := ss.TemplateVisible(r.Context(), s.TenantID, *body.AgentTemplateID, false)
		if tpl == nil {
			wfFail(w, "选的那个智能体不存在")
			return
		}
	} else {
		body.AgentTemplateID = nil
	}
	rec := store.PresetRec{
		TenantID: s.TenantID, WorkspaceID: s.WorkspaceID, Title: title, Goal: goal,
		AgentTemplateID: body.AgentTemplateID, AuthMode: authMode, PreauthorizedTools: string(toolsJSON), ProviderID: provider,
	}
	if body.ID != "" {
		rec.ID = body.ID
		done, _ := ss.PresetUpdate(r.Context(), rec)
		if !done {
			wfFail(w, "这张卡不存在或不属于当前工作区")
			return
		}
		httpx.JSON(w, 200, map[string]any{"ok": true, "id": body.ID})
		return
	}
	rec.CreatedBy = &s.MemberID
	id, err := ss.PresetCreate(r.Context(), rec)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "id": id})
}

func (a *App) wfPresetToggle(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		ID      string `json:"id"`
		Enabled bool   `json:"enabled"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.wfStore(w)
	if !ok {
		return
	}
	done, _ := ss.PresetToggle(r.Context(), s.WorkspaceID, body.ID, body.Enabled)
	if !done {
		wfFail(w, "这张卡不存在或不属于当前工作区")
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) wfPresetDelete(w http.ResponseWriter, r *http.Request, _ map[string]string) {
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
	ss, ok := a.wfStore(w)
	if !ok {
		return
	}
	// 与 TS 刻意一致：删卡不连带删指向它的定时（到点会如实报错累加连败）。
	done, _ := ss.PresetDelete(r.Context(), s.WorkspaceID, body.ID)
	if !done {
		wfFail(w, "这张卡不存在或不属于当前工作区")
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

// ── 定时 schedule ──

type scheduleInput struct {
	TemplateID   string
	TargetKind   string
	TaskPresetID string
	AtHour       int
	AtMinute     int
	Weekdays     []int
	ProviderID   *string
}

func clampScheduleTime(h, m int, hOK, mOK bool) (int, int) {
	hour := 9
	if hOK {
		hour = h
		if hour < 0 {
			hour = 0
		}
		if hour > 23 {
			hour = 23
		}
	}
	minute := 0
	if mOK {
		minute = int(math.Min(50, math.Max(0, math.Round(float64(m)/10)*10)))
	}
	return hour, minute
}

func (a *App) createScheduleGo(r *http.Request, ss store.WorkflowsStore, s *store.Session, in scheduleInput) (string, string) {
	// 纯 Go 部署走 BEACON_GO_WORKER_ENABLED=1；兼容旧 TS BEACON_QUEUE=bullmq|local。
	if os.Getenv("BEACON_GO_WORKER_ENABLED") != "1" {
		if q := os.Getenv("BEACON_QUEUE"); q != "bullmq" && q != "local" {
			return "", "这台机器上的后台定时没有在跑，配了也不会到点执行"
		}
	}
	count, _ := ss.ScheduleCount(r.Context(), s.WorkspaceID)
	if count >= 5 {
		return "", "最多配 5 条定时计划（每天总共也只跑这么多次）"
	}
	kind := in.TargetKind
	if kind == "" {
		kind = "workflow"
	}
	var templateID, taskPresetID *string
	if kind == "task" {
		p, _ := ss.PresetFind(r.Context(), s.WorkspaceID, in.TaskPresetID)
		if p == nil {
			return "", "这张一键任务卡不存在"
		}
		taskPresetID = &p.ID
	} else {
		t, _ := ss.TemplateVisible(r.Context(), s.TenantID, in.TemplateID, true)
		if t == nil {
			return "", "这个智能体不存在或未启用"
		}
		templateID = &t.ID
	}
	hour, minute := clampScheduleTime(in.AtHour, in.AtMinute, true, true)
	wdSeen := map[int]bool{}
	var wd []int
	for _, n := range in.Weekdays {
		if n >= 0 && n <= 6 && !wdSeen[n] {
			wdSeen[n] = true
			wd = append(wd, n)
		}
	}
	if wd == nil {
		wd = []int{}
	}
	wdJSON, _ := json.Marshal(wd)
	id, err := ss.ScheduleCreate(r.Context(), store.ScheduleRec{
		WorkspaceID: s.WorkspaceID, AccountID: s.AccountID, TargetKind: kind, TaskPresetID: taskPresetID,
		TemplateID: templateID, AtHour: hour, AtMinute: minute, Weekdays: string(wdJSON), ProviderID: in.ProviderID, CreatedBy: s.MemberID,
	})
	if err != nil {
		return "", "internal error"
	}
	return id, ""
}

func beijingToday() string {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	return time.Now().In(loc).Format("2006-01-02")
}

func (a *App) wfScheduleCreate(w http.ResponseWriter, r *http.Request, _ map[string]string) {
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
		TemplateID string  `json:"templateId"`
		AtHour     int     `json:"atHour"`
		AtMinute   int     `json:"atMinute"`
		Weekdays   []int   `json:"weekdays"`
		ProviderID *string `json:"providerId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.wfStore(w)
	if !ok {
		return
	}
	provider, errMsg := a.normalizeProviderChoice(r, ss, s.TenantID, body.ProviderID)
	if errMsg != "" {
		wfFail(w, errMsg)
		return
	}
	_, errMsg = a.createScheduleGo(r, ss, s, scheduleInput{TemplateID: body.TemplateID, AtHour: body.AtHour, AtMinute: body.AtMinute, Weekdays: body.Weekdays, ProviderID: provider})
	if errMsg != "" {
		wfFail(w, errMsg)
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) wfScheduleSetModel(w http.ResponseWriter, r *http.Request, _ map[string]string) {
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
		ID         string  `json:"id"`
		ProviderID *string `json:"providerId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.wfStore(w)
	if !ok {
		return
	}
	provider, errMsg := a.normalizeProviderChoice(r, ss, s.TenantID, body.ProviderID)
	if errMsg != "" {
		wfFail(w, errMsg)
		return
	}
	done, _ := ss.ScheduleSetProvider(r.Context(), s.WorkspaceID, body.ID, provider)
	if !done {
		wfFail(w, "这条定时不存在")
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) wfScheduleToggle(w http.ResponseWriter, r *http.Request, _ map[string]string) {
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
		ID      string `json:"id"`
		Enabled bool   `json:"enabled"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.wfStore(w)
	if !ok {
		return
	}
	done, _ := ss.ScheduleToggle(r.Context(), s.WorkspaceID, body.ID, body.Enabled)
	httpx.JSON(w, 200, map[string]any{"ok": done})
}

func (a *App) wfScheduleDelete(w http.ResponseWriter, r *http.Request, _ map[string]string) {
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
	ss, ok := a.wfStore(w)
	if !ok {
		return
	}
	done, _ := ss.ScheduleDelete(r.Context(), s.WorkspaceID, body.ID)
	httpx.JSON(w, 200, map[string]any{"ok": done})
}

func (a *App) wfScheduleSkipToday(w http.ResponseWriter, r *http.Request, _ map[string]string) {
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
	ss, ok := a.wfStore(w)
	if !ok {
		return
	}
	// 跳过今天 = 写 lastRunDay 为北京时间今天（执行器判「今天跑过了」同一列），且已跑/已跳过不可改写。
	done, _ := ss.ScheduleSkipToday(r.Context(), s.WorkspaceID, body.ID, beijingToday())
	if !done {
		wfFail(w, "今天已经跑过或跳过了")
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}
