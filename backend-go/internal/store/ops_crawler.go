package store

import (
	"context"
	"time"
)

// CrawlerHitRow 是 AiCrawlerHit 一行（只取健康板聚合需要的列）。
type CrawlerHitRow struct {
	Agent, Purpose, Day string
	Count               int
	LastAt              time.Time
}

// OpsCrawlerHits 取 day >= cutoffDay（北京时间 YYYY-MM-DD 字符串比较）以来的
// 全部爬虫命中行，聚合在 api 层（与 TS crawlerSummary 同口径）。
func (p *Postgres) OpsCrawlerHits(ctx context.Context, cutoffDay string) ([]CrawlerHitRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT agent,purpose,day,count,"lastAt" FROM "AiCrawlerHit" WHERE day >= $1 ORDER BY count DESC, "lastAt" DESC LIMIT 5000`, cutoffDay)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CrawlerHitRow{}
	for rows.Next() {
		var r CrawlerHitRow
		if err := rows.Scan(&r.Agent, &r.Purpose, &r.Day, &r.Count, &r.LastAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (m *Memory) OpsCrawlerHits(_ context.Context, cutoffDay string) ([]CrawlerHitRow, error) {
	out := []CrawlerHitRow{}
	for _, r := range m.CrawlerHitsSeed {
		if r.Day >= cutoffDay {
			out = append(out, r)
		}
	}
	return out, nil
}
