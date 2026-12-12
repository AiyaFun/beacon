package api

// bot dispatch 真派活接线（fake 级别）：/执行 /任务 /终止 经 bot.ResolveDispatch
// 四道闸 → 已迁 agent 队列状态机（DecideQueue 建行 → Runner.Kick 后台跑 →
// CancelRun 终止，Tasks 按 botChatRef 圈定本群）。
// 成员身份绑定查询已接（store.MemberBindingByOaIdentity，Member.oaIdentity 合成列）；
// 未绑定时 ResolveDispatch 如实回绑定话术，契约测试可注入 botDispatchResolveOverride。
// 真发送回执（终态发回本群）待 PlatformSender 真机联调后接 Notify。

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"iyunci.cn/beacon/internal/agent"
	"iyunci.cn/beacon/internal/bot"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
)

// botDispatchResolveOverride 契约测试注入点：OA 身份→成员解析。
var botDispatchResolveOverride func(ctx context.Context, workspaceID, senderID string) *bot.DispatchMember

// botDispatchRunnerOverride 契约测试注入点：派活执行 Runner。
var botDispatchRunnerOverride *agent.Runner

type botDispatcher struct {
	a     *App
	integ *bot.Integration
}

func (d botDispatcher) resolve(ctx context.Context, req bot.DispatchRequest) (*bot.DispatchMember, string) {
	var m *bot.DispatchMember
	if botDispatchResolveOverride != nil {
		m = botDispatchResolveOverride(ctx, req.WorkspaceID, req.SenderID)
	} else if finder, ok := d.a.Store.(interface {
		MemberBindingByOaIdentity(context.Context, string) (*store.MemberBinding, error)
	}); ok && req.SenderID != "" && d.integ != nil {
		// 生产绑定查询：oaIdentity="<provider>:<senderId>"（大小写敏感），tenant 须与 workspace 一致。
		if b, err := finder.MemberBindingByOaIdentity(ctx, d.integ.Provider+":"+req.SenderID); err == nil && b != nil {
			m = &bot.DispatchMember{MemberID: b.MemberID, TenantID: b.TenantID, Role: b.Role, Active: b.Status == "active", TenantMatch: true}
			if tws, ok2 := d.a.Store.(interface {
				TenantOfWorkspace(context.Context, string) (string, error)
			}); ok2 {
				if tenant, terr := tws.TenantOfWorkspace(ctx, req.WorkspaceID); terr == nil && tenant != "" {
					m.TenantMatch = tenant == b.TenantID
				}
			}
		}
	}
	memberID, deny := bot.ResolveDispatch(req.SenderID, m)
	if deny != "" {
		return nil, deny
	}
	_ = memberID
	return m, ""
}

func (d botDispatcher) principal(m *bot.DispatchMember, workspaceID string) *store.APIPrincipal {
	return &store.APIPrincipal{
		MemberID: m.MemberID, Role: m.Role, Status: "active",
		TenantID: m.TenantID, WorkspaceID: workspaceID,
	}
}

func (d botDispatcher) runner(ctx context.Context, m *bot.DispatchMember, workspaceID string) (*agent.Runner, bool) {
	if botDispatchRunnerOverride != nil {
		return botDispatchRunnerOverride, true
	}
	p := d.principal(m, workspaceID)
	complete, ready := d.a.agentCompleterFor(ctx, p)
	if !ready {
		return nil, false
	}
	return d.a.agentRunnerFor(ctx, p, complete), true
}

func (d botDispatcher) chatRef(req bot.DispatchRequest) string {
	provider := ""
	if d.integ != nil {
		provider = d.integ.Provider
	}
	return bot.ChatRefOf(provider, req.Key.IntegrationID, req.Key.ChatID)
}

// Run /执行：一句话目标起一条 origin=bot 的运行。
func (d botDispatcher) Run(ctx context.Context, req bot.DispatchRequest) (string, error) {
	m, deny := d.resolve(ctx, req)
	if deny != "" {
		return deny, nil
	}
	goal := strings.TrimSpace(req.Text)
	if goal == "" {
		return "想让我干点啥？在 /执行 后面把目标说清楚。", nil
	}
	rs, ok := d.a.Store.(store.AgentRunStore)
	if !ok {
		return "", bot.ErrNeedsEngine
	}
	runner, ready := d.runner(ctx, m, req.WorkspaceID)
	if !ready {
		return "模型渠道还没配好，暂时派不了活；先在网页里把渠道配上再试。", nil
	}
	running, _ := rs.CountAgentRunsByStatus(ctx, req.WorkspaceID, agent.StatusRunning)
	queued, _ := rs.CountAgentRunsByStatus(ctx, req.WorkspaceID, agent.StatusQueued)
	decision, err := agent.DecideQueue(running, queued)
	if err != nil {
		return err.Error(), nil
	}
	ref := d.chatRef(req)
	msgs, _ := json.Marshal([]llm.Message{
		{Role: "system", Content: "你是烽火台的运营智能体，在群里被派活。直接把活干完，最后用简短中文汇报结果。"},
		{Role: "user", Content: goal},
	})
	runID := newRunID()
	rec := store.AgentRunRecord{
		ID: runID, WorkspaceID: req.WorkspaceID, MemberID: m.MemberID,
		Goal: goal, Status: decision.Status, Messages: string(msgs),
		AuthMode: "unattended", PreauthorizedTools: "[]",
		CallBudget: agent.BudgetForPlan(""), Origin: "bot",
		BotChatRef: &ref, ToolAllowlist: "[]",
	}
	if err := rs.CreateAgentRun(ctx, rec); err != nil {
		return "", err
	}
	if decision.Status == agent.StatusRunning {
		runner.Kick(runID)
		return fmt.Sprintf("派好了，正在跑：%s（运行 %s）。跑完我会在群里说一声。", goal, runID), nil
	}
	return fmt.Sprintf("派好了，前面还有活在跑，你这个排第 %d 位（运行 %s）。", decision.QueuePosition, runID), nil
}

// Tasks /任务：只圈定本群派出的运行。
func (d botDispatcher) Tasks(ctx context.Context, req bot.DispatchRequest) (string, error) {
	_, deny := d.resolve(ctx, req)
	if deny != "" {
		return deny, nil
	}
	rs, ok := d.a.Store.(store.AgentRunStore)
	if !ok {
		return "", bot.ErrNeedsEngine
	}
	rows, err := rs.ListAgentRuns(ctx, req.WorkspaceID, 50)
	if err != nil {
		return "", err
	}
	ref := d.chatRef(req)
	lines := []string{}
	for _, row := range rows {
		if row.BotChatRef == nil || *row.BotChatRef != ref {
			continue
		}
		goal := row.Goal
		if r := []rune(goal); len(r) > 40 {
			goal = string(r[:40]) + "…"
		}
		lines = append(lines, fmt.Sprintf("· %s —— %s", goal, bot.StatusLabel(row.Status)))
		if len(lines) >= 10 {
			break
		}
	}
	if len(lines) == 0 {
		return "这个群里还没有派过任务。用 /执行 加一句话就能派个活。", nil
	}
	return "本群的任务：\n" + strings.Join(lines, "\n"), nil
}

// Stop /终止：终止本群最近一条未终态运行。
func (d botDispatcher) Stop(ctx context.Context, req bot.DispatchRequest) (string, error) {
	m, deny := d.resolve(ctx, req)
	if deny != "" {
		return deny, nil
	}
	rs, ok := d.a.Store.(store.AgentRunStore)
	if !ok {
		return "", bot.ErrNeedsEngine
	}
	runner, _ := d.runner(ctx, m, req.WorkspaceID)
	if runner == nil {
		return "", bot.ErrNeedsEngine
	}
	rows, err := rs.ListAgentRuns(ctx, req.WorkspaceID, 50)
	if err != nil {
		return "", err
	}
	ref := d.chatRef(req)
	for _, row := range rows {
		if row.BotChatRef == nil || *row.BotChatRef != ref || !bot.IsLiveStatus(row.Status) {
			continue
		}
		if _, err := runner.CancelRun(ctx, req.WorkspaceID, row.ID); err != nil {
			return "", err
		}
		return "已终止最近的那条任务。", nil
	}
	return "这个群里没有正在跑的任务。", nil
}
