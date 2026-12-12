package store

// settings 读面补充（轮5）：为主页/keys/account 三个 GET 端点补齐只读查询。
// 只读、不回填任何密钥明文（providers 的 masked 在 api 层用解密后掩码生成）。

import (
	"context"
	"time"
)

type SettingsReadStore interface {
	LastJobRuns(ctx context.Context, names []string, take int) ([]JobRunRow, error)
	IngestTokensList(ctx context.Context, ws string) ([]IngestTok, error)
	BotsListByWorkspace(ctx context.Context, ws string) ([]BotRec, error)
	WorkspaceShell(ctx context.Context, ws string) (shellEnabled bool, allow string, root *string, mode string, timeoutSec int, cdp *string, err error)
	WorkspaceIngestToken(ctx context.Context, ws string) (string, error)
}

func (p *Postgres) LastJobRuns(ctx context.Context, names []string, take int) ([]JobRunRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,name,track,status,detail,"tenantId","startedAt","finishedAt","durationMs" FROM "JobRun" WHERE name = ANY($1) ORDER BY id DESC LIMIT $2`, names, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []JobRunRow
	for rows.Next() {
		var r JobRunRow
		if err := rows.Scan(&r.ID, &r.Name, &r.Track, &r.Status, &r.Detail, &r.TenantID, &r.StartedAt, &r.FinishedAt, &r.DurationMs); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) IngestTokensList(ctx context.Context, ws string) ([]IngestTok, error) {
	rows, err := p.Pool.Query(ctx, `SELECT t.id,t."workspaceId",t.label,t.token,t."memberId",t."createdAt",t."revokedAt",t."lastUsedAt",COALESCE(m.name,'') FROM "IngestToken" t LEFT JOIN "Member" m ON m.id=t."memberId" WHERE t."workspaceId"=$1 ORDER BY t."revokedAt" ASC NULLS FIRST, t."createdAt" DESC`, ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []IngestTok
	for rows.Next() {
		var t IngestTok
		var revokedAt, lastUsedAt *time.Time
		var memberName string
		if err := rows.Scan(&t.ID, &t.WorkspaceID, &t.Label, &t.Token, &t.MemberID, &t.CreatedAt, &revokedAt, &lastUsedAt, &memberName); err != nil {
			return nil, err
		}
		t.Revoked = revokedAt != nil
		t.LastUsedAt = lastUsedAt
		t.MemberName = memberName
		out = append(out, t)
	}
	return out, rows.Err()
}

func (p *Postgres) BotsListByWorkspace(ctx context.Context, ws string) ([]BotRec, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+botCols+` FROM "BotIntegration" WHERE "workspaceId"=$1 ORDER BY "createdAt" ASC`, ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BotRec
	for rows.Next() {
		var b BotRec
		if err := rows.Scan(&b.ID, &b.WorkspaceID, &b.Provider, &b.Label, &b.PushEvents, &b.PushSchedule, &b.AllowCommands, &b.SecretsEnc, &b.WebhookURL, &b.InboundKey, &b.AgentTemplateID, &b.Enabled); err != nil {
			return nil, err
		}
		out = append(out, BotRec{ID: b.ID, WorkspaceID: b.WorkspaceID, Provider: b.Provider, Enabled: b.Enabled})
	}
	return out, rows.Err()
}

func (p *Postgres) WorkspaceShell(ctx context.Context, ws string) (bool, string, *string, string, int, *string, error) {
	var enabled bool
	var allow string
	var root, cdp *string
	var mode string
	var timeoutSec int
	err := p.Pool.QueryRow(ctx, `SELECT COALESCE("shellEnabled",false), COALESCE("shellAllow",'[]'), "shellRoot", COALESCE("shellExecMode",'allowlist'), COALESCE("shellTimeoutSec",20), "browserCdpUrl" FROM "Workspace" WHERE id=$1`, ws).
		Scan(&enabled, &allow, &root, &mode, &timeoutSec, &cdp)
	return enabled, allow, root, mode, timeoutSec, cdp, err
}

func (p *Postgres) WorkspaceIngestToken(ctx context.Context, ws string) (string, error) {
	var tok *string
	err := p.Pool.QueryRow(ctx, `SELECT "ingestToken" FROM "Workspace" WHERE id=$1`, ws).Scan(&tok)
	if err != nil || tok == nil {
		return "", err
	}
	return *tok, nil
}

// ── Memory ──

func (m *Memory) LastJobRuns(_ context.Context, names []string, take int) ([]JobRunRow, error) {
	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	var out []JobRunRow
	for i := len(m.JobRuns) - 1; i >= 0 && len(out) < take; i-- {
		if want[m.JobRuns[i].Name] {
			out = append(out, m.JobRuns[i])
		}
	}
	return out, nil
}

func (m *Memory) IngestTokensList(_ context.Context, ws string) ([]IngestTok, error) {
	var out []IngestTok
	for _, t := range m.IngestTokens {
		if t.WorkspaceID == ws {
			out = append(out, t)
		}
	}
	return out, nil
}

func (m *Memory) BotsListByWorkspace(_ context.Context, ws string) ([]BotRec, error) {
	var out []BotRec
	for _, b := range m.BotIntegrations {
		if b.WorkspaceID == ws {
			out = append(out, b)
		}
	}
	return out, nil
}

func (m *Memory) WorkspaceShell(_ context.Context, _ string) (bool, string, *string, string, int, *string, error) {
	return false, "[]", nil, "allowlist", 20, nil, nil
}

func (m *Memory) WorkspaceIngestToken(_ context.Context, _ string) (string, error) {
	return "", nil
}
