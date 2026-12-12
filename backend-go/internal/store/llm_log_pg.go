package store

import (
	"context"
	"time"
)

func (p *Postgres) RecordLlmCall(ctx context.Context, row LlmCallRow) error {
	if row.ID == "" {
		row.ID = agentStepID()
	}
	if row.Source == "" {
		row.Source = "unknown"
	}
	_, err := p.Pool.Exec(ctx, `INSERT INTO "LlmCallLog" (id,"tenantId",fn,provider,model,mocked,"promptTokens","completionTokens","costUsd",source,"runId","byJob",degraded)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		row.ID, row.TenantID, row.Fn, row.Provider, row.Model, row.Mocked,
		row.PromptTokens, row.CompletionTokens, row.CostUsd, row.Source, row.RunID, row.ByJob, row.Degraded)
	return err
}

func (p *Postgres) CountLlmCalls(ctx context.Context, tenantID, source string, since time.Time) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "LlmCallLog" WHERE "tenantId"=$1 AND mocked=false AND ($3='' OR source=$3) AND "createdAt">=$2`,
		tenantID, since, source).Scan(&n)
	return n, err
}

func (p *Postgres) CountRunLlmCalls(ctx context.Context, runID string) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "LlmCallLog" WHERE "runId"=$1 AND mocked=false`, runID).Scan(&n)
	return n, err
}

func (p *Postgres) CountTenantCallsSince(ctx context.Context, tenantID string, since time.Time, excludeByJob bool) (int, error) {
	var n int
	q := `SELECT count(*) FROM "LlmCallLog" WHERE "tenantId"=$1 AND mocked=false AND "createdAt">=$2`
	if excludeByJob {
		q += ` AND "byJob" IS NULL`
	}
	err := p.Pool.QueryRow(ctx, q, tenantID, since).Scan(&n)
	return n, err
}
