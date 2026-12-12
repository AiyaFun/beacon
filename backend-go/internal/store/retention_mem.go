package store

import (
	"context"
	"time"
)

// 内存实现：只对已建模的表计数（LlmCalls/AgentRuns/WorkflowRuns/BrowserTasks）；
// 未建模表（ReaderComment/MediaAsset 等）记 0，与 PG 同接口契约。
func (m *Memory) PurgeReaderComments(_ context.Context, _ time.Time) (int, error) { return 0, nil }
func (m *Memory) PurgeCovers(_ context.Context, _ time.Time) (int, error)         { return 0, nil }
func (m *Memory) PruneQuestions(_ context.Context, _, _ time.Time) (int, int, error) {
	return 0, 0, nil
}
func (m *Memory) PurgeParserScreenshots(_ context.Context, _ time.Time) (int, error) { return 0, nil }
func (m *Memory) PurgeScrapeRecords(_ context.Context, _ time.Time) (int, error)     { return 0, nil }
func (m *Memory) PurgeCrawlerHits(_ context.Context, _ string) (int, error)          { return 0, nil }
func (m *Memory) PurgeCitations(_ context.Context, _ time.Time) (int, error)         { return 0, nil }
func (m *Memory) PurgeAccountDeletions(_ context.Context, _ time.Time) (int, error)  { return 0, nil }

func (m *Memory) PurgeOrphanedLlmLogs(_ context.Context, cutoff time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.LlmCalls[:0]
	n := 0
	for _, r := range m.LlmCalls {
		if r.TenantID == nil && r.CreatedAt.Before(cutoff) {
			n++
			continue
		}
		kept = append(kept, r)
	}
	m.LlmCalls = kept
	return n, nil
}

func (m *Memory) CancelStaleQueued(_ context.Context, cutoff time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for id, r := range m.AgentRuns {
		if r.Status == "queued" && r.UpdatedAt.Before(cutoff) {
			r.Status = "cancelled"
			m.AgentRuns[id] = r
			n++
		}
	}
	return n, nil
}

func (m *Memory) PurgeRunLogs(_ context.Context, cutoff time.Time) (int, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := 0
	for id, r := range m.AgentRuns {
		if r.UpdatedAt.Before(cutoff) && (r.Status == "done" || r.Status == "failed" || r.Status == "cancelled") {
			delete(m.AgentRuns, id)
			a++
		}
	}
	w := 0
	for id, r := range m.WorkflowRuns {
		if r.UpdatedAt.Before(cutoff) && (r.Status == "done" || r.Status == "failed" || r.Status == "cancelled") {
			delete(m.WorkflowRuns, id)
			w++
		}
	}
	return a, w, nil
}

func (m *Memory) ExpireBrowserTasks(_ context.Context, now time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for id, t := range m.Tasks {
		if t.Status == "pending" && t.ExpiresAt.Before(now) {
			t.Status = "expired"
			m.Tasks[id] = t
			n++
		}
	}
	return n, nil
}

func (m *Memory) PurgeBrowserTasks(_ context.Context, cutoff time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for id, t := range m.Tasks {
		if t.UpdatedAt.Before(cutoff) && (t.Status == "done" || t.Status == "failed" || t.Status == "expired" || t.Status == "cancelled") {
			delete(m.Tasks, id)
			n++
		}
	}
	return n, nil
}
