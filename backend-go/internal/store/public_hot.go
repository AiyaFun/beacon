package store

// 公开页读面（/hotlists、/topics-today 的 Go SSR 数据源）：只读 HotItem/TopicCluster，
// 口径对位 TS (public) 两页的 prisma 查询。不写库、不打模型。

import (
	"context"
	"time"
)

type PublicHotItem struct {
	ID, Source, Title, URL, Lifecycle string
	Rank                              int
	Heat                              float64
	IsMock                            bool
	FetchedAt                         time.Time
}

type PublicCluster struct {
	ID, Title, Summary, Sources, Lifecycle string
	Heat                                   float64
}

type PublicHotStore interface {
	// PublicHotItems 全部热榜条目，按 source、rank 排序（页面侧再按源截断）。
	PublicHotItems(ctx context.Context) ([]PublicHotItem, error)
	// PublicTopClusters 非敏感话题簇，按热度取前 limit 条。
	PublicTopClusters(ctx context.Context, limit int) ([]PublicCluster, error)
}

func (p *Postgres) PublicHotItems(ctx context.Context) ([]PublicHotItem, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id, source, rank, title, url, heat, "isMock", lifecycle, "fetchedAt" FROM "HotItem" ORDER BY source ASC, rank ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PublicHotItem
	for rows.Next() {
		var it PublicHotItem
		var url, life *string
		if err := rows.Scan(&it.ID, &it.Source, &it.Rank, &it.Title, &url, &it.Heat, &it.IsMock, &life, &it.FetchedAt); err != nil {
			return nil, err
		}
		if url != nil {
			it.URL = *url
		}
		if life != nil {
			it.Lifecycle = *life
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (p *Postgres) PublicTopClusters(ctx context.Context, limit int) ([]PublicCluster, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id, title, summary, sources, heat, lifecycle FROM "TopicCluster" WHERE "isSensitive"=false ORDER BY heat DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PublicCluster
	for rows.Next() {
		var c PublicCluster
		var sum *string
		if err := rows.Scan(&c.ID, &c.Title, &sum, &c.Sources, &c.Heat, &c.Lifecycle); err != nil {
			return nil, err
		}
		if sum != nil {
			c.Summary = *sum
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (m *Memory) PublicHotItems(_ context.Context) ([]PublicHotItem, error) {
	return nil, nil
}

func (m *Memory) PublicTopClusters(_ context.Context, _ int) ([]PublicCluster, error) {
	return nil, nil
}
