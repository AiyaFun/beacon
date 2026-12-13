package store

import (
	"context"
	"time"
)

// persona 写面（轮11）：对位 app/(app)/persona/actions.ts 的保存/回滚/记忆增删改。
// 保存 = 更新人设卡 + 版本自增留痕 + persona 记忆去重累加（writeMemory 口径）；
// 回滚 = 把旧快照当一次新编辑（不删后续版本）；记忆改只改 content 并置 0.9 生效。

type PersonaVersionFull struct {
	ID, AccountID, Snapshot string
	Version                 int
}

type PersonaWriteStore interface {
	SavePersona(ctx context.Context, workspaceID, accountID, editedBy, cardJSON, memoryContent string) (nextVersion int, err error)
	PersonaVersionByID(ctx context.Context, id string) (*PersonaVersionFull, error)
	AddMemoryEntry(ctx context.Context, workspaceID, accountID, typ, content string, confidence float64) (string, error)
	SetStyleFingerprint(ctx context.Context, accountID, fpJSON string) error
	UpdateMemoryEntry(ctx context.Context, workspaceID, id, content string) (found, changed bool, err error)
	SetMemoryActive(ctx context.Context, workspaceID, id string, active bool) (found bool, err error)
	DeleteMemoryEntry(ctx context.Context, workspaceID, id string) (bool, error)
}

func (p *Postgres) SavePersona(ctx context.Context, workspaceID, accountID, editedBy, cardJSON, memoryContent string) (int, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE "CreatorAccount" SET "personaCard"=$1 WHERE id=$2`, cardJSON, accountID); err != nil {
		return 0, err
	}
	var last int
	_ = tx.QueryRow(ctx, `SELECT COALESCE(max(version),0) FROM "PersonaVersion" WHERE "accountId"=$1`, accountID).Scan(&last)
	next := last + 1
	if _, err := tx.Exec(ctx, `INSERT INTO "PersonaVersion" (id,"accountId",version,snapshot,"editedBy") VALUES ($1,$2,$3,$4,$5)`, newCUIDish(), accountID, next, cardJSON, editedBy); err != nil {
		return 0, err
	}
	// persona 记忆：同类同内容去重累加（原子自增后钳置信并定 active，同 writeMemory）
	tag, err := tx.Exec(ctx, `UPDATE "MemoryEntry" SET "hitCount"="hitCount"+1 WHERE "workspaceId"=$1 AND "accountId"=$2 AND type='persona' AND content=$3`, workspaceID, accountID, memoryContent)
	if err != nil {
		return 0, err
	}
	if tag.RowsAffected() == 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO "MemoryEntry" (id,"workspaceId","accountId",type,content,confidence,"hitCount",active) VALUES ($1,$2,$3,'persona',$4,1,1,true)`, newCUIDish(), workspaceID, accountID, memoryContent); err != nil {
			return 0, err
		}
	} else {
		if _, err := tx.Exec(ctx, `UPDATE "MemoryEntry" SET confidence=LEAST(1,confidence+0.2), active=("hitCount">=2 OR LEAST(1,confidence+0.2)>=0.7) WHERE "workspaceId"=$1 AND "accountId"=$2 AND type='persona' AND content=$3`, workspaceID, accountID, memoryContent); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return next, nil
}

func (p *Postgres) SetStyleFingerprint(ctx context.Context, accountID, fpJSON string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "CreatorAccount" SET "styleFingerprint"=$1 WHERE id=$2`, fpJSON, accountID)
	return err
}

func (p *Postgres) PersonaVersionByID(ctx context.Context, id string) (*PersonaVersionFull, error) {
	var v PersonaVersionFull
	err := p.Pool.QueryRow(ctx, `SELECT id,"accountId",version,snapshot FROM "PersonaVersion" WHERE id=$1`, id).Scan(&v.ID, &v.AccountID, &v.Version, &v.Snapshot)
	if err != nil {
		return nil, nil
	}
	return &v, nil
}

func (p *Postgres) AddMemoryEntry(ctx context.Context, workspaceID, accountID, typ, content string, confidence float64) (string, error) {
	var existing string
	err := p.Pool.QueryRow(ctx, `SELECT id FROM "MemoryEntry" WHERE "workspaceId"=$1 AND "accountId"=$2 AND type=$3 AND content=$4`, workspaceID, accountID, typ, content).Scan(&existing)
	if err == nil && existing != "" {
		_, _ = p.Pool.Exec(ctx, `UPDATE "MemoryEntry" SET "hitCount"="hitCount"+1, confidence=LEAST(1,confidence+0.2), active=("hitCount"+1>=2 OR LEAST(1,confidence+0.2)>=0.7) WHERE id=$1`, existing)
		return existing, nil
	}
	id := newCUIDish()
	active := typ == "persona" || confidence >= 0.5
	var acc any
	if accountID != "" {
		acc = accountID
	}
	_, err = p.Pool.Exec(ctx, `INSERT INTO "MemoryEntry" (id,"workspaceId","accountId",type,content,confidence,"hitCount",active) VALUES ($1,$2,$3,$4,$5,$6,1,$7)`, id, workspaceID, acc, typ, content, confidence, active)
	if err != nil {
		return "", err
	}
	return id, nil
}

func (p *Postgres) UpdateMemoryEntry(ctx context.Context, workspaceID, id, content string) (bool, bool, error) {
	var cur string
	err := p.Pool.QueryRow(ctx, `SELECT content FROM "MemoryEntry" WHERE id=$1 AND "workspaceId"=$2`, id, workspaceID).Scan(&cur)
	if err != nil {
		return false, false, nil
	}
	if cur == content {
		return true, false, nil
	}
	_, err = p.Pool.Exec(ctx, `UPDATE "MemoryEntry" SET content=$1, confidence=0.9, active=true WHERE id=$2`, content, id)
	return true, err == nil, err
}

func (p *Postgres) SetMemoryActive(ctx context.Context, workspaceID, id string, active bool) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "MemoryEntry" SET active=$1, "updatedAt"=NOW() WHERE id=$2 AND "workspaceId"=$3`, active, id, workspaceID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (p *Postgres) DeleteMemoryEntry(ctx context.Context, workspaceID, id string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `DELETE FROM "MemoryEntry" WHERE id=$1 AND "workspaceId"=$2`, id, workspaceID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (m *Memory) SavePersona(_ context.Context, workspaceID, accountID, editedBy, cardJSON, memoryContent string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.AgentData != nil {
		if acc, ok := m.AgentData.StudioAccounts[accountID]; ok {
			acc.PersonaCard = cardJSON
			m.AgentData.StudioAccounts[accountID] = acc
		}
	}
	next := 0
	for _, v := range m.PersonaVersionsSeed {
		if v.AccountID == accountID && v.Row.Version > next {
			next = v.Row.Version
		}
	}
	next++
	var eb *string
	if editedBy != "" {
		eb = &editedBy
	}
	m.PersonaVersionsSeed = append(m.PersonaVersionsSeed, struct {
		AccountID string
		Row       PersonaVersionRow
	}{AccountID: accountID, Row: PersonaVersionRow{ID: newCUIDish(), Version: next, Snapshot: cardJSON, EditedBy: eb, CreatedAt: time.Now()}})
	// 记忆去重累加
	for i, e := range m.Memories {
		if e.WorkspaceID == workspaceID && e.AccountID != nil && *e.AccountID == accountID && e.Type == "persona" && e.Content == memoryContent {
			m.Memories[i].HitCount++
			m.Memories[i].Confidence += 0.2
			if m.Memories[i].Confidence > 1 {
				m.Memories[i].Confidence = 1
			}
			m.Memories[i].Active = m.Memories[i].HitCount >= 2 || m.Memories[i].Confidence >= 0.7
			return next, nil
		}
	}
	acc := accountID
	m.Memories = append(m.Memories, MemoryEntryRec{ID: newCUIDish(), WorkspaceID: workspaceID, AccountID: &acc, Type: "persona", Content: memoryContent, Confidence: 1, HitCount: 1, Active: true})
	return next, nil
}

func (m *Memory) SetStyleFingerprint(_ context.Context, accountID, fpJSON string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.AgentData == nil {
		return nil
	}
	if acc, ok := m.AgentData.StudioAccounts[accountID]; ok {
		acc.StyleFingerprint = fpJSON
		m.AgentData.StudioAccounts[accountID] = acc
	}
	return nil
}

func (m *Memory) PersonaVersionByID(_ context.Context, id string) (*PersonaVersionFull, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, v := range m.PersonaVersionsSeed {
		if v.Row.ID == id {
			return &PersonaVersionFull{ID: v.Row.ID, AccountID: v.AccountID, Version: v.Row.Version, Snapshot: v.Row.Snapshot}, nil
		}
	}
	return nil, nil
}

func (m *Memory) AddMemoryEntry(_ context.Context, workspaceID, accountID, typ, content string, confidence float64) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, e := range m.Memories {
		sameAcc := (e.AccountID == nil && accountID == "") || (e.AccountID != nil && *e.AccountID == accountID)
		if e.WorkspaceID == workspaceID && sameAcc && e.Type == typ && e.Content == content {
			m.Memories[i].HitCount++
			m.Memories[i].Confidence += 0.2
			if m.Memories[i].Confidence > 1 {
				m.Memories[i].Confidence = 1
			}
			m.Memories[i].Active = m.Memories[i].HitCount >= 2 || m.Memories[i].Confidence >= 0.7
			return e.ID, nil
		}
	}
	id := newCUIDish()
	var acc *string
	if accountID != "" {
		acc = &accountID
	}
	m.Memories = append(m.Memories, MemoryEntryRec{ID: id, WorkspaceID: workspaceID, AccountID: acc, Type: typ, Content: content, Confidence: confidence, HitCount: 1, Active: typ == "persona" || confidence >= 0.5})
	return id, nil
}

func (m *Memory) UpdateMemoryEntry(_ context.Context, workspaceID, id, content string) (bool, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, e := range m.Memories {
		if e.ID == id && e.WorkspaceID == workspaceID {
			if e.Content == content {
				return true, false, nil
			}
			m.Memories[i].Content = content
			m.Memories[i].Confidence = 0.9
			m.Memories[i].Active = true
			return true, true, nil
		}
	}
	return false, false, nil
}

func (m *Memory) SetMemoryActive(_ context.Context, workspaceID, id string, active bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, e := range m.Memories {
		if e.ID == id && e.WorkspaceID == workspaceID {
			m.Memories[i].Active = active
			return true, nil
		}
	}
	return false, nil
}

func (m *Memory) DeleteMemoryEntry(_ context.Context, workspaceID, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, e := range m.Memories {
		if e.ID == id && e.WorkspaceID == workspaceID {
			m.Memories = append(m.Memories[:i], m.Memories[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}
