package store

import (
	"context"
	"time"
)

func (p *Postgres) CreateJobRun(ctx context.Context, name, track string) (string, error) {
	id := agentStepID()
	_, err := p.Pool.Exec(ctx, `INSERT INTO "JobRun"(id,name,track,status,"startedAt") VALUES($1,$2,$3,'running',now())`, id, name, track)
	return id, err
}

func (p *Postgres) FinishJobRun(ctx context.Context, id, status string, detail string, finishedAt time.Time, durationMs int) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "JobRun" SET status=$2,detail=$3,"finishedAt"=$4,"durationMs"=$5 WHERE id=$1`, id, status, detail, finishedAt, durationMs)
	return err
}
