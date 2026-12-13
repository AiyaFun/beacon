package api

// dispatchPreset 真派活（fake 级别）：对位 TS lib/agent/preset.ts dispatchPreset
// 与 schedule-actions 的 run-now。经已迁 agent 队列状态机建行 + Kick；
// 模板的自主配置解析（agentConfig 工具交集/capAuthMode）未迁：带模板时只做
// 存在性闸，白名单交集口径见文档标注。真发送/真渠道待联调，测试以
// agentCompleterOverride 注入 fake 上游验证全链。

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"iyunci.cn/beacon/internal/agent"
	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
	"iyunci.cn/beacon/internal/workflow"
)

func sessionPrincipal(s *store.Session) *store.APIPrincipal {
	return &store.APIPrincipal{
		MemberID: s.MemberID, Role: s.Role, Status: "active",
		TenantID: s.TenantID, WorkspaceID: s.WorkspaceID, AccountID: s.AccountID,
	}
}

type parsedAgentConfig struct {
	SystemPrompt    string   `json:"systemPrompt"`
	Tools           []string `json:"tools"`
	CallBudget      int      `json:"callBudget"`
	DefaultAuthMode string   `json:"defaultAuthMode"`
}

func parseTemplateAgentConfig(raw *string, fallbackName, fallbackPersona string) (sysPrompt, allowlistJSON string, budget int, defaultAuth string) {
	sysPrompt = "你是烽火台的运营智能体。用工具把交代的事做完，最后用简短中文汇报结果；做不到就如实说，不要编造执行结果。"
	allowlistJSON = "[]"
	budget = agent.BudgetForPlan("")
	if fallbackName != "" {
		sysPrompt = "你是「" + fallbackName + "」。"
		if strings.TrimSpace(fallbackPersona) != "" {
			sysPrompt += "\n" + strings.TrimSpace(fallbackPersona)
		}
	}
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return
	}
	var cfg parsedAgentConfig
	if err := json.Unmarshal([]byte(*raw), &cfg); err != nil {
		return
	}
	if strings.TrimSpace(cfg.SystemPrompt) != "" {
		sysPrompt = strings.TrimSpace(cfg.SystemPrompt)
	}
	if len(cfg.Tools) > 0 {
		if b, err := json.Marshal(cfg.Tools); err == nil {
			allowlistJSON = string(b)
		}
	}
	if cfg.CallBudget > 0 && cfg.CallBudget <= 100 {
		budget = cfg.CallBudget
	}
	if cfg.DefaultAuthMode != "" {
		defaultAuth = cfg.DefaultAuthMode
	}
	return
}

// dispatchPresetRun 派一条预设任务，返回 runID 或 TS 原文案错误。
func (a *App) dispatchPresetRun(ctx context.Context, p *store.APIPrincipal, presetID, origin, goalOverride string, scheduledAgentID *string) (string, string) {
	ws, ok := a.Store.(store.WorkflowsStore)
	if !ok {
		return "", "工作流存储未接线"
	}
	preset, _ := ws.PresetFind(ctx, p.WorkspaceID, presetID)
	if preset == nil {
		return "", "这条一键任务不存在或不属于当前工作区"
	}
	if !preset.Enabled {
		return "", "这条一键任务已经停用了"
	}
	goal := strings.TrimSpace(goalOverride)
	if goal == "" {
		goal = strings.TrimSpace(preset.Goal)
	}
	if goal == "" {
		return "", "这条一键任务没写要做什么"
	}
	var tpl *store.WfTemplateRec
	if preset.AgentTemplateID != nil && *preset.AgentTemplateID != "" {
		t, _ := ws.GetTemplate(ctx, *preset.AgentTemplateID)
		if t == nil || !t.Enabled {
			return "", "这条一键任务指定的智能体已经不在了，去改一下这张卡"
		}
		tpl = t
	}
	rs, ok := a.Store.(store.AgentRunStore)
	if !ok {
		return "", "运行存储未接线"
	}
	complete, ready := a.agentCompleterFor(ctx, p)
	if !ready {
		return "", "模型渠道还没配好，暂时派不了活"
	}
	running, _ := rs.CountAgentRunsByStatus(ctx, p.WorkspaceID, agent.StatusRunning)
	queued, _ := rs.CountAgentRunsByStatus(ctx, p.WorkspaceID, agent.StatusQueued)
	decision, err := agent.DecideQueue(running, queued)
	if err != nil {
		return "", err.Error()
	}
	sysPrompt, allowlistJSON, callBudget, tplAuth := parseTemplateAgentConfig(nil, "", "")
	if tpl != nil {
		sysPrompt, allowlistJSON, callBudget, tplAuth = parseTemplateAgentConfig(tpl.AgentConfig, tpl.Name, tpl.Persona)
	}
	authMode := preset.AuthMode
	if authMode == "" {
		if tplAuth != "" {
			authMode = tplAuth
		} else {
			authMode = "unattended"
		}
	}
	preauth := preset.PreauthorizedTools
	if preauth == "" {
		preauth = "[]"
	}
	msgs, _ := json.Marshal([]llm.Message{
		{Role: "system", Content: sysPrompt},
		{Role: "user", Content: goal},
	})
	runID := newRunID()
	rec := store.AgentRunRecord{
		ID: runID, WorkspaceID: p.WorkspaceID, AccountID: p.AccountID, MemberID: p.MemberID,
		Goal: goal, Status: decision.Status, Messages: string(msgs),
		AuthMode: authMode, PreauthorizedTools: preauth,
		CallBudget: callBudget, Origin: origin,
		AgentTemplateID: preset.AgentTemplateID, ScheduledAgentID: scheduledAgentID,
		ToolAllowlist: allowlistJSON,
	}
	if err := rs.CreateAgentRun(ctx, rec); err != nil {
		return "", err.Error()
	}
	if decision.Status == agent.StatusRunning {
		a.agentRunnerFor(ctx, p, complete).Kick(runID)
	}
	return runID, ""
}

// wfPresetDispatch POST /api/app/workflows/presets/dispatch {id, goalOverride?}
func (a *App) wfPresetDispatch(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		ID           string `json:"id"`
		GoalOverride string `json:"goalOverride"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	runID, errText := a.dispatchPresetRun(r.Context(), sessionPrincipal(s), body.ID, "preset", body.GoalOverride, nil)
	if errText != "" {
		wfFail(w, errText)
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "runId": runID, "runHref": "/assistant?run=" + runID})
}

// wfScheduleRunNow POST /api/app/workflows/schedules/run-now {id, countsAsToday}
func (a *App) wfScheduleRunNow(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		ID            string `json:"id"`
		CountsAsToday bool   `json:"countsAsToday"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ws, ok := a.wfStore(w)
	if !ok {
		return
	}
	sc, _ := ws.ScheduleGet(r.Context(), s.WorkspaceID, body.ID)
	if sc == nil {
		wfFail(w, "这条定时不存在")
		return
	}
	today := beijingToday()
	if body.CountsAsToday && sc.LastRunDay != nil && *sc.LastRunDay == today {
		wfFail(w, "今天已经跑过（或跳过）了，不能再算作今天这次")
		return
	}
	if sc.TargetKind == "task" {
		if sc.TaskPresetID == nil || *sc.TaskPresetID == "" {
			wfFail(w, "这条定时没指到任何一键任务")
			return
		}
		runID, errText := a.dispatchPresetRun(r.Context(), sessionPrincipal(s), *sc.TaskPresetID, "schedule", "", &sc.ID)
		if errText != "" {
			wfFail(w, errText)
			return
		}
		_, _ = ws.ScheduleMarkDispatched(r.Context(), s.WorkspaceID, sc.ID, today, body.CountsAsToday)
		httpx.JSON(w, 200, map[string]any{"ok": true, "runId": runID, "runHref": "/assistant?run=" + runID})
		return
	}
	if sc.TemplateID == nil || *sc.TemplateID == "" {
		wfFail(w, "这条定时没指到任何智能体")
		return
	}
	tpl, _ := ws.TemplateVisible(r.Context(), s.TenantID, *sc.TemplateID, false)
	if tpl == nil {
		wfFail(w, "这条定时没指到任何智能体")
		return
	}
	steps := workflow.ParseSteps(tpl.Steps)
	if len(steps) == 0 {
		wfFail(w, "这个模板没有步骤")
		return
	}
	writeStore, ok := a.Store.(store.WorkflowRunWriteStore)
	if !ok {
		notMigrated(w, "workflow run write store")
		return
	}
	executor := workflowExecutorOverride
	if executor == nil {
		executor = a.workflowExecutorFor(s)
	}
	runner := &workflow.Runner{Store: writeStore, Executor: executor}
	run, err := runner.Start(r.Context(), store.WorkflowRunRow{
		ID: newRunID(), WorkspaceID: s.WorkspaceID, AccountID: sc.AccountID,
		TemplateID: tpl.ID,
	}, steps)
	if err != nil {
		wfFail(w, err.Error())
		return
	}
	_, _ = ws.ScheduleMarkDispatched(r.Context(), s.WorkspaceID, sc.ID, today, body.CountsAsToday)
	if run.Status == "done" {
		_, _ = ws.ScheduleSetLastStatus(r.Context(), s.WorkspaceID, sc.ID, "done", nil)
		httpx.JSON(w, 200, map[string]any{"ok": true, "runId": run.ID, "runHref": "/runs"})
		return
	}
	errText := "未知原因"
	if run.Error != nil && *run.Error != "" {
		errText = *run.Error
	}
	_, _ = ws.ScheduleSetLastStatus(r.Context(), s.WorkspaceID, sc.ID, "failed", &errText)
	wfFail(w, errText)
}
