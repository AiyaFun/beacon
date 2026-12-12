package store

import "context"

// Memory 注销执行：清当前租户/工作区在内存态里的数据（测试租户演练用）。
func (m *Memory) ExecuteDeletion(_ context.Context, tenantID, workspaceID, accountID, memberID string) (map[string]int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	counts := map[string]int{}
	if m.AgentData != nil {
		before := len(m.AgentData.Topics)
		kept := m.AgentData.Topics[:0]
		for _, t := range m.AgentData.Topics {
			if t.AccountID != accountID {
				kept = append(kept, t)
			}
		}
		m.AgentData.Topics = kept
		counts["topics"] = before - len(kept)
	}
	before := len(m.Drafts)
	keptD := m.Drafts[:0]
	for _, d := range m.Drafts {
		if d.AccountID != accountID {
			keptD = append(keptD, d)
		} else {
			delete(m.Versions, d.ID)
		}
	}
	m.Drafts = keptD
	counts["drafts"] = before - len(keptD)
	delete(m.Sessions, memberID)
	for tok, s := range m.Sessions {
		if s.TenantID == tenantID {
			delete(m.Sessions, tok)
			counts["sessions"]++
		}
	}
	_ = workspaceID
	return counts, nil
}
