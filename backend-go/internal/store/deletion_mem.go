package store

import (
	"context"
	"sort"

	"iyunci.cn/beacon/internal/account"
)

// 内存实现：按已有内存态计数（契约测试播种面；未建模的表记 0，与 PG 同 key 集合）。
func (m *Memory) DeletionPlanData(_ context.Context, tenantID, memberID string) (*DeletionPlanData, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := &DeletionPlanData{Plan: "free", Counts: map[string]int{}, Others: []account.MemberLite{}}
	if m.BillingPlan != "" {
		out.Plan = m.BillingPlan
		out.PlanExpiresAt = m.BillingExpiresAt
	} else if t, ok := m.tenants[tenantID]; ok && t.Plan != "" {
		out.Plan = t.Plan
		out.PlanExpiresAt = t.ExpiresAt
	}
	members := 0
	for _, mb := range m.Members {
		if mb.TenantID != tenantID {
			continue
		}
		members++
		if mb.ID != memberID {
			out.Others = append(out.Others, account.MemberLite{ID: mb.ID, Name: mb.Name, Role: mb.Role})
		}
	}
	sort.Slice(out.Others, func(i, j int) bool { return out.Others[i].ID < out.Others[j].ID })
	out.Counts["members"] = members
	wsIDs := map[string]bool{}
	for id, w := range m.Workspaces {
		if w.TenantID == tenantID {
			wsIDs[id] = true
		}
	}
	// 会话里的工作区也算 scope（契约测试常用单工作区）。
	accounts := 0
	for _, list := range m.Accounts {
		accounts += len(list)
	}
	out.Counts["accounts"] = accounts
	out.Counts["drafts"] = len(m.Drafts)
	dv := 0
	for _, vs := range m.Versions {
		dv += len(vs)
	}
	out.Counts["draftVersions"] = dv
	out.Counts["bots"] = len(m.BotIntegrations)
	out.Counts["llmLogs"] = len(m.LlmCalls)
	out.Counts["browserTasks"] = len(m.Tasks)
	if m.AgentData != nil {
		out.Counts["topics"] = len(m.AgentData.Topics)
		out.Counts["materials"] = len(m.AgentData.Materials)
		memN := 0
		for _, r := range m.AgentData.Memories {
			_ = r
			memN++
		}
		out.Counts["memories"] = memN
		out.Counts["schedules"] = len(m.AgentData.Schedules)
		out.Counts["agentLedgers"] = len(m.AgentData.Ledger)
	}
	return out, nil
}
