package api

import (
	"context"
	"encoding/json"
	"net/http"

	"iyunci.cn/beacon/internal/agent"
	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// v1RunDecide 确认/拒绝裁决（decidePendingCall）：执行面以工具注册表按名执行那一次调用。
func (a *App) v1RunDecide(w http.ResponseWriter, r *http.Request, params map[string]string) {
	p, ok := a.requireBearer(w, r)
	if !ok {
		return
	}
	if !canRole(p.Role, "content.create") {
		httpx.JSON(w, 403, map[string]any{"ok": false, "error": "权限不足"})
		return
	}
	var body struct {
		Approve bool `json:"approve"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	rs, ok := a.Store.(store.AgentRunStore)
	if !ok {
		notMigrated(w, "agent run store")
		return
	}
	complete, _ := a.agentCompleterFor(r.Context(), p)
	runner := a.agentRunnerFor(r.Context(), p, complete)
	exec := func(c context.Context, call agent.PendingCall) agent.ExecutedCall {
		rec, err := rs.GetAgentRun(c, p.WorkspaceID, params["id"])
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
	if err := runner.DecidePendingCall(r.Context(), p.WorkspaceID, p.MemberID, params["id"], body.Approve, exec); err != nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

// v1RunNote 追问（appendUserNote）：预算再给一段按 free 档口径（与 startRun 的 budgetForTenant 近似）。
func (a *App) v1RunNote(w http.ResponseWriter, r *http.Request, params map[string]string) {
	p, ok := a.requireBearer(w, r)
	if !ok {
		return
	}
	if !canRole(p.Role, "content.create") {
		httpx.JSON(w, 403, map[string]any{"ok": false, "error": "权限不足"})
		return
	}
	var body struct {
		Text string `json:"text"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	complete, _ := a.agentCompleterFor(r.Context(), p)
	runner := a.agentRunnerFor(r.Context(), p, complete)
	if err := runner.AppendUserNote(r.Context(), p.WorkspaceID, p.MemberID, params["id"], body.Text, 20); err != nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}
