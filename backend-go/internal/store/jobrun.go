package store

import (
	"context"
	"time"
)

// JobRun 记账（对位 prisma JobRun）：worker 调度每次执行插 running、结束更新 ok/failed+detail+durationMs。
type JobRunRow struct {
	ID, Name, Track, Status string
	Detail, TenantID        *string
	StartedAt               time.Time
	FinishedAt              *time.Time
	DurationMs              *int
}

type JobRunStore interface {
	CreateJobRun(ctx context.Context, name, track string) (string, error)
	FinishJobRun(ctx context.Context, id, status string, detail string, finishedAt time.Time, durationMs int) error
}
