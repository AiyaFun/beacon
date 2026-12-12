package api

// assistant 域读面（轮10）：对位 TS assistant/page.tsx（执行过程页）。
// 本页在 TS 侧没有输入框（派活在首页「今天」）；样板按任务口径接既有 Go chat/SSE
// 提供问答框（/api/chat/stream，帧口径与已验的 SSE 测试一致），执行过程走运行读面。
// 写面：派活/确认/追问/终止是 TS server action，Go 会话侧无端点（v1 Bearer 是令牌面），
// 不接不假执行；工具不可用（Unavailable 注册项）如实标注原因。

import (
	"encoding/json"
	"net/http"

	"iyunci.cn/beacon/internal/agenttools"
	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

func (a *App) assistantOverview(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	rs, ok := a.Store.(store.AgentRunStore)
	if !ok {
		notMigrated(w, "agent run store")
		return
	}
	ctx := r.Context()

	// 工具清单：角色有权限 ∩ 工作区没关掉（与 TS toolsFor 同收口）
	disabled := map[string]bool{}
	if ws, ok := a.webAppStore(w); ok {
		if cfgRaw, _, err := ws.GetWorkspaceConfig(ctx, s.WorkspaceID); err == nil && cfgRaw != "" {
			var cfg map[string]any
			if json.Unmarshal([]byte(cfgRaw), &cfg) == nil && cfg != nil {
				for name, v := range cfg {
					if on, ok := v.(bool); ok && !on {
						disabled[name] = true
					}
				}
			}
		}
	}
	reg := agenttools.BuildRegistry(agenttools.Backend{})
	tools := []any{}
	for _, name := range reg.Names() {
		spec, ok := reg.Get(name)
		if !ok || disabled[name] {
			continue
		}
		if !canRole(s.Role, spec.Action) {
			continue
		}
		tools = append(tools, map[string]any{
			"name": spec.Name, "label": spec.Label, "write": spec.Write, "costly": spec.Costly,
			"contract": spec.Contract, "description": spec.Def.Description,
		})
	}

	// 等你确认的最近一次（只算本人发起的，对位 TS resume 横幅）
	var waiting map[string]any
	runs, _ := rs.ListAgentRuns(ctx, s.WorkspaceID, 50)
	for _, run := range runs {
		if run.MemberID == s.MemberID && run.Status == "awaiting_confirm" {
			waiting = map[string]any{"id": run.ID, "goal": run.Goal}
			break
		}
	}

	out := map[string]any{"ok": true, "tools": tools, "waiting": waiting}
	if rid := r.URL.Query().Get("run"); rid != "" {
		if run, err := rs.GetAgentRun(ctx, s.WorkspaceID, rid); err == nil && run != nil {
			steps, _ := rs.ListAgentSteps(ctx, rid)
			stepList := []any{}
			for _, st := range steps {
				stepList = append(stepList, map[string]any{"seq": st.Seq, "kind": st.Kind, "tool": st.Tool, "ok": st.OK, "result": st.Result, "args": st.Args})
			}
			out["detail"] = map[string]any{
				"id": run.ID, "goal": run.Goal, "status": run.Status, "answer": run.Answer, "error": run.Error,
				"waitingOn": run.WaitingOn, "pending": run.Pending, "steps": stepList,
				"stepsCount": run.Steps, "rounds": run.Rounds,
			}
		}
	}
	httpx.JSON(w, 200, out)
}
