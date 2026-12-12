package store

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"
)

// onboarding 写面取数/落库（轮11）：对位 onboarding/actions.ts。
// 主页认领（CreatorAccount 升级/新建）、建议竞对（标题含赛道词计数）、订阅（upsert+watchlist）、
// 八源就绪度取数（loadReadiness 的 count/轻量 select，不进 LLM 不发网络）。

type OnbAccount struct {
	ID, WorkspaceID, Name, Platform, Handle, Status string
}

type SuggestRow struct {
	ID, Platform, Name, Handle string
	Posts                      int
}

type OwnWork struct {
	Platform    string
	PublishedAt time.Time
	Views       float64
}

type ReadinessFacts struct {
	CompetitorCount  int
	PostsByPlatform  map[string]int
	CrossClusters    int
	OwnWorks         []OwnWork
	MaterialCount    int
	InspirationCount int
	HotItemCount     int
}

type OnboardingStore interface {
	OnbAccountByID(ctx context.Context, id string) (*OnbAccount, error)
	OnbClaimUpdate(ctx context.Context, id, platform, handle, name string) error
	OnbSetAccountPlatform(ctx context.Context, id, platform string) error
	OnbFindAccount(ctx context.Context, workspaceID, platform, handle string) (*OnbAccount, error)
	OnbCreateAccount(ctx context.Context, workspaceID, name, platform, handle, personaCard string) (string, error)
	OnbSuggest(ctx context.Context, workspaceID, niche string) ([]SuggestRow, error)
	OnbUpsertCompetitor(ctx context.Context, platform, handle string) (string, string, error)
	OnbCompetitorByID(ctx context.Context, id string) (*SuggestRow, error)
	OnbWatchAdd(ctx context.Context, workspaceID, competitorID string) error
	OnbReadinessFacts(ctx context.Context, workspaceID, accountID string, since time.Time) (*ReadinessFacts, error)
}

func (p *Postgres) OnbAccountByID(ctx context.Context, id string) (*OnbAccount, error) {
	var a OnbAccount
	err := p.Pool.QueryRow(ctx, `SELECT id,"workspaceId",COALESCE(name,''),COALESCE(platform,''),COALESCE(handle,''),COALESCE(status,'') FROM "CreatorAccount" WHERE id=$1`, id).Scan(&a.ID, &a.WorkspaceID, &a.Name, &a.Platform, &a.Handle, &a.Status)
	if err != nil {
		return nil, nil
	}
	return &a, nil
}

func (p *Postgres) OnbClaimUpdate(ctx context.Context, id, platform, handle, name string) error {
	if name != "" {
		_, err := p.Pool.Exec(ctx, `UPDATE "CreatorAccount" SET platform=$1,handle=$2,name=$3 WHERE id=$4`, platform, handle, name, id)
		return err
	}
	_, err := p.Pool.Exec(ctx, `UPDATE "CreatorAccount" SET platform=$1,handle=$2 WHERE id=$3`, platform, handle, id)
	return err
}

func (p *Postgres) OnbSetAccountPlatform(ctx context.Context, id, platform string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "CreatorAccount" SET platform=$1 WHERE id=$2`, platform, id)
	return err
}

func (p *Postgres) OnbFindAccount(ctx context.Context, workspaceID, platform, handle string) (*OnbAccount, error) {
	var a OnbAccount
	err := p.Pool.QueryRow(ctx, `SELECT id,"workspaceId",COALESCE(name,''),COALESCE(platform,''),COALESCE(handle,''),COALESCE(status,'') FROM "CreatorAccount" WHERE "workspaceId"=$1 AND platform=$2 AND handle=$3 AND status='active'`, workspaceID, platform, handle).Scan(&a.ID, &a.WorkspaceID, &a.Name, &a.Platform, &a.Handle, &a.Status)
	if err != nil {
		return nil, nil
	}
	return &a, nil
}

func (p *Postgres) OnbCreateAccount(ctx context.Context, workspaceID, name, platform, handle, personaCard string) (string, error) {
	id := newCUIDish()
	_, err := p.Pool.Exec(ctx, `INSERT INTO "CreatorAccount" (id,"workspaceId",name,platform,handle,"personaCard","styleFingerprint",status) VALUES ($1,$2,$3,$4,$5,$6,'{"voice":[],"format":[],"topic":[]}','active')`, id, workspaceID, name, platform, handle, personaCard)
	if err != nil {
		return "", err
	}
	return id, nil
}

func (p *Postgres) OnbSuggest(ctx context.Context, workspaceID, niche string) ([]SuggestRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT "competitorId" FROM "CrawledPost" WHERE title LIKE '%'||$1||'%' ORDER BY "publishedAt" DESC NULLS LAST LIMIT 300`, niche)
	if err != nil {
		return nil, err
	}
	count := map[string]int{}
	for rows.Next() {
		var cid string
		if err := rows.Scan(&cid); err == nil {
			count[cid]++
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	type kv struct {
		id string
		n  int
	}
	var pairs []kv
	for id, n := range count {
		pairs = append(pairs, kv{id, n})
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].n > pairs[j].n })
	if len(pairs) > 6 {
		pairs = pairs[:6]
	}
	out := []SuggestRow{}
	for _, pr := range pairs {
		// 已订阅的不再建议
		var watched int
		_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "WatchlistItem" WHERE "workspaceId"=$1 AND "competitorId"=$2`, workspaceID, pr.id).Scan(&watched)
		if watched > 0 {
			continue
		}
		var c SuggestRow
		err := p.Pool.QueryRow(ctx, `SELECT id,platform,COALESCE(name,''),COALESCE(handle,'') FROM "CompetitorAccount" WHERE id=$1`, pr.id).Scan(&c.ID, &c.Platform, &c.Name, &c.Handle)
		if err == nil {
			c.Posts = pr.n
			out = append(out, c)
		}
	}
	return out, nil
}

func (p *Postgres) OnbUpsertCompetitor(ctx context.Context, platform, handle string) (string, string, error) {
	var id, name string
	err := p.Pool.QueryRow(ctx, `INSERT INTO "CompetitorAccount" (id,platform,handle,name) VALUES ($1,$2,$3,$3) ON CONFLICT (platform,handle) DO UPDATE SET handle=EXCLUDED.handle RETURNING id,name`, newCUIDish(), platform, handle).Scan(&id, &name)
	return id, name, err
}

func (p *Postgres) OnbCompetitorByID(ctx context.Context, id string) (*SuggestRow, error) {
	var c SuggestRow
	err := p.Pool.QueryRow(ctx, `SELECT id,platform,COALESCE(name,''),COALESCE(handle,'') FROM "CompetitorAccount" WHERE id=$1`, id).Scan(&c.ID, &c.Platform, &c.Name, &c.Handle)
	if err != nil {
		return nil, nil
	}
	return &c, nil
}

func (p *Postgres) OnbWatchAdd(ctx context.Context, workspaceID, competitorID string) error {
	_, err := p.Pool.Exec(ctx, `INSERT INTO "WatchlistItem" (id,"workspaceId","competitorId") VALUES ($1,$2,$3) ON CONFLICT ("workspaceId","competitorId") DO NOTHING`, newCUIDish(), workspaceID, competitorID)
	return err
}

func viewsOf(metrics string) float64 {
	var m map[string]any
	if metrics == "" || json.Unmarshal([]byte(metrics), &m) != nil {
		return 0
	}
	if v, ok := m["views"].(float64); ok {
		return v
	}
	return 0
}

func (p *Postgres) OnbReadinessFacts(ctx context.Context, workspaceID, accountID string, since time.Time) (*ReadinessFacts, error) {
	f := &ReadinessFacts{PostsByPlatform: map[string]int{}}
	_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "WatchlistItem" WHERE "workspaceId"=$1`, workspaceID).Scan(&f.CompetitorCount)
	rows, err := p.Pool.Query(ctx, `SELECT cp.platform FROM "CrawledPost" cp JOIN "WatchlistItem" w ON w."competitorId"=cp."competitorId" WHERE w."workspaceId"=$1 AND (cp."publishedAt">=$2 OR (cp."publishedAt" IS NULL AND cp."crawledAt">=$2))`, workspaceID, since)
	if err == nil {
		for rows.Next() {
			var pl string
			if err := rows.Scan(&pl); err == nil {
				f.PostsByPlatform[pl]++
			}
		}
		rows.Close()
	}
	crows, err := p.Pool.Query(ctx, `SELECT COALESCE(sources,'') FROM "TopicCluster" WHERE "isSensitive"=false LIMIT 30`)
	if err == nil {
		for crows.Next() {
			var raw string
			if err := crows.Scan(&raw); err != nil {
				continue
			}
			var srcs []string
			_ = json.Unmarshal([]byte(raw), &srcs)
			set := map[string]bool{}
			for _, s := range srcs {
				set[s] = true
			}
			if len(set) >= 2 {
				f.CrossClusters++
			}
		}
		crows.Close()
	}
	// OwnWorks 正规扫一遍两表
	f.OwnWorks = []OwnWork{}
	for _, tbl := range []string{"PublishRecord", "OwnPost"} {
		rrows, err := p.Pool.Query(ctx, `SELECT platform,"publishedAt",COALESCE(metrics,'{}')::text FROM "`+tbl+`" WHERE "accountId"=$1 AND "publishedAt" IS NOT NULL ORDER BY "publishedAt" DESC LIMIT 120`, accountID)
		if err != nil {
			continue
		}
		for rrows.Next() {
			var w OwnWork
			var metrics string
			if err := rrows.Scan(&w.Platform, &w.PublishedAt, &metrics); err == nil {
				w.Views = viewsOf(metrics)
				f.OwnWorks = append(f.OwnWorks, w)
			}
		}
		rrows.Close()
	}
	_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "Material" WHERE "accountId"=$1`, accountID).Scan(&f.MaterialCount)
	_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "InspirationItem" WHERE "workspaceId"=$1 AND state='open' AND ("accountId" IS NULL OR "accountId"=$2)`, workspaceID, accountID).Scan(&f.InspirationCount)
	_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "HotItem" WHERE "isMock"=false`).Scan(&f.HotItemCount)
	return f, nil
}

// ── Memory ──

func (m *Memory) onbAccounts() []Account {
	var out []Account
	for _, accs := range m.Accounts {
		out = append(out, accs...)
	}
	return out
}

func (m *Memory) OnbAccountByID(_ context.Context, id string) (*OnbAccount, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.onbAccounts() {
		if a.ID == id {
			ws := ""
			for w, accs := range m.Accounts {
				for _, x := range accs {
					if x.ID == id {
						ws = w
					}
				}
			}
			return &OnbAccount{ID: a.ID, WorkspaceID: ws, Name: a.Name, Platform: a.Platform, Handle: a.Handle, Status: a.Status}, nil
		}
	}
	return nil, nil
}

func (m *Memory) onbUpdateAccount(id string, fn func(*Account)) {
	for w, accs := range m.Accounts {
		for i := range accs {
			if accs[i].ID == id {
				fn(&accs[i])
				m.Accounts[w] = accs
				return
			}
		}
	}
}

func (m *Memory) OnbClaimUpdate(_ context.Context, id, platform, handle, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onbUpdateAccount(id, func(a *Account) {
		a.Platform = platform
		a.Handle = handle
		if name != "" {
			a.Name = name
		}
	})
	return nil
}

func (m *Memory) OnbSetAccountPlatform(_ context.Context, id, platform string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onbUpdateAccount(id, func(a *Account) { a.Platform = platform })
	return nil
}

func (m *Memory) OnbFindAccount(_ context.Context, workspaceID, platform, handle string) (*OnbAccount, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.Accounts[workspaceID] {
		if a.Platform == platform && a.Handle == handle && a.Status == "active" {
			return &OnbAccount{ID: a.ID, WorkspaceID: workspaceID, Name: a.Name, Platform: a.Platform, Handle: a.Handle, Status: a.Status}, nil
		}
	}
	return nil, nil
}

func (m *Memory) OnbCreateAccount(_ context.Context, workspaceID, name, platform, handle, personaCard string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := newCUIDish()
	m.Accounts[workspaceID] = append(m.Accounts[workspaceID], Account{ID: id, Name: name, Platform: platform, Handle: handle, Status: "active"})
	if m.AgentData == nil {
		m.AgentData = &AgentDataState{StudioAccounts: map[string]StudioAccountRow{}}
	}
	if m.AgentData.StudioAccounts == nil {
		m.AgentData.StudioAccounts = map[string]StudioAccountRow{}
	}
	m.AgentData.StudioAccounts[id] = StudioAccountRow{ID: id, PersonaCard: personaCard}
	return id, nil
}

func (m *Memory) OnbSuggest(_ context.Context, workspaceID, niche string) ([]SuggestRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	count := map[string]int{}
	for _, p := range m.BattlePosts {
		if strings.Contains(p.Title, niche) {
			count[p.CompetitorID]++
		}
	}
	type kv struct {
		id string
		n  int
	}
	var pairs []kv
	for id, n := range count {
		pairs = append(pairs, kv{id, n})
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].n > pairs[j].n })
	if len(pairs) > 6 {
		pairs = pairs[:6]
	}
	out := []SuggestRow{}
	for _, pr := range pairs {
		if m.watch[workspaceID+"/"+pr.id] {
			continue
		}
		for _, c := range m.Competitors[workspaceID] {
			if c.ID == pr.id {
				out = append(out, SuggestRow{ID: c.ID, Platform: c.Platform, Name: c.Name, Handle: c.Handle, Posts: pr.n})
			}
		}
		// 竞对不在本区清单（全局库）时以内存竞对表兜底
		found := false
		for _, o := range out {
			if o.ID == pr.id {
				found = true
			}
		}
		if !found {
			if mc, ok := m.competitorsByKey[pr.id]; ok {
				out = append(out, SuggestRow{ID: mc.ID, Platform: mc.Platform, Name: mc.Name, Handle: mc.Handle, Posts: pr.n})
			}
		}
	}
	return out, nil
}

func (m *Memory) OnbUpsertCompetitor(_ context.Context, platform, handle string) (string, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := platform + "|" + handle
	for _, mc := range m.competitorsByKey {
		if mc.Platform == platform && mc.Handle == handle {
			return mc.ID, mc.Name, nil
		}
	}
	id := newCUIDish()
	if m.competitorsByKey == nil {
		m.competitorsByKey = map[string]*memCompetitor{}
	}
	m.competitorsByKey[key] = &memCompetitor{ID: id, Platform: platform, Handle: handle, Name: handle, Posts: map[string]IngestPost{}}
	return id, handle, nil
}

func (m *Memory) OnbCompetitorByID(_ context.Context, id string) (*SuggestRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, mc := range m.competitorsByKey {
		if mc.ID == id {
			return &SuggestRow{ID: mc.ID, Platform: mc.Platform, Name: mc.Name, Handle: mc.Handle}, nil
		}
	}
	for _, accs := range m.Competitors {
		for _, c := range accs {
			if c.ID == id {
				return &SuggestRow{ID: c.ID, Platform: c.Platform, Name: c.Name, Handle: c.Handle}, nil
			}
		}
	}
	return nil, nil
}

func (m *Memory) OnbWatchAdd(_ context.Context, workspaceID, competitorID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.watch == nil {
		m.watch = map[string]bool{}
	}
	m.watch[workspaceID+"/"+competitorID] = true
	return nil
}

func (m *Memory) OnbReadinessFacts(_ context.Context, workspaceID, accountID string, since time.Time) (*ReadinessFacts, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f := &ReadinessFacts{PostsByPlatform: map[string]int{}, OwnWorks: []OwnWork{}}
	watched := map[string]bool{}
	for k := range m.watch {
		if strings.HasPrefix(k, workspaceID+"/") {
			watched[strings.TrimPrefix(k, workspaceID+"/")] = true
		}
	}
	f.CompetitorCount = len(watched)
	for _, p := range m.BattlePosts {
		if !watched[p.CompetitorID] {
			continue
		}
		recent := false
		if p.PublishedAt != nil && !p.PublishedAt.Before(since) {
			recent = true
		}
		if recent {
			f.PostsByPlatform[p.Platform]++
		}
	}
	for _, c := range m.hotClusters {
		if c.IsSensitive {
			continue
		}
		var srcs []string
		_ = json.Unmarshal([]byte(c.Sources), &srcs)
		set := map[string]bool{}
		for _, s := range srcs {
			set[s] = true
		}
		if len(set) >= 2 {
			f.CrossClusters++
		}
		if f.CrossClusters >= 30 {
			break
		}
	}
	for _, r := range m.DataRecords {
		if r.AccountID == accountID && r.PublishedAt != nil {
			f.OwnWorks = append(f.OwnWorks, OwnWork{Platform: r.Platform, PublishedAt: *r.PublishedAt, Views: viewsOf(r.Metrics)})
		}
	}
	for _, mt := range m.MaterialsFullSeed {
		if mt.AccountID == accountID {
			f.MaterialCount++
		}
	}
	for _, in := range m.Inspirations {
		if in.WorkspaceID == workspaceID && in.State == "open" && (in.AccountID == nil || *in.AccountID == accountID) {
			f.InspirationCount++
		}
	}
	for _, hi := range m.hotItems {
		if !hi.IsMock {
			f.HotItemCount++
		}
	}
	return f, nil
}
