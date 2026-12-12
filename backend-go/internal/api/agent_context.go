package api

// agent 上下文装载与确认裁决接线（persona/memory/accounts/lessons 四块）：
// 装载查库在此组装，纯成文在 internal/agent（BuildSystemPrompt/RenderLessons）。

import (
	"context"

	"iyunci.cn/beacon/internal/agent"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
)

// agentSystemContext 组 Runner.SystemContext：persona 卡 + 账号上下文文本 + 教训块。
func (a *App) agentSystemContext(p *store.APIPrincipal) func(ctx context.Context, rec store.AgentRunRecord) (string, string, string, string) {
	return func(ctx context.Context, rec store.AgentRunRecord) (string, string, string, string) {
		sess := &store.Session{TenantID: p.TenantID, WorkspaceID: rec.WorkspaceID, AccountID: rec.AccountID, MemberID: rec.MemberID, Role: p.Role}
		persona, memory := "", ""
		if ds, ok := a.Store.(store.StudioDraftStore); ok {
			if account, _ := ds.AccountForStudio(ctx, rec.AccountID); account != nil {
				persona = llm.PersonaPromptBlock(llm.ReadPersona(account.PersonaCard))
				memory = a.studioAccountText(ctx, sess, account.StyleFingerprint, 0)
			}
		}
		lessons := a.agentLessons(ctx, rec.WorkspaceID)
		return persona, memory, "", lessons
	}
}

// agentLessons 最近 60 次运行的步骤信号 → 教训块（查失败回空，不拖垮执行）。
func (a *App) agentLessons(ctx context.Context, workspaceID string) string {
	rs, ok := a.Store.(store.AgentRunStore)
	if !ok {
		return ""
	}
	runs, err := rs.ListAgentRuns(ctx, workspaceID, 60)
	if err != nil || len(runs) == 0 {
		return ""
	}
	type stepIn = struct {
		Kind, Tool, Result string
		OK                 bool
	}
	steps := []stepIn{}
	runIDs := make([]string, 0, len(runs))
	for _, run := range runs {
		runIDs = append(runIDs, run.ID)
		list, err := rs.ListAgentSteps(ctx, run.ID)
		if err != nil {
			continue
		}
		for _, st := range list {
			if st.Kind == "rejected" || st.Kind == "tool_result" {
				steps = append(steps, stepIn{Kind: st.Kind, Tool: st.Tool, Result: st.Result, OK: st.OK})
			}
		}
	}
	notes := []string{}
	if ns, ok := a.Store.(store.AgentNoteStore); ok {
		if rows, err := ns.RecentRunNotes(ctx, runIDs, 20); err == nil {
			for _, n := range rows {
				notes = append(notes, n.Text)
			}
		}
	}
	// CollectSignals 的入参是匿名结构，逐字段转一层。
	sigIn := make([]struct {
		Kind, Tool, Result string
		OK                 bool
	}, 0, len(steps))
	for _, s := range steps {
		sigIn = append(sigIn, struct {
			Kind, Tool, Result string
			OK                 bool
		}{s.Kind, s.Tool, s.Result, s.OK})
	}
	return agent.RenderLessons(agent.CollectSignals(sigIn, notes, len(runs)), nil)
}
