package store

import (
	"context"
	"sort"
	"time"
)

func (p *Postgres) CreateAgentArtifacts(ctx context.Context, rows []AgentArtifactRow) error {
	for _, r := range rows {
		if r.ID == "" {
			r.ID = agentStepID()
		}
		if _, err := p.Pool.Exec(ctx, `INSERT INTO "AgentArtifact" (id,"runId",kind,"refId",label) VALUES ($1,$2,$3,$4,$5)`,
			r.ID, r.RunID, r.Kind, r.RefID, r.Label); err != nil {
			return err
		}
	}
	return nil
}

func (p *Postgres) ListAgentArtifacts(ctx context.Context, runID string) ([]AgentArtifactRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,"runId",kind,"refId",label,"createdAt" FROM "AgentArtifact" WHERE "runId"=$1 ORDER BY "createdAt" ASC`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentArtifactRow{}
	for rows.Next() {
		var r AgentArtifactRow
		if err := rows.Scan(&r.ID, &r.RunID, &r.Kind, &r.RefID, &r.Label, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (m *Memory) CreateAgentArtifacts(_ context.Context, rows []AgentArtifactRow) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Artifacts == nil {
		m.Artifacts = map[string][]AgentArtifactRow{}
	}
	for _, r := range rows {
		if r.ID == "" {
			r.ID = newCUIDish()
		}
		if r.CreatedAt.IsZero() {
			r.CreatedAt = time.Now()
		}
		m.Artifacts[r.RunID] = append(m.Artifacts[r.RunID], r)
	}
	return nil
}

func (m *Memory) ListAgentArtifacts(_ context.Context, runID string) ([]AgentArtifactRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := append([]AgentArtifactRow{}, m.Artifacts[runID]...)
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}
