package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"iyunci.cn/beacon/internal/agent"
	"iyunci.cn/beacon/internal/agenttools"
	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
)

// ── assistant 派活发起（轮12 组3）：对位 actStartAgent ──
// 会话 + content.create + 演示闸；origin 写死 manual（页面派发，客户端传不了别的来源）；
// authMode 三档（preauthorized/confirm_each 之外一律 unattended 缺省）；
// provider 归属按租户校验（normalizeProviderChoice，与工作流同口径）；
// 与轮11 runs 的 note/decide/cancel 同一 Runner 口径衔接（确认在 /api/app/runs/decide）。
// 无可用模型渠道 → 501 如实（绝不假装开始）；合成验证用假执行体，不触发外部渠道。

func (a *App) assistantStart(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.runsSessionGuard(w, r)
	if !ok {
		return
	}
	var body struct {
		Goal               string   `json:"goal"`
		AuthMode           string   `json:"authMode"`
		PreauthorizedTools []string `json:"preauthorizedTools"`
		ModelID            *string  `json:"modelId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	goal := strings.TrimSpace(body.Goal)
	if goal == "" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "要说清楚让它做什么"})
		return
	}
	if len([]rune(goal)) > 2000 {
		goal = string([]rune(goal)[:2000])
	}
	rs, ok := a.agentRunStore(w)
	if !ok {
		return
	}
	wf, ok := a.Store.(store.WorkflowsStore)
	if !ok {
		notMigrated(w, "workflows store")
		return
	}
	providerID, perr := a.normalizeProviderChoice(r, wf, s.TenantID, body.ModelID)
	if perr != "" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": perr})
		return
	}
	p := a.runsPrincipal(s)
	complete, ready := a.agentCompleterFor(r.Context(), p)
	if !ready {
		httpx.JSON(w, 501, map[string]any{"ok": false, "error": "未配置模型渠道：去「接入与密钥」接一条，或等平台渠道就绪（不假装开始）"})
		return
	}
	running, _ := rs.CountAgentRunsByStatus(r.Context(), s.WorkspaceID, agent.StatusRunning)
	queued, _ := rs.CountAgentRunsByStatus(r.Context(), s.WorkspaceID, agent.StatusQueued)
	decision, derr := agent.DecideQueue(running, queued)
	if derr != nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": derr.Error()})
		return
	}
	registry := agenttools.BuildRegistry(agenttools.Backend{Data: mustAgentData(a), Runs: rs})
	tc := agenttools.Context{TenantID: s.TenantID, WorkspaceID: s.WorkspaceID, AccountID: s.AccountID, MemberID: s.MemberID, Role: s.Role}
	if len(registry.ToolsFor(tc, nil)) == 0 {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "你的角色没有任何可执行的权限，AI 助手无法代你操作系统"})
		return
	}
	mode := "unattended"
	if body.AuthMode == "preauthorized" || body.AuthMode == "confirm_each" {
		mode = body.AuthMode
	}
	pre := []string{}
	if mode == "preauthorized" {
		pre = body.PreauthorizedTools
	}
	preJSON, _ := json.Marshal(pre)
	msgs, _ := json.Marshal([]llm.Message{
		{Role: "system", Content: "你是烽火台的 AI 助手。用工具把用户交代的事做完；做不到就如实说，不要编造执行结果。"},
		{Role: "user", Content: goal},
	})
	runID := newRunID()
	rec := store.AgentRunRecord{
		ID: runID, WorkspaceID: s.WorkspaceID, AccountID: s.AccountID, MemberID: s.MemberID,
		Goal: goal, Status: decision.Status, Messages: string(msgs),
		AuthMode: mode, PreauthorizedTools: string(preJSON),
		CallBudget: agent.BudgetForPlan(""), Origin: "manual", ToolAllowlist: "[]",
		ProviderID: providerID,
	}
	if err := rs.CreateAgentRun(r.Context(), rec); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if decision.Status == agent.StatusRunning {
		runner := a.agentRunnerFor(r.Context(), p, complete)
		if agentRunSync {
			_ = runner.RunNow(r.Context(), runID)
			if after, _ := rs.GetAgentRun(r.Context(), s.WorkspaceID, runID); after != nil {
				httpx.JSON(w, 200, map[string]any{"ok": true, "runId": runID, "status": after.Status, "authMode": mode})
				return
			}
		} else {
			runner.Kick(runID)
		}
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "runId": runID, "status": decision.Status, "authMode": mode})
}
