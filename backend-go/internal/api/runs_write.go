package api

import (
	"context"
	"encoding/json"
	"net/http"

	"iyunci.cn/beacon/internal/agent"
	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── runs 会话写面（轮11）：补充说明/确认/取消，对位 assistant/agent-actions.ts ──
// 鉴权：会话 + content.create + 演示只读闸（同 TS requireRole/assertNotDemo）。
// 状态机与归属全走既有 agent.Runner（DecidePendingCall/AppendUserNote/CancelRun）：
// 确认/追问只有发起人能做（Runner 内 MemberID 校验），取消按 TS 只认工作区；
// 先抢占 pending 再执行那次调用的防双跑顺序在 Runner 内，不借 v1 Bearer 端点冒充。

func (a *App) runsSessionGuard(w http.ResponseWriter, r *http.Request) (*store.Session, bool) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return nil, false
	}
	if !canRole(s.Role, "content.create") {
		httpx.JSON(w, 403, map[string]any{"ok": false, "error": "需要编辑及以上权限"})
		return nil, false
	}
	if !demoGuard(w, s) {
		return nil, false
	}
	return s, true
}

func (a *App) runsPrincipal(s *store.Session) *store.APIPrincipal {
	return &store.APIPrincipal{MemberID: s.MemberID, TenantID: s.TenantID, WorkspaceID: s.WorkspaceID, AccountID: s.AccountID, Role: s.Role}
}

// pendingExecutor 与 v1 decide 同组装：以工具注册表按名同步执行被确认的那一次调用。
func (a *App) pendingExecutor(runner *agent.Runner, rs store.AgentRunStore, p *store.APIPrincipal, runID string) agent.PendingExecutor {
	return func(c context.Context, call agent.PendingCall) agent.ExecutedCall {
		rec, err := rs.GetAgentRun(c, p.WorkspaceID, runID)
		if err != nil || rec == nil {
			return agent.ExecutedCall{OK: false, Message: `{"ok":false,"error":"运行记录不存在"}`}
		}
		tools, _, terr := runner.Tools(c, *rec)
		if terr != nil {
			return agent.ExecutedCall{OK: false, Message: `{"ok":false,"error":"工具装配失败"}`}
		}
		tool, ok := tools[call.Name]
		if !ok {
			return agent.ExecutedCall{OK: false, Message: `{"ok":false,"error":"未知工具"}`}
		}
		text, err := tool.Execute(c, call.Arguments)
		if err != nil {
			return agent.ExecutedCall{OK: false, Message: err.Error()}
		}
		out := agent.ExecutedCall{OK: true, Message: text}
		if wTool, isWaiter := tool.(agent.Waiter); isWaiter && wTool.WaitToken() != "" {
			out.WaitFor = wTool.WaitToken()
		}
		return out
	}
}

func (a *App) runWriteResult(w http.ResponseWriter, r *http.Request, s *store.Session, runID string) {
	rs, ok := a.Store.(store.AgentRunStore)
	if !ok {
		httpx.JSON(w, 200, map[string]any{"ok": true})
		return
	}
	rec, err := rs.GetAgentRun(r.Context(), s.WorkspaceID, runID)
	if err != nil || rec == nil {
		httpx.JSON(w, 200, map[string]any{"ok": true})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "run": map[string]any{"id": rec.ID, "status": rec.Status, "goal": rec.Goal, "error": rec.Error}})
}

func (a *App) runsNote(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.runsSessionGuard(w, r)
	if !ok {
		return
	}
	var body struct {
		RunID string `json:"runId"`
		Text  string `json:"text"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	p := a.runsPrincipal(s)
	complete, _ := a.agentCompleterFor(r.Context(), p)
	runner := a.agentRunnerFor(r.Context(), p, complete)
	if err := runner.AppendUserNote(r.Context(), s.WorkspaceID, s.MemberID, body.RunID, body.Text, 20); err != nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	a.runWriteResult(w, r, s, body.RunID)
}

func (a *App) runsDecide(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.runsSessionGuard(w, r)
	if !ok {
		return
	}
	var body struct {
		RunID   string `json:"runId"`
		Approve bool   `json:"approve"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	rs, ok := a.Store.(store.AgentRunStore)
	if !ok {
		notMigrated(w, "agent run store")
		return
	}
	p := a.runsPrincipal(s)
	complete, _ := a.agentCompleterFor(r.Context(), p)
	runner := a.agentRunnerFor(r.Context(), p, complete)
	exec := a.pendingExecutor(runner, rs, p, body.RunID)
	if err := runner.DecidePendingCall(r.Context(), s.WorkspaceID, s.MemberID, body.RunID, body.Approve, exec); err != nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	a.runWriteResult(w, r, s, body.RunID)
}

func (a *App) runsCancel(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.runsSessionGuard(w, r)
	if !ok {
		return
	}
	var body struct {
		RunID string `json:"runId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	p := a.runsPrincipal(s)
	complete, _ := a.agentCompleterFor(r.Context(), p)
	runner := a.agentRunnerFor(r.Context(), p, complete)
	rec, err := runner.CancelRun(r.Context(), s.WorkspaceID, body.RunID)
	if err != nil || rec == nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "运行记录不存在"})
		return
	}
	a.runWriteResult(w, r, s, body.RunID)
}
