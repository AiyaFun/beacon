package api

// Go worker 承接面（纯 Go 化收尾）：导出 WorkerRunner 供 cmd/worker 组装 jobs.Runner。
// 与 server 内 agentRunnerFor 的差别：worker 无请求级 principal，Completer 与 Tools
// 都按 run 记录动态解析（run→workspace→tenant→该租户渠道；member→role），渠道缺失时
// Complete 如实报错、Tick 记账可见，不假跑。BullMQ 队列不消费：承接面是 DB 中
// queued 的 AgentRun（TickAgentRuns 提拔+Kick），Redis 里旧 repeat/delayed 不清、不领。

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"iyunci.cn/beacon/internal/agent"
	"iyunci.cn/beacon/internal/agenttools"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
)

// WorkerRunner 组装 worker 用 Runner（Store 须同时是 AgentRunStore/AgentData）。
func (a *App) WorkerRunner() *agent.Runner {
	rs, _ := a.Store.(store.AgentRunStore)
	data, _ := a.Store.(store.AgentData)
	wf, _ := a.Store.(store.WorkflowsStore)
	runner := &agent.Runner{Store: rs}
	var mu sync.Mutex
	gateways := map[string]*llm.Gateway{}
	resolvers := map[string]*llm.Resolver{}
	tenantOf := func(ctx context.Context, workspaceID string) (string, bool) {
		tws, ok := a.Store.(interface {
			TenantOfWorkspace(context.Context, string) (string, error)
		})
		if !ok {
			return "", false
		}
		t, err := tws.TenantOfWorkspace(ctx, workspaceID)
		return t, err == nil && t != ""
	}
	runner.Complete = func(ctx context.Context, req llm.Request) (llm.Result, error) {
		if req.RunID == "" {
			return llm.Result{}, fmt.Errorf("worker completer: 缺 RunID，无法解析租户渠道")
		}
		rec, err := rs.GetAgentRunByID(ctx, req.RunID)
		if err != nil || rec == nil {
			return llm.Result{}, fmt.Errorf("worker completer: 运行 %s 读不到", req.RunID)
		}
		tenant, ok := tenantOf(ctx, rec.WorkspaceID)
		if !ok {
			return llm.Result{}, fmt.Errorf("worker completer: workspace %s 的租户解析失败", rec.WorkspaceID)
		}
		mu.Lock()
		gw, res, cached := gateways[tenant], resolvers[tenant], false
		if gw != nil {
			cached = true
		}
		mu.Unlock()
		if !cached {
			sess := &store.Session{TenantID: tenant, WorkspaceID: rec.WorkspaceID, AccountID: rec.AccountID, MemberID: rec.MemberID}
			g, r, ready := a.gatewayParts(ctx, sess)
			if !ready {
				return llm.Result{}, fmt.Errorf("worker completer: 租户 %s 无可用模型渠道（需 BEACON_DEFAULT_LLM_* 或 BYOK）", tenant)
			}
			mu.Lock()
			gateways[tenant], resolvers[tenant] = g, r
			gw, res = g, r
			mu.Unlock()
		}
		return gw.Complete(ctx, tenant, res, req, "agent")
	}
	runner.Tools = func(ctx context.Context, rec store.AgentRunRecord) (map[string]agent.Tool, map[string]bool, error) {
		tenant, _ := tenantOf(ctx, rec.WorkspaceID)
		role := "owner"
		if ms, ok := a.Store.(store.MemberStore); ok && tenant != "" {
			if m, err := ms.GetMember(ctx, tenant, rec.MemberID); err == nil && m != nil && m.Role != "" {
				role = m.Role
			}
		}
		p := &store.APIPrincipal{MemberID: rec.MemberID, TenantID: tenant, WorkspaceID: rec.WorkspaceID, AccountID: rec.AccountID, Role: role, Status: "active"}
		backend := a.agentBackendFor(p, runner, data, rs, wf)
		registry := agenttools.BuildRegistry(backend)
		var allow []string
		if rec.ToolAllowlist != "" {
			_ = json.Unmarshal([]byte(rec.ToolAllowlist), &allow)
		}
		tc := agenttools.Context{TenantID: tenant, WorkspaceID: rec.WorkspaceID, AccountID: rec.AccountID, MemberID: rec.MemberID, Role: role, RunID: rec.ID}
		if rec.ParentRunID != nil {
			tc.ParentRunID = *rec.ParentRunID
		}
		return registry.ToolsFor(tc, allow), nil, nil
	}
	if ls, ok := a.Store.(store.LlmLogStore); ok {
		runner.CallsUsed = func(c context.Context, runID string) int {
			n, err := ls.CountRunLlmCalls(c, runID)
			if err != nil {
				return 0
			}
			return n
		}
	}
	return runner
}

// StartScheduledForWorker run_scheduled_agents 的起跑面：
// task 类走 dispatchPresetRun 同路；workflow 类如实报未接（不在此假跑）。
func (a *App) StartScheduledForWorker(ctx context.Context, row store.ScheduleTickRow) error {
	if row.TargetKind != "task" || row.TaskPresetID == nil || *row.TaskPresetID == "" {
		return fmt.Errorf("定时起跑：目标类型 %s 的起跑面未接（仅 task 类已接）", row.TargetKind)
	}
	tws, ok := a.Store.(interface {
		TenantOfWorkspace(context.Context, string) (string, error)
	})
	if !ok {
		return fmt.Errorf("定时起跑：租户解析未接")
	}
	tenant, err := tws.TenantOfWorkspace(ctx, row.WorkspaceID)
	if err != nil || tenant == "" {
		return fmt.Errorf("定时起跑：workspace %s 租户解析失败", row.WorkspaceID)
	}
	memberID := ""
	if ms, ok := a.Store.(store.MemberStore); ok {
		if members, merr := ms.ListMembers(ctx, tenant); merr == nil {
			for _, m := range members {
				if m.Role == "owner" && m.Status == "active" {
					memberID = m.ID
					break
				}
			}
			if memberID == "" && len(members) > 0 {
				memberID = members[0].ID
			}
		}
	}
	p := &store.APIPrincipal{TenantID: tenant, WorkspaceID: row.WorkspaceID, AccountID: row.AccountID, MemberID: memberID, Role: "owner", Status: "active"}
	_, derr := a.dispatchPresetRun(ctx, p, *row.TaskPresetID, "schedule", "", &row.ID)
	if derr != "" {
		return fmt.Errorf("%s", derr)
	}
	return nil
}
