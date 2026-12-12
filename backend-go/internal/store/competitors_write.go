package store

import (
	"context"
	"time"
)

// competitors 写面（轮12）：对位 competitors/actions.ts 的加/删订阅。
// 竞对档案全局共享（platform+handle 唯一），订阅是工作区关系；删只删关系不删档案与作品。

type CompWriteStore interface {
	CompUpsertNamed(ctx context.Context, platform, handle, name string) (id string, lastCrawledAt *time.Time, err error)
	CompWatchUpsertLabel(ctx context.Context, workspaceID, competitorID string, label *string) error
	CompWatchRemove(ctx context.Context, workspaceID, watchItemID string) (bool, error)
	CompPostCount(ctx context.Context, competitorID string) (int, error)
	CompWatchTarget(ctx context.Context, workspaceID, competitorID string) (platform, handle string, found bool, err error)
}

func (p *Postgres) CompUpsertNamed(ctx context.Context, platform, handle, name string) (string, *time.Time, error) {
	var id string
	var last *time.Time
	err := p.Pool.QueryRow(ctx, `INSERT INTO "CompetitorAccount" (id,platform,handle,name) VALUES ($1,$2,$3,$4) ON CONFLICT (platform,handle) DO UPDATE SET handle=EXCLUDED.handle RETURNING id,"lastCrawledAt"`, newCUIDish(), platform, handle, name).Scan(&id, &last)
	return id, last, err
}

func (p *Postgres) CompWatchUpsertLabel(ctx context.Context, workspaceID, competitorID string, label *string) error {
	_, err := p.Pool.Exec(ctx, `INSERT INTO "WatchlistItem" (id,"workspaceId","competitorId",label) VALUES ($1,$2,$3,$4) ON CONFLICT ("workspaceId","competitorId") DO UPDATE SET label=EXCLUDED.label`, newCUIDish(), workspaceID, competitorID, label)
	return err
}

func (p *Postgres) CompWatchRemove(ctx context.Context, workspaceID, watchItemID string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `DELETE FROM "WatchlistItem" WHERE id=$1 AND "workspaceId"=$2`, watchItemID, workspaceID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (p *Postgres) CompPostCount(ctx context.Context, competitorID string) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "CrawledPost" WHERE "competitorId"=$1`, competitorID).Scan(&n)
	return n, err
}

func (p *Postgres) CompWatchTarget(ctx context.Context, workspaceID, competitorID string) (string, string, bool, error) {
	var platform, handle string
	err := p.Pool.QueryRow(ctx, `SELECT c.platform,c.handle FROM "WatchlistItem" w JOIN "CompetitorAccount" c ON c.id=w."competitorId" WHERE w."workspaceId"=$1 AND w."competitorId"=$2`, workspaceID, competitorID).Scan(&platform, &handle)
	if err != nil {
		return "", "", false, nil
	}
	return platform, handle, true, nil
}

func (m *Memory) CompUpsertNamed(_ context.Context, platform, handle, name string) (string, *time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.competitorsByKey == nil {
		m.competitorsByKey = map[string]*memCompetitor{}
	}
	for _, mc := range m.competitorsByKey {
		if mc.Platform == platform && mc.Handle == handle {
			return mc.ID, nil, nil
		}
	}
	id := newCUIDish()
	m.competitorsByKey[platform+"|"+handle] = &memCompetitor{ID: id, Platform: platform, Handle: handle, Name: name, Posts: map[string]IngestPost{}}
	return id, nil, nil
}

func (m *Memory) CompWatchUpsertLabel(_ context.Context, workspaceID, competitorID string, label *string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.watch == nil {
		m.watch = map[string]bool{}
	}
	m.watch[workspaceID+"/"+competitorID] = true
	if m.AgentData == nil {
		m.AgentData = &AgentDataState{}
	}
	// 同步读面（AgentData.Watch）：已有则更新 label，没有则补一行（名字从竞对表取）
	name, plat, handle := competitorID, "", ""
	for _, mc := range m.competitorsByKey {
		if mc.ID == competitorID {
			name, plat, handle = mc.Name, mc.Platform, mc.Handle
		}
	}
	for i := range m.AgentData.Watch {
		if m.AgentData.Watch[i].WorkspaceID == workspaceID && m.AgentData.Watch[i].CompetitorID == competitorID {
			m.AgentData.Watch[i].Label = label
			return nil
		}
	}
	m.AgentData.Watch = append(m.AgentData.Watch, AgentWatchRow{WorkspaceID: workspaceID, AgentCompetitorRow: AgentCompetitorRow{WatchID: newCUIDish(), CompetitorID: competitorID, Name: name, Platform: plat, Handle: handle, Label: label}})
	return nil
}

func (m *Memory) CompWatchRemove(_ context.Context, workspaceID, watchItemID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.AgentData == nil {
		return false, nil
	}
	for i := range m.AgentData.Watch {
		if m.AgentData.Watch[i].WorkspaceID == workspaceID && m.AgentData.Watch[i].WatchID == watchItemID {
			compID := m.AgentData.Watch[i].CompetitorID
			m.AgentData.Watch = append(m.AgentData.Watch[:i], m.AgentData.Watch[i+1:]...)
			delete(m.watch, workspaceID+"/"+compID)
			return true, nil
		}
	}
	return false, nil
}

func (m *Memory) CompPostCount(_ context.Context, competitorID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, p := range m.BattlePosts {
		if p.CompetitorID == competitorID {
			n++
		}
	}
	return n, nil
}

func (m *Memory) CompWatchTarget(_ context.Context, workspaceID, competitorID string) (string, string, bool, error) {
	rows, err := m.CompWatchFull(context.Background(), workspaceID)
	if err != nil {
		return "", "", false, err
	}
	for _, r := range rows {
		if r.CompetitorID == competitorID {
			return r.Platform, r.Handle, true, nil
		}
	}
	return "", "", false, nil
}
