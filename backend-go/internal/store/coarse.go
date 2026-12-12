package store

// 粗排取数（轮23-2）：对位 TS computeSaturation 的全局竞对标题（近 72h）与跨源簇成员数（demand 扩散广度）。

import (
	"context"
	"time"
)

type CoarseDataStore interface {
	// RecentCrawledTitles 全局 CrawledPost 近窗口标题（publishedAt 优先、为空退 crawledAt，同 TS）。
	RecentCrawledTitles(ctx context.Context, since time.Time) ([]string, error)
	// HotClusterCounts clusterId -> 成员热榜项数（demand 的 sourceCount）。
	HotClusterCounts(ctx context.Context) (map[string]int, error)
}

func (p *Postgres) RecentCrawledTitles(ctx context.Context, since time.Time) ([]string, error) {
	rows, err := p.Pool.Query(ctx, `SELECT title FROM "CrawledPost" WHERE "publishedAt">=$1 OR ("publishedAt" IS NULL AND "crawledAt">=$1)`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err == nil && t != "" {
			out = append(out, t)
		}
	}
	return out, rows.Err()
}

func (p *Postgres) HotClusterCounts(ctx context.Context) (map[string]int, error) {
	rows, err := p.Pool.Query(ctx, `SELECT "clusterId", count(*) FROM "HotItem" WHERE "clusterId" IS NOT NULL GROUP BY "clusterId"`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err == nil {
			out[id] = n
		}
	}
	return out, rows.Err()
}

func (m *Memory) RecentCrawledTitles(_ context.Context, since time.Time) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []string{}
	for _, p := range m.BattlePosts {
		if p.PublishedAt == nil || !p.PublishedAt.Before(since) {
			out = append(out, p.Title)
		}
	}
	return out, nil
}

func (m *Memory) HotClusterCounts(_ context.Context) (map[string]int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]int{}
	for _, h := range m.hotItems {
		if h.ClusterID != "" {
			out[h.ClusterID]++
		}
	}
	for _, h := range m.ad().Hot {
		if h.ClusterID != "" {
			out[h.ClusterID]++
		}
	}
	return out, nil
}
