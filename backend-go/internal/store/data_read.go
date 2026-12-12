package store

// data 域读面补充（轮7）：自有帖基线、别号条数、周报/单篇复盘、已学记忆。
// 对位 TS data/page.tsx 的并发取数（口径逐项见 api 层对照）。

import "context"

type OwnPostSeed struct {
	AccountID string
	Views     float64
}

type ReviewSeed struct {
	AccountID, Kind, RefID, Content string
}

type ElsewhereCount struct {
	AccountID string `json:"accountId"`
	Name      string `json:"name"`
	Platform  string `json:"platform"`
	Count     int    `json:"count"`
}

type DataReadStore interface {
	OwnPostStats(ctx context.Context, accountID string) (count int, viewsSum float64, err error)
	ActiveAccountsCount(ctx context.Context, ws string) (int, error)
	ElsewhereCounts(ctx context.Context, ws, excludeAccountID string) ([]ElsewhereCount, error)
	LatestWeeklyReview(ctx context.Context, accountID string) (string, error)
	ArticleReviews(ctx context.Context, accountID string, refIDs []string) (map[string]string, error)
	LearnedMemories(ctx context.Context, ws, accountID string, take int) ([]MemoryEntryRec, error)
}

func (p *Postgres) OwnPostStats(ctx context.Context, accountID string) (int, float64, error) {
	var n int
	var sum float64
	err := p.Pool.QueryRow(ctx, `SELECT count(*), COALESCE(SUM(COALESCE((metrics::jsonb->>'views')::float,0)),0) FROM "OwnPost" WHERE "accountId"=$1`, accountID).Scan(&n, &sum)
	return n, sum, err
}

func (p *Postgres) ActiveAccountsCount(ctx context.Context, ws string) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "CreatorAccount" WHERE "workspaceId"=$1 AND status='active'`, ws).Scan(&n)
	return n, err
}

func (p *Postgres) ElsewhereCounts(ctx context.Context, ws, excludeAccountID string) ([]ElsewhereCount, error) {
	rows, err := p.Pool.Query(ctx, `SELECT a.id,a.name,a.platform,count(r.id) FROM "CreatorAccount" a JOIN "PublishRecord" r ON r."accountId"=a.id WHERE a."workspaceId"=$1 AND a.id<>$2 GROUP BY a.id,a.name,a.platform ORDER BY count(r.id) DESC`, ws, excludeAccountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ElsewhereCount
	for rows.Next() {
		var e ElsewhereCount
		if err := rows.Scan(&e.AccountID, &e.Name, &e.Platform, &e.Count); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (p *Postgres) LatestWeeklyReview(ctx context.Context, accountID string) (string, error) {
	var content string
	err := p.Pool.QueryRow(ctx, `SELECT content FROM "ReviewReport" WHERE "accountId"=$1 AND kind='weekly' ORDER BY "createdAt" DESC LIMIT 1`, accountID).Scan(&content)
	if err != nil {
		return "", nil
	}
	return content, nil
}

func (p *Postgres) ArticleReviews(ctx context.Context, accountID string, refIDs []string) (map[string]string, error) {
	out := map[string]string{}
	if len(refIDs) == 0 {
		return out, nil
	}
	rows, err := p.Pool.Query(ctx, `SELECT "refId",content FROM "ReviewReport" WHERE "accountId"=$1 AND kind='article' AND "refId" = ANY($2) ORDER BY "createdAt" DESC`, accountID, refIDs)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var ref, content string
		if err := rows.Scan(&ref, &content); err != nil {
			return out, err
		}
		if _, seen := out[ref]; !seen {
			out[ref] = content
		}
	}
	return out, rows.Err()
}

func (p *Postgres) LearnedMemories(ctx context.Context, ws, accountID string, take int) ([]MemoryEntryRec, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,"workspaceId",type,content,"accountId",confidence,"hitCount" FROM "MemoryEntry" WHERE "workspaceId"=$1 AND "accountId"=$2 AND type IN ('performance','preference') ORDER BY active DESC, confidence DESC, "updatedAt" DESC LIMIT $3`, ws, accountID, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MemoryEntryRec
	for rows.Next() {
		var m MemoryEntryRec
		if err := rows.Scan(&m.ID, &m.WorkspaceID, &m.Type, &m.Content, &m.AccountID, &m.Confidence, &m.HitCount); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ── Memory ──

func (m *Memory) OwnPostStats(_ context.Context, accountID string) (int, float64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n, sum := 0, 0.0
	for _, p := range m.OwnPostsSeed {
		if p.AccountID == accountID {
			n++
			sum += p.Views
		}
	}
	return n, sum, nil
}

func (m *Memory) ActiveAccountsCount(_ context.Context, ws string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, a := range m.Accounts[ws] {
		if a.Status == "active" {
			n++
		}
	}
	return n, nil
}

func (m *Memory) ElsewhereCounts(_ context.Context, ws, excludeAccountID string) ([]ElsewhereCount, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	counts := map[string]int{}
	for _, r := range m.DataRecords {
		if r.AccountID != excludeAccountID {
			counts[r.AccountID]++
		}
	}
	var out []ElsewhereCount
	for _, a := range m.Accounts[ws] {
		if counts[a.ID] > 0 {
			out = append(out, ElsewhereCount{AccountID: a.ID, Name: a.Name, Platform: a.Platform, Count: counts[a.ID]})
		}
	}
	return out, nil
}

func (m *Memory) LatestWeeklyReview(_ context.Context, accountID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.ReviewSeeds {
		if r.AccountID == accountID && r.Kind == "weekly" {
			return r.Content, nil
		}
	}
	return "", nil
}

func (m *Memory) ArticleReviews(_ context.Context, accountID string, refIDs []string) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	want := map[string]bool{}
	for _, id := range refIDs {
		want[id] = true
	}
	out := map[string]string{}
	for _, r := range m.ReviewSeeds {
		if r.AccountID == accountID && r.Kind == "article" && want[r.RefID] {
			if _, seen := out[r.RefID]; !seen {
				out[r.RefID] = r.Content
			}
		}
	}
	return out, nil
}

func (m *Memory) LearnedMemories(_ context.Context, ws, accountID string, take int) ([]MemoryEntryRec, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []MemoryEntryRec
	for _, e := range m.Memories {
		if e.WorkspaceID == ws && e.AccountID != nil && *e.AccountID == accountID && (e.Type == "performance" || e.Type == "preference") {
			out = append(out, e)
		}
	}
	if len(out) > take {
		out = out[:take]
	}
	return out, nil
}
