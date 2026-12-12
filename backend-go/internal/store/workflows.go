package store

import (
	"context"
	"time"
)

// ── workflows 域数据层（模板/台账/知识绑定/一键任务/定时）──

type WfTemplateRec struct {
	ID, Slug, Name, Description, Emoji, Category, Persona, Requires, Steps, Mode string
	TenantID, AgentConfig                                                        *string
	IsBuiltin, Enabled                                                           bool
	CreatedBy                                                                    *string
}

type LedgerRec struct {
	WorkspaceID, BotSlug, Kind, Key, Value string
	UpdatedAt                              time.Time
}

type KnowledgeRec struct {
	ID, WorkspaceID, TemplateID, SourceType, SourceID, Purpose string
	Priority                                                   int
	Enabled                                                    bool
	CreatedBy                                                  string
}

type PresetRec struct {
	ID, TenantID, WorkspaceID, Title, Goal, AuthMode, PreauthorizedTools string
	AgentTemplateID, ProviderID, CreatedBy                               *string
	Enabled                                                              bool
}

type ScheduleRec struct {
	ID, WorkspaceID, AccountID, TargetKind, Weekdays string
	TaskPresetID, TemplateID, ProviderID             *string
	AtHour, AtMinute, FailStreak                     int
	Enabled                                          bool
	LastRunDay, LastStatus, LastError                *string
	CreatedBy                                        string
}

type WorkflowsStore interface {
	GetTemplate(ctx context.Context, id string) (*WfTemplateRec, error)
	TemplateVisible(ctx context.Context, tenantID, id string, enabledOnly bool) (*WfTemplateRec, error)
	TemplateSlugVisible(ctx context.Context, tenantID, slug string) (bool, error)
	InstallTemplate(ctx context.Context, tenantID, templateID string) error
	UninstallTemplate(ctx context.Context, tenantID, templateID string) error
	SlugExists(ctx context.Context, slug string) (bool, error)
	CreateTemplate(ctx context.Context, rec WfTemplateRec) (string, error)
	SetTemplatePersona(ctx context.Context, id, persona string) error
	DeleteTemplate(ctx context.Context, tenantID, id string) (bool, error)

	LedgerSet(ctx context.Context, ws, slug, key, value string) (deleted bool, full bool, err error)
	LedgerClearSeen(ctx context.Context, ws, slug string) (int, error)

	KnowledgeBind(ctx context.Context, rec KnowledgeRec) (string, error)
	KnowledgeSetEnabled(ctx context.Context, ws, id string, enabled bool) (bool, error)
	KnowledgeRemove(ctx context.Context, ws, id string) (bool, error)
	KnowledgeMaterialTypeExists(ctx context.Context, ws, typ string) (bool, error)
	KnowledgeItemExists(ctx context.Context, ws, id string) (bool, error)

	PresetCreate(ctx context.Context, rec PresetRec) (string, error)
	PresetUpdate(ctx context.Context, rec PresetRec) (bool, error)
	PresetToggle(ctx context.Context, ws, id string, enabled bool) (bool, error)
	PresetDelete(ctx context.Context, ws, id string) (bool, error)
	PresetFind(ctx context.Context, ws, id string) (*PresetRec, error)
	PresetFindByTemplateTitle(ctx context.Context, ws, templateID, title string) (*PresetRec, error)
	PresetEnable(ctx context.Context, id string) error
	ProviderExists(ctx context.Context, tenantID, id string) (bool, error)

	ScheduleCount(ctx context.Context, ws string) (int, error)
	ScheduleCreate(ctx context.Context, rec ScheduleRec) (string, error)
	ScheduleGet(ctx context.Context, ws, id string) (*ScheduleRec, error)
	ScheduleSetProvider(ctx context.Context, ws, id string, provider *string) (bool, error)
	ScheduleToggle(ctx context.Context, ws, id string, enabled bool) (bool, error)
	ScheduleDelete(ctx context.Context, ws, id string) (bool, error)
	ScheduleSkipToday(ctx context.Context, ws, id, today string) (bool, error)
	// ScheduleMarkDispatched 派活成功后记「派出去了」（lastStatus=running，counts 时写 lastRunDay）。
	ScheduleMarkDispatched(ctx context.Context, ws, id, today string, countsAsToday bool) (bool, error)
	// ScheduleSetLastStatus 同步编排终态回写（run-now 的 workflow 形）。
	ScheduleSetLastStatus(ctx context.Context, ws, id, status string, errText *string) (bool, error)
	ScheduleFindByPreset(ctx context.Context, ws, presetID string) (*ScheduleRec, error)
	ScheduleEnable(ctx context.Context, id string) error
	WorkflowInstallEnabled(ctx context.Context, tenantID, templateID string) (bool, error)
}

type MaterialRec struct {
	AccountID, Type string
}

type ProviderRec struct {
	ID, TenantID, Status string
}
