package store

import (
	"context"
	"time"
)

func (m *Memory) GetWorkspaceConfig(_ context.Context, ws string) (string, bool, error) {
	if w, ok := m.Workspaces[ws]; ok {
		return w.AgentToolConfig, w.BrowserReadEnabled, nil
	}
	// 内存冒烟：工作区可能只在 Ingest 索引里，配置按空处理
	return "", false, nil
}
func (m *Memory) SetAgentToolConfig(_ context.Context, ws, cfg string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	w := m.Workspaces[ws]
	w.ID = ws
	w.AgentToolConfig = cfg
	m.Workspaces[ws] = w
	return nil
}
func (m *Memory) SetBrowserReadEnabled(_ context.Context, ws string, enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	w := m.Workspaces[ws]
	w.ID = ws
	w.BrowserReadEnabled = enabled
	m.Workspaces[ws] = w
	return nil
}
func (m *Memory) CancelPendingBrowserTask(_ context.Context, ws, taskID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t, ok := m.Tasks[taskID]; ok && t.Status == "pending" {
		t.Status = "cancelled"
		m.Tasks[taskID] = t
		return true, nil
	}
	return false, nil
}
func (m *Memory) GetTopic(_ context.Context, accountID, topicID string) (*Topic, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.Topics {
		if t.ID == topicID && t.AccountID == accountID {
			c := t
			return &c, nil
		}
	}
	return nil, nil
}
func (m *Memory) VoteTopic(_ context.Context, topicID, memberID, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Votes == nil {
		m.Votes = map[string]string{}
	}
	k := topicID + "|" + memberID
	if m.Votes[k] == value {
		delete(m.Votes, k)
	} else {
		m.Votes[k] = value
	}
	return nil
}
func (m *Memory) SetTopicState(_ context.Context, topicID, state string, _ *string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.Topics {
		if m.Topics[i].ID == topicID {
			m.Topics[i].State = state
		}
	}
	return nil
}
func (m *Memory) MarkInspirationUsed(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.Inspirations {
		if m.Inspirations[i].ID == id {
			m.Inspirations[i].State = "used"
		}
	}
	return nil
}
func (m *Memory) WritePreferenceMemory(_ context.Context, ws, accountID, typ, content string, confidence float64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, e := range m.Memories {
		if e.WorkspaceID == ws && e.Type == typ && e.Content == content && ((e.AccountID == nil && accountID == "") || (e.AccountID != nil && *e.AccountID == accountID)) {
			m.Memories[i].HitCount++
			m.Memories[i].Confidence += 0.2
			return nil
		}
	}
	var acc *string
	if accountID != "" {
		acc = &accountID
	}
	m.Memories = append(m.Memories, MemoryEntryRec{ID: newCUIDish(), WorkspaceID: ws, AccountID: acc, Type: typ, Content: content, Confidence: confidence, HitCount: 1, Active: true})
	return nil
}
func (m *Memory) DataGetRecord(_ context.Context, accountID, id string) (*PublishRec, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.DataRecords {
		if r.ID == id && r.AccountID == accountID {
			c := r
			return &c, nil
		}
	}
	// 与 PublishRecords（self 回填）共用底表语义：按 id 查不到时也查回填记录
	for _, r := range m.PublishRecords {
		if r.ID == id {
			return &PublishRec{ID: r.ID, AccountID: r.AccountID, Platform: r.Platform, Title: r.Title, PlatformItemID: &r.PlatformItemID, PublishedAt: r.PublishedAt, Metrics: "{}"}, nil
		}
	}
	return nil, nil
}
func (m *Memory) DataFindByItemID(_ context.Context, accountID, itemID string) (*PublishRec, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.DataRecords {
		if r.AccountID == accountID && r.PlatformItemID != nil && *r.PlatformItemID == itemID {
			c := r
			return &c, nil
		}
	}
	return nil, nil
}
func (m *Memory) DataCreateRecord(_ context.Context, rec PublishRec) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec.ID = newCUIDish()
	m.DataRecords = append(m.DataRecords, rec)
	return rec.ID, nil
}
func (m *Memory) DataUpdateRecordMetrics(_ context.Context, id, metricsJSON string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.DataRecords {
		if m.DataRecords[i].ID == id {
			m.DataRecords[i].Metrics = metricsJSON
			m.DataRecords[i].NeedsBackfill = false
		}
	}
	return nil
}
func (m *Memory) DataAttachItemID(_ context.Context, accountID, id, itemID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.DataRecords {
		if r.AccountID == accountID && r.ID != id && r.PlatformItemID != nil && *r.PlatformItemID == itemID {
			return true, nil
		}
	}
	for i := range m.DataRecords {
		if m.DataRecords[i].ID == id {
			m.DataRecords[i].PlatformItemID = &itemID
			m.DataRecords[i].NeedsBackfill = false
		}
	}
	return false, nil
}
func (m *Memory) DataAddSnapshot(_ context.Context, publishID, metricsJSON string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.SnapshotCount++
	for i := range m.DataRecords {
		if m.DataRecords[i].ID == publishID {
			m.DataRecords[i].Snapshots = append(m.DataRecords[i].Snapshots, SnapshotRec{TakenAt: time.Now(), Metrics: metricsJSON})
		}
	}
	return nil
}
func (m *Memory) DataImportOwnPost(_ context.Context, accountID, platform, title string, publishedAt *time.Time, metricsJSON string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.OwnPostCount++
	return nil
}
func (m *Memory) DataListRecords(_ context.Context, accountID string) ([]PublishRec, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []PublishRec
	for _, r := range m.DataRecords {
		if r.AccountID == accountID {
			out = append(out, r)
		}
	}
	return out, nil
}
