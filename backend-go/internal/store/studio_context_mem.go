package store

import (
	"context"
	"sort"
)

func studioTopicUsable(state string) bool {
	return state == "drafting" || state == "accepted" || state == "recommended"
}

func (m *Memory) AccountForStudio(_ context.Context, accountID string) (*StudioAccountRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ad().StudioAccounts != nil {
		if r, ok := m.ad().StudioAccounts[accountID]; ok {
			c := r
			return &c, nil
		}
	}
	// 兜底：工具账号行在场即视为账号存在（persona/fingerprint 空）。
	for _, a := range m.ad().Accounts {
		if a.ID == accountID {
			return &StudioAccountRow{ID: accountID, PersonaCard: "{}", StyleFingerprint: "{}"}, nil
		}
	}
	return nil, nil
}

func (m *Memory) DraftTopicForStudio(ctx context.Context, accountID, draftID string) (*AgentDraftRow, *StudioTopicRow, error) {
	draft, err := m.GetAgentDraft(ctx, "", draftID)
	// GetAgentDraft 按 workspace 收窄；这里按账号收窄，手动找：
	m.mu.Lock()
	defer m.mu.Unlock()
	_ = draft
	_ = err
	for _, d := range m.ad().Drafts {
		if d.ID == draftID && d.AccountID == accountID {
			c := d
			if d.TopicID != nil {
				for _, t := range m.ad().StudioTopics {
					if t.ID == *d.TopicID {
						tc := t
						return &c, &tc, nil
					}
				}
			}
			return &c, nil, nil
		}
	}
	return nil, nil, nil
}

func (m *Memory) TopicForStudio(_ context.Context, accountID, topicID string) (*StudioTopicRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.ad().StudioTopics {
		if t.ID == topicID && studioTopicUsable(t.State) {
			c := t
			return &c, nil
		}
	}
	// 工具选题行兜底（只有标题/切入角时）
	for _, t := range m.ad().Topics {
		if t.ID == topicID && t.AccountID == accountID && studioTopicUsable(t.State) {
			return &StudioTopicRow{ID: t.ID, Title: t.Title, Angle: t.Angle, State: t.State, TotalScore: t.TotalScore}, nil
		}
	}
	return nil, nil
}

func (m *Memory) BestTopicForStudio(_ context.Context, accountID string) (*StudioTopicRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rows := []StudioTopicRow{}
	for _, t := range m.ad().StudioTopics {
		if studioTopicUsable(t.State) {
			rows = append(rows, t)
		}
	}
	if len(rows) == 0 {
		for _, t := range m.ad().Topics {
			if t.AccountID == accountID && studioTopicUsable(t.State) {
				rows = append(rows, StudioTopicRow{ID: t.ID, Title: t.Title, Angle: t.Angle, State: t.State, TotalScore: t.TotalScore})
			}
		}
	}
	if len(rows) == 0 {
		return nil, nil
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].TotalScore != rows[j].TotalScore {
			return rows[i].TotalScore > rows[j].TotalScore
		}
		return rows[i].CreatedAt.After(rows[j].CreatedAt)
	})
	c := rows[0]
	return &c, nil
}

func (m *Memory) CreateDraftForTopic(_ context.Context, accountID, topicID, title, platform string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := nextAgentID("draft")
	tid := topicID
	m.ad().Drafts = append(m.ad().Drafts, AgentDraftRow{ID: id, AccountID: accountID, Title: title, Platform: platform, Status: "editing", TopicID: &tid})
	for i, t := range m.ad().StudioTopics {
		if t.ID == topicID {
			m.ad().StudioTopics[i].State = "drafting"
		}
	}
	for i, t := range m.ad().Topics {
		if t.ID == topicID {
			m.ad().Topics[i].State = "drafting"
		}
	}
	return id, nil
}

func (m *Memory) AdvisorOpinionForStudio(_ context.Context, id string) (string, string, string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ad().Opinions != nil {
		if o, ok := m.ad().Opinions[id]; ok {
			return o.PersonaName, o.Suggestion, o.Rationale, true, nil
		}
	}
	return "", "", "", false, nil
}
