package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const agentRunCols = `id,"workspaceId","accountId","memberId",goal,status,messages,pending,"waitingOn","leaseUntil","quotaResumeAt","botChatRef","botMessageId",answer,error,steps,rounds,episode,"authMode","preauthorizedTools","callBudget",origin,"agentTemplateId","toolAllowlist","scheduledAgentId","parentRunId","providerId","createdAt","updatedAt"`

func scanAgentRun(row interface {
	Scan(dest ...any) error
}) (*AgentRunRecord, error) {
	var r AgentRunRecord
	err := row.Scan(&r.ID, &r.WorkspaceID, &r.AccountID, &r.MemberID, &r.Goal, &r.Status, &r.Messages, &r.Pending, &r.WaitingOn, &r.LeaseUntil, &r.QuotaResumeAt, &r.BotChatRef, &r.BotMessageID, &r.Answer, &r.Error, &r.Steps, &r.Rounds, &r.Episode, &r.AuthMode, &r.PreauthorizedTools, &r.CallBudget, &r.Origin, &r.AgentTemplateID, &r.ToolAllowlist, &r.ScheduledAgentID, &r.ParentRunID, &r.ProviderID, &r.CreatedAt, &r.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &r, nil
}

func (p *Postgres) CreateAgentRun(ctx context.Context, rec AgentRunRecord) error {
	if rec.Messages == "" {
		rec.Messages = "[]"
	}
	if rec.PreauthorizedTools == "" {
		rec.PreauthorizedTools = "[]"
	}
	if rec.ToolAllowlist == "" {
		rec.ToolAllowlist = "[]"
	}
	if rec.AuthMode == "" {
		rec.AuthMode = "confirm_each"
	}
	if rec.Origin == "" {
		rec.Origin = "manual"
	}
	_, err := p.Pool.Exec(ctx, `INSERT INTO "AgentRun" (id,"workspaceId","accountId","memberId",goal,status,messages,pending,"waitingOn","leaseUntil","quotaResumeAt","botChatRef","botMessageId",answer,error,steps,rounds,episode,"authMode","preauthorizedTools","callBudget",origin,"agentTemplateId","toolAllowlist","scheduledAgentId","parentRunId","providerId") VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27)`,
		rec.ID, rec.WorkspaceID, rec.AccountID, rec.MemberID, rec.Goal, rec.Status, rec.Messages, rec.Pending, rec.WaitingOn, rec.LeaseUntil, rec.QuotaResumeAt, rec.BotChatRef, rec.BotMessageID, rec.Answer, rec.Error, rec.Steps, rec.Rounds, rec.Episode, rec.AuthMode, rec.PreauthorizedTools, rec.CallBudget, rec.Origin, rec.AgentTemplateID, rec.ToolAllowlist, rec.ScheduledAgentID, rec.ParentRunID, rec.ProviderID)
	return err
}

func (p *Postgres) GetAgentRun(ctx context.Context, workspaceID, id string) (*AgentRunRecord, error) {
	return scanAgentRun(p.Pool.QueryRow(ctx, `SELECT `+agentRunCols+` FROM "AgentRun" WHERE id=$1 AND "workspaceId"=$2`, id, workspaceID))
}

func (p *Postgres) GetAgentRunByID(ctx context.Context, id string) (*AgentRunRecord, error) {
	return scanAgentRun(p.Pool.QueryRow(ctx, `SELECT `+agentRunCols+` FROM "AgentRun" WHERE id=$1`, id))
}

func (p *Postgres) ListAgentRuns(ctx context.Context, workspaceID string, limit int) ([]AgentRunRecord, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := p.Pool.Query(ctx, `SELECT `+agentRunCols+` FROM "AgentRun" WHERE "workspaceId"=$1 ORDER BY "createdAt" DESC LIMIT $2`, workspaceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentRunRecord{}
	for rows.Next() {
		r, err := scanAgentRun(rows)
		if err == nil && r != nil {
			out = append(out, *r)
		}
	}
	return out, rows.Err()
}

// agentPatchSQL 把 patch 拼成 SET 片段（值全走参数，绝不拼用户输入）。
func agentPatchSQL(patch AgentRunPatch, args []any) (string, []any) {
	sets := []string{}
	add := func(col string, v any) {
		args = append(args, v)
		sets = append(sets, fmt.Sprintf("%s=$%d", col, len(args)))
	}
	if patch.Messages != nil {
		add("messages", *patch.Messages)
	}
	if patch.ClearPending {
		sets = append(sets, "pending=NULL")
	} else if patch.Pending != nil {
		add("pending", *patch.Pending)
	}
	if patch.ClearWaitingOn {
		sets = append(sets, `"waitingOn"=NULL`)
	} else if patch.WaitingOn != nil {
		add(`"waitingOn"`, *patch.WaitingOn)
	}
	if patch.ClearAnswer {
		sets = append(sets, "answer=NULL")
	} else if patch.Answer != nil {
		add("answer", *patch.Answer)
	}
	if patch.ClearError {
		sets = append(sets, "error=NULL")
	} else if patch.Error != nil {
		add("error", *patch.Error)
	}
	if patch.ClearLease {
		sets = append(sets, `"leaseUntil"=NULL`)
	} else if patch.LeaseUntil != nil {
		add(`"leaseUntil"`, *patch.LeaseUntil)
	}
	if patch.ClearQuotaResumeAt {
		sets = append(sets, `"quotaResumeAt"=NULL`)
	} else if patch.QuotaResumeAt != nil {
		add(`"quotaResumeAt"`, *patch.QuotaResumeAt)
	}
	if patch.Steps != nil {
		add("steps", *patch.Steps)
	}
	if patch.Rounds != nil {
		add("rounds", *patch.Rounds)
	}
	if patch.Episode != nil {
		add("episode", *patch.Episode)
	}
	if patch.CallBudget != nil {
		add(`"callBudget"`, *patch.CallBudget)
	}
	return strings.Join(sets, ","), args
}

func (p *Postgres) TransitionAgentRun(ctx context.Context, id string, from []string, to string, patch AgentRunPatch) (bool, error) {
	if len(from) == 0 {
		return false, nil
	}
	args := []any{id}
	ph := make([]string, 0, len(from))
	for _, f := range from {
		args = append(args, f)
		ph = append(ph, fmt.Sprintf("$%d", len(args)))
	}
	setSQL, args := agentPatchSQL(patch, args)
	args = append(args, to)
	statusSet := fmt.Sprintf("status=$%d", len(args))
	sets := statusSet
	if setSQL != "" {
		sets += "," + setSQL
	}
	sets += `,"updatedAt"=now()`
	tag, err := p.Pool.Exec(ctx, `UPDATE "AgentRun" SET `+sets+` WHERE id=$1 AND status IN (`+strings.Join(ph, ",")+`)`, args...)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (p *Postgres) PatchAgentRun(ctx context.Context, id, expectStatus string, patch AgentRunPatch) (bool, error) {
	return p.TransitionAgentRun(ctx, id, []string{expectStatus}, expectStatus, patch)
}

func (p *Postgres) AppendAgentStep(ctx context.Context, step AgentStepRecord) error {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	seq := step.Seq
	if seq <= 0 {
		if err := tx.QueryRow(ctx, `SELECT steps FROM "AgentRun" WHERE id=$1 FOR UPDATE`, step.RunID).Scan(&seq); err != nil {
			return nil // 运行不存在：与内存实现一致静默（流水无处可挂）
		}
		seq++
	}
	if _, err := tx.Exec(ctx, `INSERT INTO "AgentStep" (id,"runId",seq,kind,tool,args,result,ok) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, agentStepID(), step.RunID, seq, step.Kind, step.Tool, step.Args, step.Result, step.OK); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE "AgentRun" SET steps=GREATEST(steps,$2),"updatedAt"=now() WHERE id=$1`, step.RunID, seq); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *Postgres) ListAgentSteps(ctx context.Context, runID string) ([]AgentStepRecord, error) {
	rows, err := p.Pool.Query(ctx, `SELECT seq,kind,COALESCE(tool,''),COALESCE(args,''),COALESCE(result,''),ok FROM "AgentStep" WHERE "runId"=$1 ORDER BY seq ASC`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentStepRecord{}
	for rows.Next() {
		var s AgentStepRecord
		s.RunID = runID
		if err := rows.Scan(&s.Seq, &s.Kind, &s.Tool, &s.Args, &s.Result, &s.OK); err == nil {
			out = append(out, s)
		}
	}
	return out, rows.Err()
}

func (p *Postgres) CountAgentSteps(ctx context.Context, runID, kind, tool string) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "AgentStep" WHERE "runId"=$1 AND ($2='' OR kind=$2) AND ($3='' OR tool=$3)`, runID, kind, tool).Scan(&n)
	return n, err
}

func (p *Postgres) CountAgentRunsByStatus(ctx context.Context, workspaceID, status string) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "AgentRun" WHERE "workspaceId"=$1 AND status=$2`, workspaceID, status).Scan(&n)
	return n, err
}

func (p *Postgres) ListAgentRunsWaitingOn(ctx context.Context, token string) ([]AgentRunRecord, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+agentRunCols+` FROM "AgentRun" WHERE status='waiting_browser' AND "waitingOn"=$1 ORDER BY "createdAt" ASC`, token)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentRunRecord{}
	for rows.Next() {
		r, err := scanAgentRun(rows)
		if err == nil && r != nil {
			out = append(out, *r)
		}
	}
	return out, rows.Err()
}

func (p *Postgres) ClaimAgentLease(ctx context.Context, id string, now time.Time, leaseUntil time.Time) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "AgentRun" SET "leaseUntil"=$3,"updatedAt"=now() WHERE id=$1 AND status='running' AND ("leaseUntil" IS NULL OR "leaseUntil"<$2)`, id, now, leaseUntil)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func agentStepID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "c" + hex.EncodeToString(b)
}

func (p *Postgres) ListAgentRunsByStatus(ctx context.Context, status string, limit int) ([]AgentRunRecord, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+agentRunCols+` FROM "AgentRun" WHERE status=$1 ORDER BY "createdAt" ASC LIMIT $2`, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentRunRecord{}
	for rows.Next() {
		r, err := scanAgentRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func (p *Postgres) ClaimPendingCall(ctx context.Context, id string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "AgentRun" SET pending=NULL WHERE id=$1 AND status='awaiting_confirm' AND pending IS NOT NULL`, id)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}
