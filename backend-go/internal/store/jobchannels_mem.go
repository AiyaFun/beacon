package store

import (
	"context"
	"time"
)

// Memory 的 JobChannels 实现（单测/冒烟用，数据来自内存种子字段的最小口径）。
// 生产走 PG 实现；这里保证接口完整、行为可测（去重/水位等纯逻辑在 api 层测）。

func (m *Memory) JobAccounts(context.Context) ([]JobAccount, error)     { return nil, nil }
func (m *Memory) JobWorkspaces(context.Context) ([]JobWorkspace, error) { return nil, nil }
func (m *Memory) WorkspaceIDs(context.Context) ([]string, error)        { return nil, nil }
func (m *Memory) HotBySource(_ context.Context, source string) ([]JobHot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []JobHot
	for _, h := range m.hotItems {
		if h.Source == source {
			out = append(out, h)
		}
	}
	return out, nil
}
func (m *Memory) HotCreate(_ context.Context, rs []JobHot) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.memHotInit()
	for _, h := range rs {
		h.ID = newCUIDish()
		m.hotItems = append(m.hotItems, h)
	}
	return nil
}
func (m *Memory) HotUpdate(_ context.Context, h JobHot) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.hotItems {
		if m.hotItems[i].ID == h.ID {
			m.hotItems[i] = h
		}
	}
	return nil
}
func (m *Memory) HotDeleteIDs(_ context.Context, ids []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	keep := m.hotItems[:0]
	for _, h := range m.hotItems {
		del := false
		for _, id := range ids {
			if h.ID == id {
				del = true
			}
		}
		if !del {
			keep = append(keep, h)
		}
	}
	m.hotItems = keep
	return nil
}
func (m *Memory) HotSetLifecycle(_ context.Context, ids []string, stage string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.hotItems {
		for _, id := range ids {
			if m.hotItems[i].ID == id {
				m.hotItems[i].Lifecycle = stage
			}
		}
	}
	return nil
}
func (m *Memory) HotClearMock(_ context.Context, source string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	keep := m.hotItems[:0]
	for _, h := range m.hotItems {
		if !(h.Source == source && h.IsMock) {
			keep = append(keep, h)
		}
	}
	m.hotItems = keep
	return nil
}
func (m *Memory) HotAllNonMock(context.Context) ([]JobHot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []JobHot
	for _, h := range m.hotItems {
		if !h.IsMock {
			out = append(out, h)
		}
	}
	return out, nil
}
func (m *Memory) ClusterReplace(_ context.Context, clusters []JobCluster) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hotClusters = clusters
	return nil
}
func (m *Memory) WatchCompetitors(context.Context, string) ([]JobCompetitor, error) {
	return nil, nil
}
func (m *Memory) UpsertCrawled(context.Context, string, []JobPost) (int, error) { return 0, nil }
func (m *Memory) TouchCompetitor(context.Context, string) error                 { return nil }
func (m *Memory) PublishForBackfill(context.Context, time.Time) ([]JobPublish, error) {
	return nil, nil
}
func (m *Memory) AddSnapshot(context.Context, string, string, string, string) error { return nil }
func (m *Memory) UpdatePublishMetrics(context.Context, string, string) error        { return nil }
func (m *Memory) MemoriesByWorkspace(context.Context, string) ([]JobMemory, error)  { return nil, nil }
func (m *Memory) UpdateMemory(context.Context, string, int, float64, bool) error    { return nil }
func (m *Memory) DeleteMemories(context.Context, []string) error                    { return nil }
func (m *Memory) EnabledIntegrations(context.Context) ([]JobIntegration, error)     { return nil, nil }
func (m *Memory) TopicsByAccount(context.Context, string) ([]JobTopic, error)       { return nil, nil }
func (m *Memory) CreateJobTopics(_ context.Context, rs []JobTopic) (int, error)     { return len(rs), nil }
func (m *Memory) ClearRecommendations(context.Context, string) error                { return nil }
func (m *Memory) ReviewCandidates(context.Context, time.Time, time.Time) ([]JobPublish, error) {
	return nil, nil
}
func (m *Memory) ReviewExists(context.Context, string, string, string, string) (bool, error) {
	return false, nil
}
func (m *Memory) CreateReview(context.Context, string, string, string, string, string, bool) error {
	return nil
}
func (m *Memory) PublishByAccountSince(context.Context, string, time.Time) ([]JobPublish, error) {
	return nil, nil
}

// HasCollector（Memory）：有未吊销的 ingest 令牌即算有执行器（与 PG 的 legacy 口径同向；
// 无种子时恒 false，既有 worker 测试口径不变）。
func (m *Memory) HasCollector(_ context.Context, workspaceID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.IngestTokens {
		if t.WorkspaceID == workspaceID && !t.Revoked {
			return true, nil
		}
	}
	return false, nil
}

func (m *Memory) memHotInit() {
	if m.hotItems == nil {
		m.hotItems = []JobHot{}
	}
}
func (m *Memory) memHot(_ any) []JobHot {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]JobHot, len(m.hotItems))
	copy(out, m.hotItems)
	return out
}
