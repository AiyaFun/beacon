package store

import (
	"context"
	"time"
)

// ── agent 工具注册表的数据面（对位 tools*.ts 的 Prisma 读写）──────────────────
// 只收工具真正读写的列；PG 与内存双实现同契约。内存态挂在 Memory.AgentData，契约测试直接播种。

type AgentTopicRow struct {
	ID, AccountID, Title, Angle, State string
	TotalScore                         float64
	Mocked                             bool
	Rationale                          string
	Scores                             string
	SourceType                         string
	Queue                              string
	Evidence                           string
	WindowHint                         string
	AngleShape                         string
	BlueSea                            *float64
}

type AgentDraftRow struct {
	ID, WorkspaceID, AccountID, Title, Platform, Status string
	TopicID                                             *string
	Content                                             string // 最新版本正文（读不到为空）
	VersionCount                                        int
	UpdatedAt                                           time.Time
}

type AgentHotRow struct {
	ID, Source, Title string
	Rank              int
	IsMock            bool
	FetchedAt         time.Time
	// 粗排因子（轮23-2）：heat 原值（调用方按批内 max 归一）、lifecycle/firstSeen/lastSeen、所属跨源簇。
	Heat        float64
	Lifecycle   string
	FirstSeenAt time.Time
	LastSeenAt  time.Time
	ClusterID   string
}

type AgentCompetitorRow struct {
	WatchID, CompetitorID, Platform, Handle, Name string
	Label                                         *string
}

type AgentAccountRow struct {
	ID, WorkspaceID, Name, Platform string
	Handle                          *string
}

type SensitiveRow struct {
	Word, Tier, Action string
	Suggestion         *string
	Platform           *string
}

type AgentLibraryRow struct {
	ID, Title string
	AccountID *string
	Note      *string
	Summary   *string
	Points    string
	Source    string
}

type AgentMaterialRow struct {
	ID, AccountID, Type, Content string
}

type AgentMemoryRow struct {
	ID, Type, Content string
	Confidence        float64
}

type AgentTemplateRow struct {
	ID, Name, Emoji, Persona, Requires, Mode, AgentConfig string
	Steps                                                 int
	Installed                                             bool
}

type AgentSkillRow struct {
	ID, Slug, Name, Emoji, Platform, Description, OutputKind string
}

type AgentScheduleRow struct {
	ID, WorkspaceID, AccountID, TargetKind, Weekdays string
	TemplateID, TaskPresetID                         *string
	TemplateName                                     string
	AtHour, AtMinute, FailStreak                     int
	Enabled                                          bool
	LastRunDay                                       string
	LastStatus, LastError                            *string
}

type AgentBrowserTaskRow struct {
	ID, Kind, Status string
	Result, Error    *string
	CreatedAt        time.Time
}

type AgentPublishPlanRow struct {
	ID, DraftID, DraftTitle string
	CreatedAt               time.Time
	Tasks                   []AgentPublishTaskRow
}

type AgentPublishTaskRow struct {
	Platform, Status string
	PublishedURL     *string
	Error            *string
}

type AgentLedgerRow struct {
	Key, Value string
	UpdatedAt  time.Time
}

type AgentRecipeRow struct {
	ID, Name, Origin, Status string
}

type AgentAiToolRow struct {
	ID, Name, Label, Status string
	Uses                    string
	UsedCount               int
	LastError               *string
}

// AgentDataState 是内存实现的工具数据播种面（导出以便契约测试播种）。
type AgentDataState struct {
	Topics     []AgentTopicRow
	Drafts     []AgentDraftRow
	Hot        []AgentHotRow
	Watch      []AgentWatchRow
	Accounts   []AgentAccountRow
	Sensitives []SensitiveRow
	Library    []AgentLibraryRowW
	Materials  []AgentMaterialRow
	Memories   []AgentMemoryRowW
	Templates  []AgentTemplateRow
	Skills     []AgentSkillRow
	Schedules  []AgentScheduleRow
	Tasks      []AgentBrowserTaskRowW
	Plans      []AgentPublishPlanRowW
	Ledger     []AgentLedgerRowW
	Recipes    []AgentRecipeRowW
	AiTools    []AgentAiToolRowW
	// studio 上下文装载播种面
	StudioTopics   []StudioTopicRow
	StudioAccounts map[string]StudioAccountRow
	Opinions       map[string]AdvisorOpinionRow
}

type AgentWatchRow struct {
	WorkspaceID string
	AgentCompetitorRow
}
type AgentLibraryRowW struct {
	WorkspaceID string
	AgentLibraryRow
}
type AgentMemoryRowW struct {
	WorkspaceID string
	AccountID   *string
	AgentMemoryRow
}
type AgentBrowserTaskRowW struct {
	WorkspaceID string
	AgentBrowserTaskRow
}
type AgentPublishPlanRowW struct {
	WorkspaceID, AccountID string
	AgentPublishPlanRow
}
type AgentLedgerRowW struct {
	WorkspaceID, BotSlug, Kind string
	AgentLedgerRow
	CreatedAt time.Time
}
type AgentRecipeRowW struct {
	WorkspaceID string
	AgentRecipeRow
}
type AgentAiToolRowW struct {
	WorkspaceID string
	AgentAiToolRow
}

// AgentAiToolDraft 对位 createAiToolDraft 入参（status 恒 draft，write/costly 由 uses 并集在调用方推出存列）。
type AgentAiToolDraft struct {
	TenantID, WorkspaceID, Name, Label, Description, Params, Uses, Code string
	Write, Costly, Contract                                             bool
	CreatedBy, AuthoredByRunID                                          string
}

// PublishTaskSeed 建发布计划时每个平台一条任务（channel 由发布能力表在调用方算好）。
type PublishTaskSeed struct {
	Platform, Channel, Title, Content string
}

// AgentData 是工具注册表的存储面。
type AgentData interface {
	ListAgentTopics(ctx context.Context, accountID, state string, limit int) ([]AgentTopicRow, error)
	CreateAgentTopics(ctx context.Context, accountID string, rows []AgentTopicRow) ([]AgentTopicRow, error)
	ListAgentDrafts(ctx context.Context, workspaceID string, limit int) ([]AgentDraftRow, error)
	GetAgentDraft(ctx context.Context, workspaceID, id string) (*AgentDraftRow, error)
	CreateAgentDraft(ctx context.Context, workspaceID, accountID, title, platform, content string) (string, error)
	ListAgentHot(ctx context.Context, limit int) ([]AgentHotRow, error)
	ListAgentCompetitors(ctx context.Context, workspaceID string) ([]AgentCompetitorRow, error)
	AddAgentCompetitor(ctx context.Context, workspaceID, platform, handle, name, label string) (string, error)
	ListAgentAccounts(ctx context.Context, workspaceID string) ([]AgentAccountRow, error)
	AddAgentAccount(ctx context.Context, workspaceID, currentID, platform, handle, name string) (row AgentAccountRow, mode string, err error)
	UpdateAgentAccount(ctx context.Context, workspaceID, id string, name, handle, platform *string) (*AgentAccountRow, error)
	SensitiveWordsForCheck(ctx context.Context, tenantID, platform string) ([]SensitiveRow, error)
	SearchAgentLibrary(ctx context.Context, workspaceID, accountID, keyword string, limit int) ([]AgentLibraryRow, int, error)
	ListAgentMaterials(ctx context.Context, accountID string) ([]AgentMaterialRow, error)
	ListPersonaMemories(ctx context.Context, workspaceID, accountID string) ([]AgentMemoryRow, error)
	WritePersonaMemory(ctx context.Context, workspaceID, accountID, typ, content string) (string, error)
	ListAgentTemplates(ctx context.Context, tenantID string) ([]AgentTemplateRow, error)
	GetAgentTemplate(ctx context.Context, tenantID, id string) (*AgentTemplateRow, error)
	ListAgentSkills(ctx context.Context, tenantID string) ([]AgentSkillRow, error)
	ListAgentSchedules(ctx context.Context, workspaceID string) ([]AgentScheduleRow, error)
	CreateAgentSchedule(ctx context.Context, rec AgentScheduleRow, createdBy string) (string, error)
	ListAgentBrowserTasks(ctx context.Context, workspaceID string, limit int) ([]AgentBrowserTaskRow, error)
	ListPublishPlans(ctx context.Context, workspaceID, accountID, status string, limit int) ([]AgentPublishPlanRow, error)
	CreatePublishPlan(ctx context.Context, workspaceID, accountID, draftID, memberID string, tasks []PublishTaskSeed) (string, error)
	LedgerList(ctx context.Context, workspaceID, botSlug string) ([]AgentLedgerRow, error)
	LedgerSetKV(ctx context.Context, workspaceID, botSlug, key, value string) (deleted bool, err error)
	MarkSeen(ctx context.Context, workspaceID, botSlug string, ids []string, note string) (fresh, seen []string, err error)
	ListAgentRecipes(ctx context.Context, workspaceID string) ([]AgentRecipeRow, error)
	ListAgentAiTools(ctx context.Context, workspaceID string) ([]AgentAiToolRow, error)
	CreateAgentAiTool(ctx context.Context, draft AgentAiToolDraft) (string, error)
}
