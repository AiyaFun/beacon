package store

import (
	"context"
	"sort"
	"time"
)

func (m *Memory) agentRunMaps() {
	if m.AgentRuns == nil {
		m.AgentRuns = map[string]AgentRunRecord{}
	}
	if m.AgentSteps == nil {
		m.AgentSteps = map[string][]AgentStepRecord{}
	}
}

func applyAgentPatch(r *AgentRunRecord, p AgentRunPatch) {
	if p.Messages != nil {
		r.Messages = *p.Messages
	}
	if p.ClearPending {
		r.Pending = nil
	} else if p.Pending != nil {
		r.Pending = p.Pending
	}
	if p.ClearWaitingOn {
		r.WaitingOn = nil
	} else if p.WaitingOn != nil {
		r.WaitingOn = p.WaitingOn
	}
	if p.ClearAnswer {
		r.Answer = nil
	} else if p.Answer != nil {
		r.Answer = p.Answer
	}
	if p.ClearError {
		r.Error = nil
	} else if p.Error != nil {
		r.Error = p.Error
	}
	if p.ClearLease {
		r.LeaseUntil = nil
	} else if p.LeaseUntil != nil {
		r.LeaseUntil = p.LeaseUntil
	}
	if p.ClearQuotaResumeAt {
		r.QuotaResumeAt = nil
	} else if p.QuotaResumeAt != nil {
		r.QuotaResumeAt = p.QuotaResumeAt
	}
	if p.Steps != nil {
		r.Steps = *p.Steps
	}
	if p.Rounds != nil {
		r.Rounds = *p.Rounds
	}
	if p.Episode != nil {
		r.Episode = *p.Episode
	}
	if p.CallBudget != nil {
		r.CallBudget = *p.CallBudget
	}
}

func (m *Memory) CreateAgentRun(_ context.Context, rec AgentRunRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.agentRunMaps()
	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = time.Now()
	}
	rec.UpdatedAt = rec.CreatedAt
	m.AgentRuns[rec.ID] = rec
	return nil
}

func (m *Memory) GetAgentRun(_ context.Context, workspaceID, id string) (*AgentRunRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.agentRunMaps()
	r, ok := m.AgentRuns[id]
	if !ok || r.WorkspaceID != workspaceID {
		return nil, nil
	}
	c := r
	return &c, nil
}

func (m *Memory) GetAgentRunByID(_ context.Context, id string) (*AgentRunRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.agentRunMaps()
	r, ok := m.AgentRuns[id]
	if !ok {
		return nil, nil
	}
	c := r
	return &c, nil
}

func (m *Memory) ListAgentRuns(_ context.Context, workspaceID string, limit int) ([]AgentRunRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.agentRunMaps()
	out := []AgentRunRecord{}
	for _, r := range m.AgentRuns {
		if r.WorkspaceID == workspaceID {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Memory) TransitionAgentRun(_ context.Context, id string, from []string, to string, patch AgentRunPatch) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.agentRunMaps()
	r, ok := m.AgentRuns[id]
	if !ok {
		return false, nil
	}
	hit := false
	for _, f := range from {
		if r.Status == f {
			hit = true
		}
	}
	if !hit {
		return false, nil
	}
	r.Status = to
	applyAgentPatch(&r, patch)
	r.UpdatedAt = time.Now()
	m.AgentRuns[id] = r
	return true, nil
}

func (m *Memory) PatchAgentRun(_ context.Context, id, expectStatus string, patch AgentRunPatch) (bool, error) {
	return m.TransitionAgentRun(context.Background(), id, []string{expectStatus}, expectStatus, patch)
}

func (m *Memory) AppendAgentStep(_ context.Context, step AgentStepRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.agentRunMaps()
	r, ok := m.AgentRuns[step.RunID]
	if !ok {
		return nil
	}
	if step.Seq <= 0 {
		step.Seq = r.Steps + 1
	}
	m.AgentSteps[step.RunID] = append(m.AgentSteps[step.RunID], step)
	if step.Seq > r.Steps {
		r.Steps = step.Seq
	}
	r.UpdatedAt = time.Now()
	m.AgentRuns[step.RunID] = r
	return nil
}

func (m *Memory) ListAgentSteps(_ context.Context, runID string) ([]AgentStepRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.agentRunMaps()
	out := append([]AgentStepRecord{}, m.AgentSteps[runID]...)
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out, nil
}

func (m *Memory) CountAgentSteps(_ context.Context, runID, kind, tool string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.agentRunMaps()
	n := 0
	for _, s := range m.AgentSteps[runID] {
		if (kind == "" || s.Kind == kind) && (tool == "" || s.Tool == tool) {
			n++
		}
	}
	return n, nil
}

func (m *Memory) CountAgentRunsByStatus(_ context.Context, workspaceID, status string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.agentRunMaps()
	n := 0
	for _, r := range m.AgentRuns {
		if r.WorkspaceID == workspaceID && r.Status == status {
			n++
		}
	}
	return n, nil
}

func (m *Memory) ListAgentRunsWaitingOn(_ context.Context, token string) ([]AgentRunRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.agentRunMaps()
	out := []AgentRunRecord{}
	for _, r := range m.AgentRuns {
		if r.Status == "waiting_browser" && r.WaitingOn != nil && *r.WaitingOn == token {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (m *Memory) ClaimAgentLease(_ context.Context, id string, now time.Time, leaseUntil time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.agentRunMaps()
	r, ok := m.AgentRuns[id]
	if !ok || r.Status != "running" {
		return false, nil
	}
	if r.LeaseUntil != nil && !r.LeaseUntil.Before(now) {
		return false, nil
	}
	r.LeaseUntil = &leaseUntil
	r.UpdatedAt = now
	m.AgentRuns[id] = r
	return true, nil
}

func (m *Memory) ListAgentRunsByStatus(_ context.Context, status string, limit int) ([]AgentRunRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []AgentRunRecord{}
	for _, r := range m.AgentRuns {
		if r.Status == status {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Memory) ClaimPendingCall(_ context.Context, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.AgentRuns[id]
	if !ok || r.Status != "awaiting_confirm" || r.Pending == nil || *r.Pending == "" {
		return false, nil
	}
	r.Pending = nil
	m.AgentRuns[id] = r
	return true, nil
}
