package store

import (
	"context"
	"time"
)

// ── settings 其余子域数据层 ──

type KeysProvider struct {
	ID, TenantID, Label, Vendor, BaseURL, Model, Region, Routing, Status string
	IsDefault                                                            bool
	// APIKeyEnc 仅写入用（加密后的 apiKey），列表读取不回填。
	APIKeyEnc string
}

type PublishCred struct {
	ID, AccountID, Platform, AppID, Status string
	TokenEnc, ExternalUID                  *string
	TokenExpiresAt                         *time.Time
}

type BotRec struct {
	ID, WorkspaceID, Provider, Label, PushEvents, PushSchedule, AllowCommands, SecretsEnc string
	WebhookURL, InboundKey, AgentTemplateID                                               *string
	Enabled                                                                               bool
}

type IngestTok struct {
	ID, WorkspaceID, Label, Token string
	MemberID                      *string
	MemberName                    string
	CreatedAt                     time.Time
	LastUsedAt                    *time.Time
	Revoked                       bool
	// TokenHash 仅写入用（sha256 hex）。
	TokenHash string
}

type CodeRec struct {
	ID, Code string
	Attempts int
}

type SettingsStore interface {
	GetAutomation(ctx context.Context, ws string) (string, error)
	SetAutomation(ctx context.Context, ws, cfg string) error

	MemberPassword(ctx context.Context, memberID string) (hash *string, found bool, err error)
	SetMemberPassword(ctx context.Context, memberID, hash string) error

	ProvidersList(ctx context.Context, tenantID string) ([]KeysProvider, error)
	// ProvidersForLLM 选路专用读：带 APIKeyEnc（仅服务端内存流转，绝不进任何响应）。
	ProvidersForLLM(ctx context.Context, tenantID string) ([]KeysProvider, error)
	ProviderCreate(ctx context.Context, rec KeysProvider) (string, error)
	ProviderDelete(ctx context.Context, tenantID, id string) error
	ProviderSetDefault(ctx context.Context, tenantID, id string) error
	ProviderSetRouting(ctx context.Context, id, routing string) error

	PublishCredGet(ctx context.Context, accountID, platform string) (*PublishCred, error)
	PublishCredUpsert(ctx context.Context, accountID, platform, appID, secretEnc string, linkURL *string) error
	PublishCredDelete(ctx context.Context, accountID, platform string) error

	BotGet(ctx context.Context, ws, id string) (*BotRec, error)
	BotByInboundKey(ctx context.Context, key string) (*BotRec, error)
	BotCreate(ctx context.Context, rec BotRec) (string, error)
	BotUpdate(ctx context.Context, id string, rec BotRec) error
	BotToggle(ctx context.Context, ws, id string, enabled bool) error
	BotDelete(ctx context.Context, ws, id string) error
	BotSetAgent(ctx context.Context, ws, id string, templateID *string) (bool, error)

	ShellSave(ctx context.Context, ws string, enabled bool, allowJSON string, root *string, mode string, timeoutSec int, cdp *string) error
	SetBrowserCdp(ctx context.Context, ws string, cdp *string) error

	IngestFindReusable(ctx context.Context, ws, memberID, label string) (*IngestTok, error)
	IngestCreate(ctx context.Context, rec IngestTok) (string, error)
	IngestCapRevoke(ctx context.Context, ws string, keep int, note string) error
	IngestRevoke(ctx context.Context, ws, id, note string) (bool, error)
	IngestRevokeAll(ctx context.Context, ws, note string) (int, error)
	ClearWorkspaceIngestToken(ctx context.Context, ws string) error

	MemberByPhone(ctx context.Context, phone string) (string, bool, error)
	MemberLoginWays(ctx context.Context, memberID string) (phone, wechat *string, found bool, err error)
	SetMemberPhone(ctx context.Context, memberID string, phone *string) error
	SetMemberWechat(ctx context.Context, memberID string, openID *string) error

	LatestCode(ctx context.Context, phone string) (*CodeRec, error)
	ClaimCodeAttempt(ctx context.Context, id string, maxAttempts int) (bool, error)
	ConsumeCode(ctx context.Context, id string) (bool, error)
	CreateCode(ctx context.Context, phone, code, purpose string, expires time.Time) error
}

type MemCode struct {
	ID, Phone, Code, Purpose string
	Attempts                 int
	Consumed                 bool
	ExpiresAt                time.Time
}
