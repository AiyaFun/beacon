package store

// competitors 域读面（轮9）：对位 TS competitors/page.tsx 的名单/榜单/台账取数。
// 热度口径与 lib/insight/heat.ts 同源：互动总量（赞+评+藏+转，只累计采到的项），
// 算不出给 -1 排最后，不把「没采到」混进「互动最少」。
// 未迁：窗口增长（PostMetricSnapshot 现算）、同行读者原声、趋势快照——见 API 层 unmigrated 标注。

import (
	"context"
	"sort"
	"time"
)

type CompWatchRow struct {
	WatchID, CompetitorID, Name, Handle, Platform string
	Followers                                     int
	Avatar, Label                                 *string
	LastCrawledAt                                 *time.Time
	AddedAt                                       time.Time
}

type CompPostLite struct {
	ID, CompetitorID string
	PublishedAt      *time.Time
	Metrics          string
}

type CompPostFull struct {
	ID, CompetitorID, Platform, Title string
	URL                               *string
	PublishedAt                       *time.Time
	Metrics                           string
}

type CollectionRunRow struct {
	WorkspaceID, Scope, Platform, TargetName, Channel string
	RanAt                                             time.Time
	CoveredFrom, CoveredTo                            *time.Time
	Items, Created, Updated                           int
	Note                                              *string
}

type CompetitorsReadStore interface {
	CompWatchFull(ctx context.Context, workspaceID string) ([]CompWatchRow, error)
	CompPostsLite(ctx context.Context, competitorIDs []string) ([]CompPostLite, error)
	CompPostsByIDs(ctx context.Context, ids []string) ([]CompPostFull, error)
	// CompPostsForAdvisor 订阅竞对近期作品（发布时间倒序、上限 take；供 advisor 竞对席专属数据块）。
	CompPostsForAdvisor(ctx context.Context, workspaceID string, take int) ([]CompPostFull, error)
	CompCollectionRuns(ctx context.Context, workspaceID, scope string, take int) ([]CollectionRunRow, error)
}

func (p *Postgres) CompWatchFull(ctx context.Context, workspaceID string) ([]CompWatchRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT w.id,c.id,c.name,c.handle,c.platform,c.followers,c.avatar,c."lastCrawledAt",w.label,w."addedAt" FROM "WatchlistItem" w JOIN "CompetitorAccount" c ON c.id=w."competitorId" WHERE w."workspaceId"=$1 ORDER BY w."addedAt" DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CompWatchRow
	for rows.Next() {
		var r CompWatchRow
		if err := rows.Scan(&r.WatchID, &r.CompetitorID, &r.Name, &r.Handle, &r.Platform, &r.Followers, &r.Avatar, &r.LastCrawledAt, &r.Label, &r.AddedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) CompPostsLite(ctx context.Context, competitorIDs []string) ([]CompPostLite, error) {
	if len(competitorIDs) == 0 {
		return nil, nil
	}
	rows, err := p.Pool.Query(ctx, `SELECT id,"competitorId","publishedAt",metrics::text FROM "CrawledPost" WHERE "competitorId"=ANY($1::text[]) ORDER BY "publishedAt" DESC`, competitorIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CompPostLite
	for rows.Next() {
		var r CompPostLite
		if err := rows.Scan(&r.ID, &r.CompetitorID, &r.PublishedAt, &r.Metrics); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) CompPostsByIDs(ctx context.Context, ids []string) ([]CompPostFull, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := p.Pool.Query(ctx, `SELECT id,"competitorId",platform,title,url,"publishedAt",metrics::text FROM "CrawledPost" WHERE id=ANY($1::text[])`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CompPostFull
	for rows.Next() {
		var r CompPostFull
		if err := rows.Scan(&r.ID, &r.CompetitorID, &r.Platform, &r.Title, &r.URL, &r.PublishedAt, &r.Metrics); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) CompCollectionRuns(ctx context.Context, workspaceID, scope string, take int) ([]CollectionRunRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT "workspaceId",scope,platform,"targetName",channel,"ranAt","coveredFrom","coveredTo",items,created,updated,note FROM "CollectionRun" WHERE "workspaceId"=$1 AND scope=$2 ORDER BY "ranAt" DESC LIMIT $3`, workspaceID, scope, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CollectionRunRow
	for rows.Next() {
		var r CollectionRunRow
		if err := rows.Scan(&r.WorkspaceID, &r.Scope, &r.Platform, &r.TargetName, &r.Channel, &r.RanAt, &r.CoveredFrom, &r.CoveredTo, &r.Items, &r.Created, &r.Updated, &r.Note); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ── Memory ──

func (m *Memory) CompWatchFull(_ context.Context, workspaceID string) ([]CompWatchRow, error) {
	if m.AgentData == nil {
		return nil, nil
	}
	var out []CompWatchRow
	for _, w := range m.AgentData.Watch {
		if w.WorkspaceID == workspaceID {
			// Memory 的 AgentWatchRow 无 followers/avatar/lastCrawled（测试种子范围），如实给零值。
			out = append(out, CompWatchRow{WatchID: w.WatchID, CompetitorID: w.CompetitorID, Name: w.Name, Handle: w.Handle, Platform: w.Platform, Label: w.Label})
		}
	}
	return out, nil
}

func (m *Memory) CompPostsLite(_ context.Context, competitorIDs []string) ([]CompPostLite, error) {
	want := map[string]bool{}
	for _, id := range competitorIDs {
		want[id] = true
	}
	var out []CompPostLite
	for _, p := range m.BattlePosts {
		if want[p.CompetitorID] {
			out = append(out, CompPostLite{ID: p.ID, CompetitorID: p.CompetitorID, PublishedAt: p.PublishedAt, Metrics: p.Metrics})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].PublishedAt == nil {
			return false
		}
		if out[j].PublishedAt == nil {
			return true
		}
		return out[i].PublishedAt.After(*out[j].PublishedAt)
	})
	return out, nil
}

func (m *Memory) CompPostsByIDs(_ context.Context, ids []string) ([]CompPostFull, error) {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var out []CompPostFull
	for _, p := range m.BattlePosts {
		if want[p.ID] {
			out = append(out, CompPostFull{ID: p.ID, CompetitorID: p.CompetitorID, Platform: p.Platform, Title: p.Title, URL: p.URL, PublishedAt: p.PublishedAt, Metrics: p.Metrics})
		}
	}
	return out, nil
}

func (p *Postgres) CompPostsForAdvisor(ctx context.Context, workspaceID string, take int) ([]CompPostFull, error) {
	rows, err := p.Pool.Query(ctx, `SELECT p.id,p."competitorId",p.platform,p.title,p."publishedAt",p.metrics::text FROM "CrawledPost" p JOIN "WatchlistItem" w ON w."competitorId"=p."competitorId" WHERE w."workspaceId"=$1 ORDER BY p."publishedAt" DESC LIMIT $2`, workspaceID, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CompPostFull
	for rows.Next() {
		var r CompPostFull
		if err := rows.Scan(&r.ID, &r.CompetitorID, &r.Platform, &r.Title, &r.PublishedAt, &r.Metrics); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (m *Memory) CompPostsForAdvisor(_ context.Context, workspaceID string, take int) ([]CompPostFull, error) {
	watch := map[string]bool{}
	if m.AgentData != nil {
		for _, w := range m.AgentData.Watch {
			if w.WorkspaceID == workspaceID {
				watch[w.CompetitorID] = true
			}
		}
	}
	var out []CompPostFull
	for _, p := range m.BattlePosts {
		if watch[p.CompetitorID] {
			out = append(out, CompPostFull{ID: p.ID, CompetitorID: p.CompetitorID, Platform: p.Platform, Title: p.Title, PublishedAt: p.PublishedAt, Metrics: p.Metrics})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].PublishedAt == nil {
			return false
		}
		if out[j].PublishedAt == nil {
			return true
		}
		return out[i].PublishedAt.After(*out[j].PublishedAt)
	})
	if len(out) > take {
		out = out[:take]
	}
	return out, nil
}

func (m *Memory) CompCollectionRuns(_ context.Context, workspaceID, scope string, take int) ([]CollectionRunRow, error) {
	var out []CollectionRunRow
	for _, r := range m.CollectionRuns {
		if r.WorkspaceID == workspaceID && r.Scope == scope {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RanAt.After(out[j].RanAt) })
	if len(out) > take {
		out = out[:take]
	}
	return out, nil
}
