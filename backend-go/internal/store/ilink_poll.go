package store

// iLink 收信监督者的数据面（轮19）：只列已启用微信机器人、按 id 现读、状态回写
// （secretsEnc 整体回写 + lastError/最近收发时间）。游标在 secrets 内（ilinkCursor），
// 与 TS writeBotSecrets 同一落点；token 只在内存流转，绝不进日志。

import (
	"context"
	"time"
)

// IlinkBotRow 监督者需要的一行。
type IlinkBotRow struct {
	ID, WorkspaceID, Provider string
	Enabled                   bool
	SecretsEnc                string
	AllowCommands             string
	AgentTemplateID           *string
	InboundKey                *string
}

// IlinkPollStore 监督者数据面（PG + Memory 同契约）。
type IlinkPollStore interface {
	IlinkBots(ctx context.Context) ([]IlinkBotRow, error)
	IlinkBotByID(ctx context.Context, id string) (*IlinkBotRow, error)
	// IlinkStateUpdate 回写 secrets 与状态：lastError=nil 表示不改动；非 nil 空串表示清空。
	IlinkStateUpdate(ctx context.Context, id, secretsEnc string, lastError *string, touchInbound, touchOutbound bool) error
}

const ilinkBotCols = `id,"workspaceId",provider,enabled,COALESCE("secretsEnc",''),COALESCE("allowCommands",'[]'),"agentTemplateId","inboundKey"`

func scanIlinkBot(scan func(...any) error) (*IlinkBotRow, error) {
	var b IlinkBotRow
	if err := scan(&b.ID, &b.WorkspaceID, &b.Provider, &b.Enabled, &b.SecretsEnc, &b.AllowCommands, &b.AgentTemplateID, &b.InboundKey); err != nil {
		return nil, nil
	}
	return &b, nil
}

func (p *Postgres) IlinkBots(ctx context.Context) ([]IlinkBotRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+ilinkBotCols+` FROM "BotIntegration" WHERE provider='wechat' AND enabled=true`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []IlinkBotRow
	for rows.Next() {
		b, err := scanIlinkBot(rows.Scan)
		if err != nil {
			return nil, err
		}
		if b != nil {
			out = append(out, *b)
		}
	}
	return out, rows.Err()
}

func (p *Postgres) IlinkBotByID(ctx context.Context, id string) (*IlinkBotRow, error) {
	return scanIlinkBot(p.Pool.QueryRow(ctx, `SELECT `+ilinkBotCols+` FROM "BotIntegration" WHERE id=$1`, id).Scan)
}

func (p *Postgres) IlinkStateUpdate(ctx context.Context, id, secretsEnc string, lastError *string, touchInbound, touchOutbound bool) error {
	now := time.Now()
	var inAt, outAt *time.Time
	if touchInbound {
		inAt = &now
	}
	if touchOutbound {
		outAt = &now
	}
	if lastError == nil {
		_, err := p.Pool.Exec(ctx, `UPDATE "BotIntegration" SET "secretsEnc"=$2, "lastInboundAt"=COALESCE($3,"lastInboundAt"), "lastOutboundAt"=COALESCE($4,"lastOutboundAt"), "updatedAt"=now() WHERE id=$1`,
			id, secretsEnc, inAt, outAt)
		return err
	}
	var le *string
	if *lastError != "" {
		le = lastError
	}
	_, err := p.Pool.Exec(ctx, `UPDATE "BotIntegration" SET "secretsEnc"=$2, "lastError"=$3, "lastInboundAt"=COALESCE($4,"lastInboundAt"), "lastOutboundAt"=COALESCE($5,"lastOutboundAt"), "updatedAt"=now() WHERE id=$1`,
		id, secretsEnc, le, inAt, outAt)
	return err
}

// ── Memory ──

func (m *Memory) IlinkBots(_ context.Context) ([]IlinkBotRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []IlinkBotRow
	for _, b := range m.BotIntegrations {
		if b.Provider == "wechat" && b.Enabled {
			out = append(out, IlinkBotRow{ID: b.ID, WorkspaceID: b.WorkspaceID, Provider: b.Provider, Enabled: b.Enabled, SecretsEnc: b.SecretsEnc, AllowCommands: b.AllowCommands, AgentTemplateID: b.AgentTemplateID, InboundKey: b.InboundKey})
		}
	}
	return out, nil
}

func (m *Memory) IlinkBotByID(_ context.Context, id string) (*IlinkBotRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, b := range m.BotIntegrations {
		if b.ID == id {
			r := IlinkBotRow{ID: b.ID, WorkspaceID: b.WorkspaceID, Provider: b.Provider, Enabled: b.Enabled, SecretsEnc: b.SecretsEnc, AllowCommands: b.AllowCommands, AgentTemplateID: b.AgentTemplateID, InboundKey: b.InboundKey}
			return &r, nil
		}
	}
	return nil, nil
}

func (m *Memory) IlinkStateUpdate(_ context.Context, id, secretsEnc string, lastError *string, touchInbound, touchOutbound bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, b := range m.BotIntegrations {
		if b.ID == id {
			m.BotIntegrations[i].SecretsEnc = secretsEnc
		}
	}
	if m.IlinkMeta == nil {
		m.IlinkMeta = map[string]*BotChannelRow{}
	}
	row, ok := m.IlinkMeta[id]
	if !ok {
		row = &BotChannelRow{}
		m.IlinkMeta[id] = row
	}
	if lastError != nil {
		if *lastError == "" {
			row.LastError = nil
		} else {
			v := *lastError
			row.LastError = &v
		}
	}
	now := time.Now()
	if touchInbound {
		row.LastInboundAt = &now
	}
	if touchOutbound {
		row.LastOutboundAt = &now
	}
	return nil
}
