package store

import (
	"context"
	"encoding/json"
	"sort"
	"time"
)

// data 剩余读面数据层（轮14）：读者提问/原声、决策质量、安全线、受众画像。
// 脱敏口径：ReaderComment 只取给人读的字段（text/kind/platform/workKey/workTitle/collectedAt），
// 不取 author 等身份字段（TS select 同清单）；提问只取 title/platform/askedBreak。

type QuestionItem struct {
	Title      string
	Platform   *string
	AskedBreak string
}

type ReaderCommentRow struct {
	ID          string
	Text        string
	Kind        string
	Platform    string
	Source      *string
	WorkKey     string
	WorkTitle   *string
	CollectedAt time.Time
}

type DataReadersStore interface {
	ReaderQuestionItems(ctx context.Context, workspaceID, accountID string) ([]QuestionItem, error)
	ReaderCommentsOwn(ctx context.Context, workspaceID, accountID string, take int) ([]ReaderCommentRow, error)
	DecisionTopics(ctx context.Context, accountID string) ([]string, error)
	DecisionAdvisor(ctx context.Context, accountID string) ([]bool, error)
	DecisionAngles(ctx context.Context, workspaceID, accountID string) (proven, failed, reviewed int, err error)
	ClashTopics(ctx context.Context, accountID string, since time.Time) ([]string, error)
	ClashRivalTitles(ctx context.Context, workspaceID string, since time.Time) (titles []string, subs int, err error)
	ComplianceHitCount(ctx context.Context, tenantID string, since time.Time) (hits, feedbackAccepted int, err error)
	AudienceProfileRaw(ctx context.Context, accountID, platform string) (gender, age, region, interest string, updatedAt *time.Time, found bool, err error)
}

func (p *Postgres) ReaderQuestionItems(ctx context.Context, workspaceID, accountID string) ([]QuestionItem, error) {
	rows, err := p.Pool.Query(ctx, `SELECT title,platform,"askedBreak" FROM "InspirationItem" WHERE "workspaceId"=$1 AND source='comment' AND state IN ('open','used') AND ("accountId"=$2 OR "accountId" IS NULL)`, workspaceID, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []QuestionItem
	for rows.Next() {
		var r QuestionItem
		if err := rows.Scan(&r.Title, &r.Platform, &r.AskedBreak); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) ReaderCommentsOwn(ctx context.Context, workspaceID, accountID string, take int) ([]ReaderCommentRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,text,kind,platform,source,"workKey","workTitle","collectedAt" FROM "ReaderComment" WHERE "workspaceId"=$1 AND scope='own' AND ("accountId"=$2 OR "accountId" IS NULL) ORDER BY "collectedAt" DESC LIMIT $3`, workspaceID, accountID, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ReaderCommentRow
	for rows.Next() {
		var r ReaderCommentRow
		if err := rows.Scan(&r.ID, &r.Text, &r.Kind, &r.Platform, &r.Source, &r.WorkKey, &r.WorkTitle, &r.CollectedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) DecisionTopics(ctx context.Context, accountID string) ([]string, error) {
	rows, err := p.Pool.Query(ctx, `SELECT state FROM "TopicIdea" WHERE "accountId"=$1 AND "sourceType" IN ('hot','competitor','advisor')`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (p *Postgres) DecisionAdvisor(ctx context.Context, accountID string) ([]bool, error) {
	rows, err := p.Pool.Query(ctx, `SELECT o.adopted FROM "AdvisorOpinion" o JOIN "AdvisorSession" s ON s.id=o."sessionId" WHERE s."accountId"=$1 AND o.adopted IS NOT NULL`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []bool
	for rows.Next() {
		var b bool
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (p *Postgres) DecisionAngles(ctx context.Context, workspaceID, accountID string) (int, int, int, error) {
	var proven, failed, reviewed int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "MemoryEntry" WHERE "accountId"=$1 AND "workspaceId"=$2 AND type='preference' AND active=true AND content LIKE '%被数据验证有效%'`, accountID, workspaceID).Scan(&proven)
	if err != nil {
		return 0, 0, 0, err
	}
	err = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "MemoryEntry" WHERE "accountId"=$1 AND "workspaceId"=$2 AND type='preference' AND active=true AND content LIKE '%未跑出基线%'`, accountID, workspaceID).Scan(&failed)
	if err != nil {
		return 0, 0, 0, err
	}
	err = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "TopicIdea" WHERE "accountId"=$1 AND state='reviewed'`, accountID).Scan(&reviewed)
	return proven, failed, reviewed, err
}

func (p *Postgres) ClashTopics(ctx context.Context, accountID string, since time.Time) ([]string, error) {
	rows, err := p.Pool.Query(ctx, `SELECT title FROM "TopicIdea" WHERE "accountId"=$1 AND "createdAt">=$2 ORDER BY "createdAt" DESC LIMIT 200`, accountID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (p *Postgres) ClashRivalTitles(ctx context.Context, workspaceID string, since time.Time) ([]string, int, error) {
	var subs int
	_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "WatchlistItem" WHERE "workspaceId"=$1`, workspaceID).Scan(&subs)
	rows, err := p.Pool.Query(ctx, `SELECT p.title FROM "CrawledPost" p WHERE p."competitorId" IN (SELECT "competitorId" FROM "WatchlistItem" WHERE "workspaceId"=$1) AND p."publishedAt">=$2 ORDER BY p."publishedAt" DESC LIMIT 800`, workspaceID, since)
	if err != nil {
		return nil, subs, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s *string
		if err := rows.Scan(&s); err != nil {
			return nil, subs, err
		}
		if s != nil {
			out = append(out, *s)
		}
	}
	return out, subs, rows.Err()
}

func (p *Postgres) ComplianceHitCount(ctx context.Context, tenantID string, since time.Time) (int, int, error) {
	rows, err := p.Pool.Query(ctx, `SELECT c.hits FROM "ComplianceCheck" c JOIN "Draft" d ON d.id=c."draftId" JOIN "CreatorAccount" a ON a.id=d."accountId" JOIN "Workspace" w ON w.id=a."workspaceId" WHERE w."tenantId"=$1 AND c."checkedAt">=$2 LIMIT 1000`, tenantID, since)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	hits := 0
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return 0, 0, err
		}
		var arr []any
		if raw != "" {
			_ = json.Unmarshal([]byte(raw), &arr)
		}
		hits += len(arr)
	}
	if err := rows.Err(); err != nil {
		return 0, 0, err
	}
	var fb int
	_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "ComplianceFeedback" WHERE "tenantId"=$1 AND "createdAt">=$2 AND status='accepted'`, tenantID, since).Scan(&fb)
	return hits, fb, nil
}

func (p *Postgres) AudienceProfileRaw(ctx context.Context, accountID, platform string) (string, string, string, string, *time.Time, bool, error) {
	var g, a, r, i string
	var upd *time.Time
	err := p.Pool.QueryRow(ctx, `SELECT gender,age,region,interest,"updatedAt" FROM "AudienceProfile" WHERE "accountId"=$1 AND platform=$2`, accountID, platform).Scan(&g, &a, &r, &i, &upd)
	if err != nil {
		return "", "", "", "", nil, false, nil
	}
	return g, a, r, i, upd, true, nil
}

// ── Memory ──

func (m *Memory) ReaderQuestionItems(_ context.Context, workspaceID, accountID string) ([]QuestionItem, error) {
	var out []QuestionItem
	for _, in := range m.Inspirations {
		if in.WorkspaceID != workspaceID || in.Source != "comment" {
			continue
		}
		if in.State != "open" && in.State != "used" {
			continue
		}
		if in.AccountID != nil && *in.AccountID != accountID {
			continue
		}
		out = append(out, QuestionItem{Title: in.Title, Platform: in.Platform, AskedBreak: in.AskedBreak})
	}
	return out, nil
}

func (m *Memory) ReaderCommentsOwn(_ context.Context, workspaceID, accountID string, take int) ([]ReaderCommentRow, error) {
	out := append([]ReaderCommentRow{}, m.ReaderCommentsSeed...)
	sort.Slice(out, func(i, j int) bool { return out[i].CollectedAt.After(out[j].CollectedAt) })
	if len(out) > take {
		out = out[:take]
	}
	return out, nil
}

func (m *Memory) DecisionTopics(_ context.Context, accountID string) ([]string, error) {
	var out []string
	for _, t := range m.TopicFulls {
		if t.AccountID == accountID && (t.SourceType == "hot" || t.SourceType == "competitor" || t.SourceType == "advisor") {
			out = append(out, t.State)
		}
	}
	return out, nil
}

func (m *Memory) DecisionAdvisor(_ context.Context, accountID string) ([]bool, error) {
	return m.AdvisorAdoptedSeed, nil
}

func (m *Memory) DecisionAngles(_ context.Context, workspaceID, accountID string) (int, int, int, error) {
	proven, failed, reviewed := 0, 0, 0
	for _, e := range m.Memories {
		if e.WorkspaceID == workspaceID && e.Type == "preference" && e.Active && e.AccountID != nil && *e.AccountID == accountID {
			if containsSub(e.Content, "被数据验证有效") {
				proven++
			}
			if containsSub(e.Content, "未跑出基线") {
				failed++
			}
		}
	}
	for _, t := range m.TopicFulls {
		if t.AccountID == accountID && t.State == "reviewed" {
			reviewed++
		}
	}
	return proven, failed, reviewed, nil
}

func (m *Memory) ClashTopics(_ context.Context, accountID string, since time.Time) ([]string, error) {
	var out []string
	for _, t := range m.TopicFulls {
		if t.AccountID == accountID && !t.CreatedAt.Before(since) {
			out = append(out, t.Title)
		}
	}
	return out, nil
}

func (m *Memory) ClashRivalTitles(_ context.Context, workspaceID string, since time.Time) ([]string, int, error) {
	subs := map[string]bool{}
	// 订阅集合走 Memory 的 watch 键（workspaceId/competitorId）
	for k := range m.watch {
		if len(k) > len(workspaceID)+1 && k[:len(workspaceID)+1] == workspaceID+"/" {
			subs[k[len(workspaceID)+1:]] = true
		}
	}
	var out []string
	for _, p := range m.BattlePosts {
		if subs[p.CompetitorID] && p.PublishedAt != nil && !p.PublishedAt.Before(since) {
			out = append(out, p.Title)
		}
	}
	return out, len(subs), nil
}

func (m *Memory) ComplianceHitCount(_ context.Context, tenantID string, since time.Time) (int, int, error) {
	return m.ComplianceHitsSeed, m.ComplianceFeedbackAcceptedSeed, nil
}

func (m *Memory) AudienceProfileRaw(_ context.Context, accountID, platform string) (string, string, string, string, *time.Time, bool, error) {
	if m.AudienceSeed == nil {
		return "", "", "", "", nil, false, nil
	}
	v, ok := m.AudienceSeed[accountID+"|"+platform]
	if !ok {
		return "", "", "", "", nil, false, nil
	}
	return v[0], v[1], v[2], v[3], nil, true, nil
}

func containsSub(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOfStr(s, sub) >= 0)
}

func indexOfStr(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
