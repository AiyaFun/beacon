package store

// notifications（消息渠道）域读面（轮6）：BotIntegration 渠道行（含最近收发/错误）
// + BotConversation 会话画像 + 智能体选项。密钥只回掩码在 api 层处理，本层只读原文列。

import (
	"context"
	"time"
)

type BotChannelRow struct {
	BotRec
	LastOutboundAt *time.Time
	LastInboundAt  *time.Time
	LastError      *string
}

type BotChatRow struct {
	IntegrationID string     `json:"integrationId"`
	ChatID        string     `json:"chatId"`
	ChatType      string     `json:"chatType"`
	ChatName      *string    `json:"chatName"`
	MsgCount      int        `json:"msgCount"`
	LastMessageAt *time.Time `json:"lastMessageAt"`
	AccountName   *string    `json:"accountName"`
	Senders       string     `json:"-"`
}

type AgentOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type NotificationsReadStore interface {
	BotsChannelRows(ctx context.Context, ws string) ([]BotChannelRow, error)
	BotChatsByWorkspace(ctx context.Context, ws string) ([]BotChatRow, error)
	AgentOptions(ctx context.Context, tenantID string) ([]AgentOption, error)
}

func (p *Postgres) BotsChannelRows(ctx context.Context, ws string) ([]BotChannelRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT `+botCols+`,"lastOutboundAt","lastInboundAt","lastError" FROM "BotIntegration" WHERE "workspaceId"=$1 ORDER BY "createdAt" ASC`, ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BotChannelRow
	for rows.Next() {
		var b BotChannelRow
		if err := rows.Scan(&b.ID, &b.WorkspaceID, &b.Provider, &b.Label, &b.PushEvents, &b.PushSchedule, &b.AllowCommands, &b.SecretsEnc, &b.WebhookURL, &b.InboundKey, &b.AgentTemplateID, &b.Enabled, &b.LastOutboundAt, &b.LastInboundAt, &b.LastError); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (p *Postgres) BotChatsByWorkspace(ctx context.Context, ws string) ([]BotChatRow, error) {
	rows, err := p.Pool.Query(ctx, `SELECT c."integrationId",c."chatId",COALESCE(c."chatType",'unknown'),c."chatName",c."msgCount",c."lastMessageAt",a.name,c.senders FROM "BotConversation" c LEFT JOIN "CreatorAccount" a ON a.id=c."accountId" WHERE c."workspaceId"=$1 ORDER BY c."lastMessageAt" DESC NULLS LAST, c."updatedAt" DESC`, ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BotChatRow
	for rows.Next() {
		var r BotChatRow
		if err := rows.Scan(&r.IntegrationID, &r.ChatID, &r.ChatType, &r.ChatName, &r.MsgCount, &r.LastMessageAt, &r.AccountName, &r.Senders); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) AgentOptions(ctx context.Context, tenantID string) ([]AgentOption, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,name,emoji FROM "WorkflowTemplate" WHERE "isBuiltin"=true OR "tenantId"=$1 ORDER BY "isBuiltin" DESC, "createdAt" ASC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentOption
	for rows.Next() {
		var id, name, emoji string
		if err := rows.Scan(&id, &name, &emoji); err != nil {
			return nil, err
		}
		out = append(out, AgentOption{ID: id, Name: emoji + " " + name})
	}
	return out, rows.Err()
}

// ── Memory ──

func (m *Memory) BotsChannelRows(_ context.Context, ws string) ([]BotChannelRow, error) {
	var out []BotChannelRow
	for _, b := range m.BotIntegrations {
		if b.WorkspaceID == ws {
			out = append(out, BotChannelRow{BotRec: b})
		}
	}
	return out, nil
}

func (m *Memory) BotChatsByWorkspace(_ context.Context, _ string) ([]BotChatRow, error) {
	return m.BotChatsSeed, nil
}

func (m *Memory) AgentOptions(_ context.Context, tenantID string) ([]AgentOption, error) {
	var out []AgentOption
	for _, t := range m.WfTemplates {
		if t.IsBuiltin || (t.TenantID != nil && *t.TenantID == tenantID) {
			out = append(out, AgentOption{ID: t.ID, Name: t.Emoji + " " + t.Name})
		}
	}
	return out, nil
}
