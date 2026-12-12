package store

// 图像日用量账本（轮23-4a）：对位 lib/quota.ts imageDailySeed——LlmCallLog 中 fn='image'、非 mock、自 since 起计数。

import (
	"context"
	"time"
)

type ImageUsageStore interface {
	ImageCallsSince(ctx context.Context, tenantID string, since time.Time) (int, error)
}

func (p *Postgres) ImageCallsSince(ctx context.Context, tenantID string, since time.Time) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "LlmCallLog" WHERE "tenantId"=$1 AND mocked=false AND fn='image' AND "createdAt">=$2`, tenantID, since).Scan(&n)
	return n, err
}

func (m *Memory) ImageCallsSince(_ context.Context, tenantID string, since time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, r := range m.LlmCalls {
		if r.TenantID != nil && *r.TenantID == tenantID && !r.Mocked && r.Fn == "image" && !r.CreatedAt.Before(since) {
			n++
		}
	}
	return n, nil
}
