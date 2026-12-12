package store

import (
	"context"
	"sort"
	"time"
)

func (p *Postgres) AppendRunNote(ctx context.Context, runID, text string) error {
	_, err := p.Pool.Exec(ctx, `INSERT INTO "AgentRunNote" (id,"runId",text) VALUES ($1,$2,$3)`, agentStepID(), runID, text)
	return err
}

func (p *Postgres) DrainRunNotes(ctx context.Context, runID string) ([]RunNoteRow, error) {
	rows, err := p.Pool.Query(ctx, `UPDATE "AgentRunNote" SET "consumedAt"=now() WHERE "runId"=$1 AND "consumedAt" IS NULL RETURNING id,"runId",text,"consumedAt","createdAt"`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RunNoteRow{}
	for rows.Next() {
		var r RunNoteRow
		if err := rows.Scan(&r.ID, &r.RunID, &r.Text, &r.ConsumedAt, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) RecentRunNotes(ctx context.Context, runIDs []string, limit int) ([]RunNoteRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,"runId",text,"consumedAt","createdAt" FROM "AgentRunNote" WHERE "runId"=ANY($1) ORDER BY "createdAt" DESC LIMIT $2`, runIDs, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RunNoteRow{}
	for rows.Next() {
		var r RunNoteRow
		if err := rows.Scan(&r.ID, &r.RunID, &r.Text, &r.ConsumedAt, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (m *Memory) AppendRunNote(_ context.Context, runID, text string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.RunNotes == nil {
		m.RunNotes = map[string][]RunNoteRow{}
	}
	m.RunNotes[runID] = append(m.RunNotes[runID], RunNoteRow{ID: newCUIDish(), RunID: runID, Text: text, CreatedAt: time.Now()})
	return nil
}

func (m *Memory) DrainRunNotes(_ context.Context, runID string) ([]RunNoteRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []RunNoteRow{}
	now := time.Now()
	for i, n := range m.RunNotes[runID] {
		if n.ConsumedAt == nil {
			c := now
			m.RunNotes[runID][i].ConsumedAt = &c
			out = append(out, m.RunNotes[runID][i])
		}
	}
	return out, nil
}

func (m *Memory) RecentRunNotes(_ context.Context, runIDs []string, limit int) ([]RunNoteRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	want := map[string]bool{}
	for _, id := range runIDs {
		want[id] = true
	}
	out := []RunNoteRow{}
	for id, notes := range m.RunNotes {
		if want[id] {
			out = append(out, notes...)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
