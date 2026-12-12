package store

import (
	"context"
	"time"
)

// ── 能力注册表读面（对位 TS lib/capabilities/registry 的取数）──

type AbilityTemplate struct {
	ID, Name, Emoji, AgentConfig string
}

type AbilityChannel struct {
	ID, Provider, Label string
	Enabled             bool
	LastError           *string
	LastOutboundAt      *time.Time
	AgentTemplateID     *string
}

type AbilityStepStat struct {
	Tool      string
	OK        bool
	CreatedAt time.Time
	Args      string
}

type AbilitiesReadStore interface {
	AbilityTemplates(ctx context.Context, tenantID string) ([]AbilityTemplate, error)
	AbilityChannels(ctx context.Context, workspaceID string) ([]AbilityChannel, error)
	AbilityModelProviders(ctx context.Context, tenantID string) ([][2]string, error)
	AbilityPlatformProviderCount(ctx context.Context) (int, error)
	AbilityLastClaim(ctx context.Context, workspaceID string) (*time.Time, error)
	AbilityStepStats(ctx context.Context, workspaceID string, since time.Time) ([]AbilityStepStat, error)
}

func (p *Postgres) AbilityTemplates(ctx context.Context, tenantID string) ([]AbilityTemplate, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,name,emoji,COALESCE("agentConfig",'') FROM "WorkflowTemplate" WHERE enabled=true AND mode='autonomous' AND ("isBuiltin"=true OR "tenantId"=$1)`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AbilityTemplate{}
	for rows.Next() {
		var t AbilityTemplate
		if err := rows.Scan(&t.ID, &t.Name, &t.Emoji, &t.AgentConfig); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (p *Postgres) AbilityChannels(ctx context.Context, workspaceID string) ([]AbilityChannel, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,provider,COALESCE(label,''),enabled,"lastError","lastOutboundAt","agentTemplateId" FROM "BotIntegration" WHERE "workspaceId"=$1`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AbilityChannel{}
	for rows.Next() {
		var c AbilityChannel
		if err := rows.Scan(&c.ID, &c.Provider, &c.Label, &c.Enabled, &c.LastError, &c.LastOutboundAt, &c.AgentTemplateID); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (p *Postgres) AbilityModelProviders(ctx context.Context, tenantID string) ([][2]string, error) {
	rows, err := p.Pool.Query(ctx, `SELECT label,COALESCE(status,'') FROM "ModelProvider" WHERE "tenantId"=$1`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := [][2]string{}
	for rows.Next() {
		var v [2]string
		if err := rows.Scan(&v[0], &v[1]); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (p *Postgres) AbilityPlatformProviderCount(ctx context.Context) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "PlatformProvider" WHERE enabled=true`).Scan(&n)
	return n, err
}

func (p *Postgres) AbilityLastClaim(ctx context.Context, workspaceID string) (*time.Time, error) {
	var t *time.Time
	err := p.Pool.QueryRow(ctx, `SELECT "claimedAt" FROM "BrowserTask" WHERE "workspaceId"=$1 AND "claimedAt" IS NOT NULL ORDER BY "claimedAt" DESC LIMIT 1`, workspaceID).Scan(&t)
	if err != nil {
		return nil, nil
	}
	return t, nil
}

func (p *Postgres) AbilityStepStats(ctx context.Context, workspaceID string, since time.Time) ([]AbilityStepStat, error) {
	rows, err := p.Pool.Query(ctx, `SELECT COALESCE(s.tool,''),s.ok,s."createdAt",COALESCE(s.args,'') FROM "AgentStep" s JOIN "AgentRun" r ON r.id=s."runId" WHERE r."workspaceId"=$1 AND s.kind='tool_result' AND s."createdAt">=$2 ORDER BY s."createdAt" DESC LIMIT 5000`, workspaceID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AbilityStepStat{}
	for rows.Next() {
		var v AbilityStepStat
		if err := rows.Scan(&v.Tool, &v.OK, &v.CreatedAt, &v.Args); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (m *Memory) AbilityTemplates(_ context.Context, _ string) ([]AbilityTemplate, error) {
	return []AbilityTemplate{}, nil
}

func (m *Memory) AbilityChannels(_ context.Context, _ string) ([]AbilityChannel, error) {
	return []AbilityChannel{}, nil
}

func (m *Memory) AbilityModelProviders(_ context.Context, _ string) ([][2]string, error) {
	return [][2]string{}, nil
}

func (m *Memory) AbilityPlatformProviderCount(_ context.Context) (int, error) { return 0, nil }

func (m *Memory) AbilityLastClaim(_ context.Context, _ string) (*time.Time, error) { return nil, nil }

func (m *Memory) AbilityStepStats(_ context.Context, _ string, _ time.Time) ([]AbilityStepStat, error) {
	return []AbilityStepStat{}, nil
}
