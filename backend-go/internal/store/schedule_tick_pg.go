package store

import (
	"context"
	"time"
)

const scheduleTickCols = `id,"workspaceId","accountId","targetKind","templateId","taskPresetId","atHour","atMinute",weekdays,enabled,"failStreak","lastRunDay"`

func scanScheduleTick(row interface{ Scan(...any) error }) (*ScheduleTickRow, error) {
	var r ScheduleTickRow
	if err := row.Scan(&r.ID, &r.WorkspaceID, &r.AccountID, &r.TargetKind, &r.TemplateID, &r.TaskPresetID, &r.AtHour, &r.AtMinute, &r.Weekdays, &r.Enabled, &r.FailStreak, &r.LastRunDay); err != nil {
		return nil, err
	}
	return &r, nil
}

func (p *Postgres) ListSchedulesForHours(ctx context.Context, hours []int, limit int) ([]ScheduleTickRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+scheduleTickCols+` FROM "ScheduledAgent" WHERE enabled=true AND "atHour"=ANY($1) LIMIT $2`, hours, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScheduleTickRow{}
	for rows.Next() {
		r, err := scanScheduleTick(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func (p *Postgres) CountScheduleRunsToday(ctx context.Context, workspaceID, dayKey string) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "ScheduledAgent" WHERE "workspaceId"=$1 AND "lastRunDay"=$2`, workspaceID, dayKey).Scan(&n)
	return n, err
}

func (p *Postgres) ClaimScheduleRun(ctx context.Context, id, dayKey string, at time.Time) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "ScheduledAgent" SET "lastRunDay"=$2,"lastRunAt"=$3,"lastStatus"='running',"lastError"=NULL WHERE id=$1`, id, dayKey, at)
	return err
}

func (p *Postgres) MarkScheduleOutcome(ctx context.Context, id string, ok bool, errMsg string, autoPauseAt int) (bool, error) {
	if ok {
		_, err := p.Pool.Exec(ctx, `UPDATE "ScheduledAgent" SET "lastStatus"='ok',"lastError"=NULL,"failStreak"=0 WHERE id=$1`, id)
		return false, err
	}
	var streak int
	err := p.Pool.QueryRow(ctx, `UPDATE "ScheduledAgent" SET "lastStatus"='failed',"lastError"=$2,"failStreak"="failStreak"+1 WHERE id=$1 RETURNING "failStreak"`, id, errMsg).Scan(&streak)
	if err != nil {
		return false, err
	}
	if streak >= autoPauseAt {
		_, err = p.Pool.Exec(ctx, `UPDATE "ScheduledAgent" SET enabled=false WHERE id=$1`, id)
		return true, err
	}
	return false, nil
}

func (p *Postgres) MarkScheduleSkipped(ctx context.Context, id, why string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "ScheduledAgent" SET "lastStatus"='skipped',"lastError"=$2 WHERE id=$1`, id, why)
	return err
}
