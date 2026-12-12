package store

// persona 域读面（轮9）：对位 TS persona/page.tsx 取数。
// 人设卡解析与 lib/persona.ts readPersona 同口径（合并到空卡之上，数组永远齐全）；
// 写面（保存人设/记忆增删改/回滚/冷启动/风格分析）是 TS server action，Go 会话侧未迁。

import (
	"context"
	"sort"
	"time"
)

type PersonaVersionRow struct {
	ID        string
	Version   int
	Snapshot  string
	EditedBy  *string
	CreatedAt time.Time
}

type PersonaMemoryRow struct {
	ID, WorkspaceID, Type, Content string
	AccountID                      *string
	Confidence                     float64
	HitCount                       int
	Active                         bool
	CreatedAt                      time.Time
	UpdatedAt                      time.Time
}

type WorkspaceAccountRow struct {
	ID, Name, Platform, Status string
	Drafts, Records            int
}

type PersonaReadStore interface {
	AccountPersonaRaw(ctx context.Context, accountID string) (personaCard, styleFingerprint string, err error)
	PersonaVersions(ctx context.Context, accountID string, take int) ([]PersonaVersionRow, error)
	PersonaMemories(ctx context.Context, workspaceID, accountID string) ([]PersonaMemoryRow, error)
	WorkspaceAccountsWithCounts(ctx context.Context, workspaceID string) ([]WorkspaceAccountRow, error)
	AccountHandle(ctx context.Context, accountID string) (string, error)
	PersonaStats(ctx context.Context, accountID string) (topicStates map[string]int, drafts, records, materials int, err error)
}

func (p *Postgres) AccountPersonaRaw(ctx context.Context, accountID string) (string, string, error) {
	var card, fp string
	err := p.Pool.QueryRow(ctx, `SELECT COALESCE("personaCard",'{}'),COALESCE("styleFingerprint",'{}') FROM "CreatorAccount" WHERE id=$1`, accountID).Scan(&card, &fp)
	if err != nil {
		return "{}", "{}", nil
	}
	return card, fp, nil
}

func (p *Postgres) PersonaVersions(ctx context.Context, accountID string, take int) ([]PersonaVersionRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,version,snapshot,"editedBy","createdAt" FROM "PersonaVersion" WHERE "accountId"=$1 ORDER BY version DESC LIMIT $2`, accountID, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PersonaVersionRow
	for rows.Next() {
		var r PersonaVersionRow
		if err := rows.Scan(&r.ID, &r.Version, &r.Snapshot, &r.EditedBy, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) PersonaMemories(ctx context.Context, workspaceID, accountID string) ([]PersonaMemoryRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,"workspaceId",type,content,"accountId",confidence,"hitCount",active,"createdAt","updatedAt" FROM "MemoryEntry" WHERE "workspaceId"=$1 AND ("accountId"=$2 OR "accountId" IS NULL) ORDER BY active DESC, confidence DESC, "hitCount" DESC`, workspaceID, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PersonaMemoryRow
	for rows.Next() {
		var r PersonaMemoryRow
		if err := rows.Scan(&r.ID, &r.WorkspaceID, &r.Type, &r.Content, &r.AccountID, &r.Confidence, &r.HitCount, &r.Active, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) AccountHandle(ctx context.Context, accountID string) (string, error) {
	var h string
	err := p.Pool.QueryRow(ctx, `SELECT COALESCE(handle,'') FROM "CreatorAccount" WHERE id=$1`, accountID).Scan(&h)
	if err != nil {
		return "", nil
	}
	return h, nil
}

func (p *Postgres) WorkspaceAccountsWithCounts(ctx context.Context, workspaceID string) ([]WorkspaceAccountRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT a.id,a.name,a.platform,a.status,(SELECT count(*) FROM "Draft" d WHERE d."accountId"=a.id),(SELECT count(*) FROM "PublishRecord" r WHERE r."accountId"=a.id) FROM "CreatorAccount" a WHERE a."workspaceId"=$1 ORDER BY a."createdAt" ASC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WorkspaceAccountRow
	for rows.Next() {
		var r WorkspaceAccountRow
		if err := rows.Scan(&r.ID, &r.Name, &r.Platform, &r.Status, &r.Drafts, &r.Records); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) PersonaStats(ctx context.Context, accountID string) (map[string]int, int, int, int, error) {
	states := map[string]int{}
	rows, err := p.Pool.Query(ctx, `SELECT state,count(*) FROM "TopicIdea" WHERE "accountId"=$1 GROUP BY state`, accountID)
	if err != nil {
		return states, 0, 0, 0, err
	}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err == nil {
			states[st] = n
		}
	}
	rows.Close()
	var drafts, records, materials int
	_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "Draft" WHERE "accountId"=$1`, accountID).Scan(&drafts)
	_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "PublishRecord" WHERE "accountId"=$1`, accountID).Scan(&records)
	_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM "Material" WHERE "accountId"=$1`, accountID).Scan(&materials)
	return states, drafts, records, materials, nil
}

// ── Memory ──

func (m *Memory) AccountPersonaRaw(_ context.Context, accountID string) (string, string, error) {
	if m.AgentData != nil {
		if acc, ok := m.AgentData.StudioAccounts[accountID]; ok {
			card := acc.PersonaCard
			if card == "" {
				card = "{}"
			}
			fp := acc.StyleFingerprint
			if fp == "" {
				fp = "{}"
			}
			return card, fp, nil
		}
	}
	return "{}", "{}", nil
}

func (m *Memory) PersonaVersions(_ context.Context, accountID string, take int) ([]PersonaVersionRow, error) {
	var out []PersonaVersionRow
	for _, v := range m.PersonaVersionsSeed {
		if v.AccountID == accountID {
			out = append(out, v.Row)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version > out[j].Version })
	if len(out) > take {
		out = out[:take]
	}
	return out, nil
}

func (m *Memory) PersonaMemories(_ context.Context, workspaceID, accountID string) ([]PersonaMemoryRow, error) {
	var out []PersonaMemoryRow
	for _, e := range m.Memories {
		if e.WorkspaceID != workspaceID {
			continue
		}
		if e.AccountID != nil && *e.AccountID != accountID {
			continue
		}
		out = append(out, PersonaMemoryRow{ID: e.ID, WorkspaceID: e.WorkspaceID, Type: e.Type, Content: e.Content, AccountID: e.AccountID, Confidence: e.Confidence, HitCount: e.HitCount, Active: e.Active})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Active != out[j].Active {
			return out[i].Active
		}
		if out[i].Confidence != out[j].Confidence {
			return out[i].Confidence > out[j].Confidence
		}
		return out[i].HitCount > out[j].HitCount
	})
	return out, nil
}

func (m *Memory) AccountHandle(_ context.Context, accountID string) (string, error) {
	for _, accs := range m.Accounts {
		for _, acc := range accs {
			if acc.ID == accountID {
				return acc.Handle, nil
			}
		}
	}
	return "", nil
}

func (m *Memory) WorkspaceAccountsWithCounts(_ context.Context, workspaceID string) ([]WorkspaceAccountRow, error) {
	var out []WorkspaceAccountRow
	for _, acc := range m.Accounts[workspaceID] {
		drafts, records := 0, 0
		for _, d := range m.Drafts {
			if d.AccountID == acc.ID {
				drafts++
			}
		}
		for _, r := range m.DataRecords {
			if r.AccountID == acc.ID {
				records++
			}
		}
		out = append(out, WorkspaceAccountRow{ID: acc.ID, Name: acc.Name, Platform: acc.Platform, Status: acc.Status, Drafts: drafts, Records: records})
	}
	return out, nil
}

func (m *Memory) PersonaStats(_ context.Context, accountID string) (map[string]int, int, int, int, error) {
	states := map[string]int{}
	for _, t := range m.TopicFulls {
		if t.AccountID == accountID {
			states[t.State]++
		}
	}
	drafts, records := 0, 0
	for _, d := range m.Drafts {
		if d.AccountID == accountID {
			drafts++
		}
	}
	for _, r := range m.DataRecords {
		if r.AccountID == accountID {
			records++
		}
	}
	mats := 0
	for _, mt := range m.Materials {
		if mt.AccountID == accountID {
			mats++
		}
	}
	return states, drafts, records, mats, nil
}
