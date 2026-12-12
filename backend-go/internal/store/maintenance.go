package store

import (
	"context"
	"time"
)

type Maintenance interface {
	ReleaseExpiredTasks(ctx context.Context) (released, expired, failed int, err error)
}

func (m *Memory) ReleaseExpiredTasks(_ context.Context) (int, int, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	var rel, exp, fail int
	for id, t := range m.Tasks {
		if t.Status == "pending" && now.After(t.ExpiresAt) {
			t.Status = "expired"
			exp++
		}
		if t.Status == "claimed" { // 内存版用 UpdatedAt 近似租约到期（真实租约在 PG 的 leaseUntil）
			if now.Sub(t.UpdatedAt) > 15*time.Minute {
				if t.Attempts >= 3 {
					t.Status = "failed"
					fail++
				} else {
					t.Status = "pending"
					t.ClaimedBy = ""
					rel++
				}
			}
		}
		m.Tasks[id] = t
	}
	return rel, exp, fail, nil
}
