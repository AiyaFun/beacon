package store

// topics 域读面（轮7）：TopicIdea 全字段 + 投票汇总原料 + 活跃成员数。
// 对位 TS topics/page.tsx 的 findMany(orderBy totalScore desc, createdAt desc)。

import (
	"context"
	"time"
)

type TopicFull struct {
	ID, AccountID, Title, Angle string
	AngleShape, Rationale       *string
	Scores                      string
	TotalScore                  float64
	SourceType                  string
	SourceRef                   *string
	Queue                       string
	Evidence, WindowHint        *string
	BlueSea                     *float64
	State                       string
	RejectReason                *string
	IsExploration               bool
	Mocked, Degraded            bool
	CreatedAt                   time.Time
}

type TopicVoteRow struct {
	TopicID, MemberID, Value string
}

type TopicsReadStore interface {
	TopicsFullByAccount(ctx context.Context, accountID string) ([]TopicFull, error)
	TopicVotesFor(ctx context.Context, topicIDs []string) ([]TopicVoteRow, error)
	ActiveMemberCount(ctx context.Context, tenantID string) (int, error)
	CreateTopicFull(ctx context.Context, t TopicFull) (string, error)
	TopicFullByID(ctx context.Context, accountID, id string) (*TopicFull, error)
	TopicRescoreUpdate(ctx context.Context, accountID, id, angle string, angleShape *string, rationale, scoresJSON string, total float64, mocked, degraded bool) (bool, error)
	FindRecentHotAdopt(ctx context.Context, accountID, sourceRef, title string, since time.Time) (string, bool, error)
}

const topicFullCols = `id,"accountId",title,angle,"angleShape",rationale,COALESCE(scores,'{}'),"totalScore","sourceType","sourceRef",COALESCE(queue,'today'),evidence,"windowHint","blueSea",state,"rejectReason","isExploration",mocked,degraded,"createdAt"`

func (p *Postgres) TopicsFullByAccount(ctx context.Context, accountID string) ([]TopicFull, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+topicFullCols+` FROM "TopicIdea" WHERE "accountId"=$1 ORDER BY "totalScore" DESC, "createdAt" DESC`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TopicFull
	for rows.Next() {
		var t TopicFull
		if err := rows.Scan(&t.ID, &t.AccountID, &t.Title, &t.Angle, &t.AngleShape, &t.Rationale, &t.Scores, &t.TotalScore, &t.SourceType, &t.SourceRef, &t.Queue, &t.Evidence, &t.WindowHint, &t.BlueSea, &t.State, &t.RejectReason, &t.IsExploration, &t.Mocked, &t.Degraded, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (p *Postgres) TopicVotesFor(ctx context.Context, topicIDs []string) ([]TopicVoteRow, error) {
	if len(topicIDs) == 0 {
		return nil, nil
	}
	rows, err := p.Pool.Query(ctx, `SELECT "topicId","memberId",value FROM "TopicVote" WHERE "topicId" = ANY($1)`, topicIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TopicVoteRow
	for rows.Next() {
		var v TopicVoteRow
		if err := rows.Scan(&v.TopicID, &v.MemberID, &v.Value); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (p *Postgres) ActiveMemberCount(ctx context.Context, tenantID string) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "Member" WHERE "tenantId"=$1 AND COALESCE(status,'active')='active'`, tenantID).Scan(&n)
	return n, err
}

func (p *Postgres) CreateTopicFull(ctx context.Context, t TopicFull) (string, error) {
	id := newCUIDish()
	_, err := p.Pool.Exec(ctx, `INSERT INTO "TopicIdea"(id,"accountId",title,angle,scores,"totalScore","sourceType","sourceRef",queue,state,mocked,degraded) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		id, t.AccountID, t.Title, t.Angle, t.Scores, t.TotalScore, t.SourceType, t.SourceRef, t.Queue, t.State, t.Mocked, t.Degraded)
	if err != nil {
		return "", err
	}
	return id, nil
}

func (p *Postgres) FindRecentHotAdopt(ctx context.Context, accountID, sourceRef, title string, since time.Time) (string, bool, error) {
	var id string
	err := p.Pool.QueryRow(ctx, `SELECT id FROM "TopicIdea" WHERE "accountId"=$1 AND "sourceType"='hot' AND "sourceRef"=$2 AND title=$3 AND "createdAt">=$4 ORDER BY "createdAt" ASC LIMIT 1`, accountID, sourceRef, title, since).Scan(&id)
	if err != nil {
		return "", false, nil
	}
	return id, true, nil
}

// ── Memory ──

func (m *Memory) TopicsFullByAccount(_ context.Context, accountID string) ([]TopicFull, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []TopicFull
	for _, t := range m.TopicFulls {
		if t.AccountID == accountID {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		for _, t := range m.Topics {
			if t.AccountID == accountID {
				out = append(out, TopicFull{ID: t.ID, AccountID: t.AccountID, Title: t.Title, Angle: t.Angle, SourceType: t.SourceType, SourceRef: t.SourceRef, State: t.State, Scores: "{}"})
			}
		}
	}
	// 对位 TS 排序：totalScore desc, createdAt desc
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].TotalScore > out[i].TotalScore || (out[j].TotalScore == out[i].TotalScore && out[j].CreatedAt.After(out[i].CreatedAt)) {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out, nil
}

func (m *Memory) TopicVotesFor(_ context.Context, topicIDs []string) ([]TopicVoteRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	want := map[string]bool{}
	for _, id := range topicIDs {
		want[id] = true
	}
	var out []TopicVoteRow
	for k, v := range m.Votes {
		for i := 0; i < len(k); i++ {
			if k[i] == '|' {
				if want[k[:i]] {
					out = append(out, TopicVoteRow{TopicID: k[:i], MemberID: k[i+1:], Value: v})
				}
				break
			}
		}
	}
	return out, nil
}

func (m *Memory) ActiveMemberCount(_ context.Context, tenantID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, r := range m.Members {
		if r.TenantID == tenantID && r.Status == "active" {
			n++
		}
	}
	return n, nil
}

func (m *Memory) CreateTopicFull(_ context.Context, t TopicFull) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t.ID == "" {
		t.ID = newCUIDish()
	}
	if t.CreatedAt.IsZero() {
		t.CreatedAt = time.Now()
	}
	m.TopicFulls = append(m.TopicFulls, t)
	m.Topics = append(m.Topics, Topic{ID: t.ID, AccountID: t.AccountID, Title: t.Title, Angle: t.Angle, SourceType: t.SourceType, SourceRef: t.SourceRef, State: t.State})
	return t.ID, nil
}

func (m *Memory) FindRecentHotAdopt(_ context.Context, accountID, sourceRef, title string, since time.Time) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.TopicFulls {
		if t.AccountID == accountID && t.SourceType == "hot" && t.SourceRef != nil && *t.SourceRef == sourceRef && t.Title == title && !t.CreatedAt.Before(since) {
			return t.ID, true, nil
		}
	}
	return "", false, nil
}

func (p *Postgres) TopicFullByID(ctx context.Context, accountID, id string) (*TopicFull, error) {
	var t TopicFull
	err := p.Pool.QueryRow(ctx, `SELECT `+topicFullCols+` FROM "TopicIdea" WHERE "accountId"=$1 AND id=$2`, accountID, id).
		Scan(&t.ID, &t.AccountID, &t.Title, &t.Angle, &t.AngleShape, &t.Rationale, &t.Scores, &t.TotalScore, &t.SourceType, &t.SourceRef, &t.Queue, &t.Evidence, &t.WindowHint, &t.BlueSea, &t.State, &t.RejectReason, &t.IsExploration, &t.Mocked, &t.Degraded, &t.CreatedAt)
	if err != nil {
		return nil, nil
	}
	return &t, nil
}

// TopicRescoreUpdate 落库精排结果（对位 actRescoreTopic 的 update：angleShape 必须显式置 null 而非不动）。
func (p *Postgres) TopicRescoreUpdate(ctx context.Context, accountID, id, angle string, angleShape *string, rationale, scoresJSON string, total float64, mocked, degraded bool) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "TopicIdea" SET angle=$3,"angleShape"=$4,rationale=$5,scores=$6,"totalScore"=$7,mocked=$8,degraded=$9 WHERE "accountId"=$1 AND id=$2`,
		accountID, id, angle, angleShape, rationale, scoresJSON, total, mocked, degraded)
	return tag.RowsAffected() > 0, err
}

func (m *Memory) TopicFullByID(_ context.Context, accountID, id string) (*TopicFull, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.TopicFulls {
		if m.TopicFulls[i].AccountID == accountID && m.TopicFulls[i].ID == id {
			t := m.TopicFulls[i]
			return &t, nil
		}
	}
	return nil, nil
}

func (m *Memory) TopicRescoreUpdate(_ context.Context, accountID, id, angle string, angleShape *string, rationale, scoresJSON string, total float64, mocked, degraded bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.TopicFulls {
		if m.TopicFulls[i].AccountID == accountID && m.TopicFulls[i].ID == id {
			m.TopicFulls[i].Angle = angle
			m.TopicFulls[i].AngleShape = angleShape
			if rationale != "" {
				r := rationale
				m.TopicFulls[i].Rationale = &r
			}
			m.TopicFulls[i].Scores = scoresJSON
			m.TopicFulls[i].TotalScore = total
			m.TopicFulls[i].Mocked = mocked
			m.TopicFulls[i].Degraded = degraded
			return true, nil
		}
	}
	return false, nil
}
