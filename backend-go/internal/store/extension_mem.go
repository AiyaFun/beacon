package store

import (
	"context"
	"sort"
	"strings"
	"time"
)

// 内存版：供契约测试/冒烟，语义与 PG 版对齐（不作生产数据源）。
type MemPublishRecord struct {
	ID, AccountID, Platform, PlatformItemID string
	Title                                   *string
	PublishedAt                             *time.Time
	Metrics                                 map[string]any
}
type MemDailyStat struct {
	AccountID, Platform, Date string
	Followers                 *int
	HasFollowers              bool
}
type MemInspiration struct{ Inspiration }

func (m *Memory) WorkspaceAccounts(_ context.Context, ws string) ([]Account, error) {
	return m.ListAccounts(context.Background(), ws)
}
func (m *Memory) IngestOwnPosts(_ context.Context, ws, platform, target string, posts []OwnPost, channel string) (*OwnPostResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	res := &OwnPostResult{TargetID: target}
	for _, accs := range m.Accounts {
		for _, a := range accs {
			if a.ID == target {
				res.TargetName = a.Name
			}
		}
	}
	for _, p := range posts {
		if len(p.Metrics) == 0 {
			res.Skipped++
			continue
		}
		found := -1
		for i, r := range m.PublishRecords {
			if r.PlatformItemID == p.PlatformItemID {
				found = i
				break
			}
		}
		if found >= 0 {
			r := &m.PublishRecords[found]
			merged := map[string]any{}
			for k, v := range r.Metrics {
				merged[k] = v
			}
			for k, v := range p.Metrics {
				merged[k] = v
			}
			r.Metrics = merged
			res.Updated++
		} else {
			m.PublishRecords = append(m.PublishRecords, MemPublishRecord{ID: newCUIDish(), AccountID: target, Platform: platform, PlatformItemID: p.PlatformItemID, Title: p.Title, PublishedAt: p.PublishedAt, Metrics: p.Metrics})
			res.Created++
		}
		m.SnapshotCount++
	}
	return res, nil
}
func (m *Memory) PrevFollowers(_ context.Context, accountID, platform string) (*int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var best *MemDailyStat
	for i, s := range m.DailyStats {
		if s.AccountID == accountID && s.Platform == platform && s.HasFollowers {
			if best == nil || s.Date > best.Date {
				best = &m.DailyStats[i]
			}
		}
	}
	if best == nil {
		return nil, nil
	}
	return best.Followers, nil
}
func (m *Memory) IngestOwnAccount(_ context.Context, accountID, platform string, stats []DailyStat, aud *AudienceBuckets, rejected bool, _ *string) (int, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, st := range stats {
		f := st.Followers
		if rejected {
			f = nil
		}
		if f == nil && st.FollowerDelta == nil && st.Views == nil && st.Interactions == nil {
			continue
		}
		m.DailyStats = append(m.DailyStats, MemDailyStat{AccountID: accountID, Platform: platform, Date: st.Date, Followers: f, HasFollowers: f != nil})
		n++
	}
	written := false
	if aud != nil && (len(aud.Gender) > 0 || len(aud.Age) > 0 || len(aud.Region) > 0 || len(aud.Interest) > 0) {
		written = true
	}
	return n, written, nil
}
func (m *Memory) ResolveDefaultAccount(_ context.Context, ws string, bound *string) (string, error) {
	accs, _ := m.ListAccounts(context.Background(), ws)
	if len(accs) == 0 {
		return "", nil
	}
	if bound != nil {
		for _, a := range accs {
			if a.ID == *bound {
				return a.ID, nil
			}
		}
		return "", nil
	}
	for _, a := range accs {
		if a.Status == "active" {
			return a.ID, nil
		}
	}
	return accs[0].ID, nil
}
func (m *Memory) IngestInspiration(_ context.Context, ws string, in Inspiration) (string, bool, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, ex := range m.Inspirations {
		dup := false
		if in.URL != nil && ex.URL != nil && *ex.URL == *in.URL {
			dup = true
		}
		if in.URL == nil && (in.Source == "comment" || in.Source == "rival-comment") && ex.Source == in.Source && ex.Title == in.Title {
			dup = true
		}
		if dup {
			total := 0
			for _, x := range m.Inspirations {
				if x.State == "open" {
					total++
				}
			}
			return ex.ID, true, total, nil
		}
	}
	in.ID = newCUIDish()
	in.State = "open"
	in.CreatedAt = time.Now()
	m.Inspirations = append(m.Inspirations, in)
	// prune: 非评论留 200、评论留 60（只挤 open）
	prune := func(isComment bool, cap int) {
		var idx []int
		for i, x := range m.Inspirations {
			c := x.Source == "comment" || x.Source == "rival-comment"
			if x.State == "open" && c == isComment {
				idx = append(idx, i)
			}
		}
		if len(idx) > cap {
			drop := map[int]bool{}
			for _, i := range idx[:len(idx)-cap] {
				drop[i] = true
			}
			var kept []Inspiration
			for i, x := range m.Inspirations {
				if !drop[i] {
					kept = append(kept, x)
				}
			}
			m.Inspirations = kept
		}
	}
	prune(false, 200)
	prune(true, 60)
	total := 0
	for _, x := range m.Inspirations {
		if x.State == "open" {
			total++
		}
	}
	return in.ID, false, total, nil
}
func (m *Memory) ActiveParserRules(_ context.Context) ([]ParserRule, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := append([]ParserRule{}, m.ParserRules...)
	sort.Slice(out, func(i, j int) bool { return out[i].Platform+out[i].Field < out[j].Platform+out[j].Field })
	return out, "0", nil
}
func (m *Memory) RecordParserIncident(_ context.Context, ws, platform, scope, field, skeleton, screenshot, note string) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	fp := platform + ":" + scope + ":" + field
	for i, x := range m.ParserIncidents {
		if x.Fingerprint == fp && (x.Status == "open" || x.Status == "proposed") {
			if m.ParserIncidents[i].Samples < 20 {
				m.ParserIncidents[i].Samples++
			}
			return x.ID, false, nil
		}
	}
	id := newCUIDish()
	m.ParserIncidents = append(m.ParserIncidents, MemParserIncident{ID: id, Fingerprint: fp, Status: "open", Samples: 1})
	return id, true, nil
}

type MemParserIncident struct {
	ID, Fingerprint, Status string
	Samples                 int
}

func (m *Memory) EnsurePlatformRecipes(_ context.Context, tenantID, ws string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	have := map[string]bool{}
	for _, r := range m.ScrapeRecipes {
		if r.WorkspaceID == ws && r.PlatformKey != nil {
			have[*r.PlatformKey] = true
		}
	}
	for k, seed := range PlatformRecipeSeeds {
		if have[k] {
			continue
		}
		m.ScrapeRecipes = append(m.ScrapeRecipes, ScrapeRecipeRow{ID: newCUIDish(), TenantID: tenantID, WorkspaceID: ws, Name: seed.Name, Origin: seed.Origin, PathPattern: seed.Path, RulesJSON: "[]", OptionsJSON: "{}", Status: "learning", Version: 1, PlatformKey: strPtr(k)})
	}
	return nil
}
func strPtr(s string) *string { return &s }
func (m *Memory) ListScrapeRecipes(_ context.Context, ws string) ([]ScrapeRecipeRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []ScrapeRecipeRow
	for _, r := range m.ScrapeRecipes {
		if r.WorkspaceID == ws && (r.Status == "learning" || r.Status == "active" || r.Status == "broken") {
			out = append(out, r)
		}
	}
	return out, nil
}
func (m *Memory) GetScrapeRecipe(_ context.Context, ws, id string) (*ScrapeRecipeRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.ScrapeRecipes {
		if r.ID == id && r.WorkspaceID == ws {
			c := r
			return &c, nil
		}
	}
	return nil, nil
}
func (m *Memory) RecordScrapeResult(_ context.Context, ws, id string, ok bool) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, r := range m.ScrapeRecipes {
		if r.ID == id && r.WorkspaceID == ws {
			if ok {
				m.ScrapeRecipes[i].FailCount = 0
				m.ScrapeRecipes[i].Status = "active"
				return "active", false, nil
			}
			m.ScrapeRecipes[i].FailCount++
			if m.ScrapeRecipes[i].FailCount >= 3 {
				m.ScrapeRecipes[i].Status = "broken"
				return "broken", true, nil
			}
			return m.ScrapeRecipes[i].Status, false, nil
		}
	}
	return "missing", false, nil
}
func (m *Memory) SaveScrapeRecord(_ context.Context, tenantID, ws, recipeID, url string, values map[string]string, rows []map[string]string, want int) (bool, int, int, error) {
	if len(values) == 0 && len(rows) == 0 {
		return false, 0, 0, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ScrapeRecordCount++
	return true, len(values), len(rows), nil
}
func (m *Memory) SiteRemovalRequested(_ context.Context, origin string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	host := strings.TrimPrefix(strings.TrimPrefix(origin, "https://"), "http://")
	host = strings.Split(host, "/")[0]
	return m.RemovedSites[host], nil
}
func (m *Memory) PlatformRecipeFor(ctx context.Context, tenantID, ws, platform string) (*ScrapeRecipeRow, error) {
	_ = m.EnsurePlatformRecipes(ctx, tenantID, ws)
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.ScrapeRecipes {
		if r.WorkspaceID == ws && r.PlatformKey != nil && *r.PlatformKey == platform {
			c := r
			return &c, nil
		}
	}
	return nil, nil
}

var _ = sort.StringSlice{}
