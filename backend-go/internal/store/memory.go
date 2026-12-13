package store

import (
	"context"
	"errors"
	"iyunci.cn/beacon/internal/bot"
	"sort"
	"sync"
	"time"
)

// Memory 是无 DB 时的冒烟/单测实现：语义对齐接口，绝不用作生产数据源。
type Memory struct {
	mu               sync.Mutex
	Workspaces       map[string]Workspace
	Ingest           map[string]IngestAuth
	API              map[string]APIPrincipal
	Competitors      map[string][]Competitor
	Accounts         map[string][]Account
	Runs             map[string][]Run
	AgentRuns        map[string]AgentRunRecord
	AgentSteps       map[string][]AgentStepRecord
	AgentData        *AgentDataState
	LlmCalls         []LlmCallRow
	WorkflowRuns     map[string]WorkflowRunRow
	RunNotes         map[string][]RunNoteRow
	Artifacts        map[string][]AgentArtifactRow
	Tasks            map[string]BrowserTask
	Publish          []PublishTask
	competitorsByKey map[string]*memCompetitor
	Bots             map[string]bot.Integration
	orders           map[string]*memOrder
	tenants          map[string]*memTenant
	notifies         map[string]bool
	payRefunds       map[string]*PayRefund
	payConsumed      map[string]int // tenantID -> 已消耗计数（契约测试种子）
	removals         []RemovalRequestRow
	Sessions         map[string]Session
	SessionExpiry    map[string]time.Time
	AuthTickets      map[string]MemAuthTicket
	ApiTokens        []ApiTokenRecord
	Members          []MemberRecord
	Invites          []InviteRecord
	Notifications    []Notification
	notifyOnce       map[string]bool
	JobRuns          []JobRunRow
	hotItems         []JobHot
	opSessions       map[string]*OpSessionRec
	hotClusters      []JobCluster
	watch            map[string]bool
	loginTickets     map[string]time.Time
	BillingPlan      string
	BillingExpiresAt *time.Time
	BillingOrders    []BillingOrder
	BattlePosts      []BattlePostRow
	PublishPlans     []PublishPlanFull
	CollectionRuns   []CollectionRunRow
	ClipsSeed        []struct {
		WorkspaceID string
		AccountID   *string
		Row         ClipFull
	}
	ArkChannels int
	TasksSeed   []struct {
		WorkspaceID string
		Row         TaskRow
	}
	TenantPlanSeed map[string]struct {
		Plan      string
		ExpiresAt *time.Time
	}
	ProvidersSeed []struct {
		TenantID string
		Row      TenantProviderRow
	}
	ProceduresSeed []struct {
		WorkspaceID string
		Row         ProcedureFull
	}
	RecipesSeed []struct {
		WorkspaceID string
		Row         RecipeFull
	}
	AiToolsSeed []struct {
		WorkspaceID string
		Row         AiToolFull
	}
	MaterialsFullSeed []struct {
		AccountID string
		Row       MaterialFull
	}
	ComplianceWords    []ComplianceWordRow
	ComplianceFeedback []ComplianceFeedbackRow
	ComplianceChecks   []struct {
		DraftID, Platform, Hits, RiskLevel string
	}
	OpsMembers       []OpsMemberRow
	OpsTenantsSeed   []OpsTenantRow
	OpsAuditSeed     []OpsAuditRow
	OpsProvidersSeed []OpsProviderRow
	OpsSettings      map[string]string
	OpsFunnel        []struct {
		Row OpsFunnelEvent
		At  time.Time
	}
	OpsReferrals        []time.Time
	ReferralCodes       map[string]string // tenantID -> 邀请码（轮23-1③）
	ReferredBy          map[string]string // inviteeTenantID -> inviterTenantID
	ReferralGrants      []ReferralGrantRow
	OpsRulesSeed        []OpsRuleRow
	PersonaVersionsSeed []struct {
		AccountID string
		Row       PersonaVersionRow
	}
	WXCStatus           map[string]struct{ Status, LastError string }
	PublishRecords      []MemPublishRecord
	SnapshotCount       int
	DailyStats          []MemDailyStat
	Inspirations        []Inspiration
	ReaderCommentsSeed  []ReaderCommentRow
	AdvisorAdoptedSeed  []bool
	AdvisorPersonasSeed []struct {
		AccountID string
		Row       AdvisorPersonaRow
	}
	AdvisorSessionsSeed []struct {
		AccountID string
		Session   AdvisorSessionRow
		Opinions  []AdvisorOpinionFull
	}
	CrawlerHitsSeed   []CrawlerHitRow
	AdvisorHealthSeed []struct {
		AccountID string
		Posts     []AdvisorMetricRow
		Records   []AdvisorMetricRow
	}
	AdvisorTriggerSeed map[string][3]int
	AdvisorTopicsSeed  []struct {
		AccountID, OpinionID, Title, Angle, Rationale, State string
		RejectReason                                         *string
		TotalScore                                           int
		Mocked                                               bool
		Scores                                               string
		Degraded                                             bool
	}
	ComplianceHitsSeed             int
	ComplianceFeedbackAcceptedSeed int
	AudienceSeed                   map[string][4]string
	ParserRules                    []ParserRule
	ParserIncidents                []MemParserIncident
	ScrapeRecipes                  []ScrapeRecipeRow
	ScrapeRecordCount              int
	RemovedSites                   map[string]bool
	Topics                         []Topic
	TopicFulls                     []TopicFull
	Votes                          map[string]string
	Memories                       []MemoryEntryRec
	DataRecords                    []PublishRec
	OwnPostsSeed                   []struct {
		AccountID string
		Views     float64
	}
	ReviewSeeds       []struct{ AccountID, Kind, RefID, Content string }
	Skills            []ContentSkillRec
	SkillInstalls     map[string]bool
	Procedures        []ProcedureRec
	AiTools           []AiToolRec
	WfTemplates       []WfTemplateRec
	BotChatsSeed      []BotChatRow // 测试种子：会话画像（生产走 PG BotConversation）
	WfInstalls        map[string]bool
	Ledger            []LedgerRec
	Knowledge         []KnowledgeRec
	Presets           []PresetRec
	Schedules         []ScheduleRec
	Materials         []MaterialRec
	Providers         []ProviderRec
	Drafts            []DraftRec
	Versions          map[string][]VersionRec
	RegRecords        []RegRecord
	StylePresets      []StylePresetRec
	MediaAssets       []MediaRec
	PersonaPlatforms  map[string][]string
	BlockingWorkItems map[string]int
	Redlines          []RedlineWord
	AutomationCfg     map[string]string
	MemberPasswords   map[string]string
	KeysProviders     []KeysProvider
	PublishCreds      []PublishCred
	BotIntegrations   []BotRec
	// IlinkMeta iLink 监督者回写的状态面（lastError/最近收发；Memory 无 BotIntegration 状态列时用它承载）。
	IlinkMeta     map[string]*BotChannelRow
	IngestTokens  []IngestTok
	MemberPhones  map[string]string
	MemberWechats map[string]string
	Codes         []MemCode
	ShellCfg      map[string]string
	OwnPostCount  int
}

func NewMemory() *Memory {
	return &Memory{Workspaces: map[string]Workspace{}, Ingest: map[string]IngestAuth{}, API: map[string]APIPrincipal{}, Competitors: map[string][]Competitor{}, Accounts: map[string][]Account{}, Runs: map[string][]Run{}, Tasks: map[string]BrowserTask{}}
}
func (m *Memory) Ping(context.Context) error { return nil }
func (m *Memory) ResolveIngestByHashOrPlain(_ context.Context, hash, plain string) (*IngestAuth, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, ok := m.Ingest[plain]; ok {
		c := v
		return &c, nil
	}
	if v, ok := m.Ingest[hash]; ok {
		c := v
		return &c, nil
	}
	return nil, nil
}
func (m *Memory) ResolveAPIToken(_ context.Context, plain string) (*APIPrincipal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, ok := m.API[plain]; ok {
		c := v
		return &c, nil
	}
	return nil, nil
}
func (m *Memory) ListCompetitors(_ context.Context, ws string) ([]Competitor, error) {
	return append([]Competitor{}, m.Competitors[ws]...), nil
}
func (m *Memory) ListAccounts(_ context.Context, ws string) ([]Account, error) {
	return append([]Account{}, m.Accounts[ws]...), nil
}
func (m *Memory) ListRuns(_ context.Context, ws string, limit int) ([]Run, error) {
	rows := append([]Run{}, m.Runs[ws]...)
	sort.Slice(rows, func(i, j int) bool { return rows[i].CreatedAt.After(rows[j].CreatedAt) })
	if len(rows) > limit {
		rows = rows[:limit]
	}
	return rows, nil
}
func (m *Memory) GetRun(_ context.Context, ws, id string) (*Run, error) {
	for _, r := range m.Runs[ws] {
		if r.ID == id {
			c := r
			return &c, nil
		}
	}
	return nil, nil
}
func (m *Memory) CancelRun(ctx context.Context, ws, id string) (*Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, r := range m.Runs[ws] {
		if r.ID == id {
			if r.Status != "done" && r.Status != "failed" && r.Status != "cancelled" {
				m.Runs[ws][i].Status = "cancelled"
			}
			c := m.Runs[ws][i]
			return &c, nil
		}
	}
	return nil, nil
}
func (m *Memory) GetBrowserTask(_ context.Context, ws, id string) (*BrowserTask, error) {
	if t, ok := m.Tasks[id]; ok {
		c := t
		return &c, nil
	}
	return nil, nil
}
func (m *Memory) ClaimPublishTasks(_ context.Context, ws, claimer, platform string, limit int) ([]PublishTask, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []PublishTask
	for _, t := range m.Publish {
		if platform != "" && t.Platform != platform {
			continue
		}
		if t.Status == "ready" || t.Status == "filled" {
			out = append(out, t)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}
func (m *Memory) PeekPublishTasks(ctx context.Context, ws, platform string, limit int) ([]PublishTask, error) {
	return m.ClaimPublishTasks(ctx, ws, "", platform, limit)
}
func (m *Memory) ApplyPublishReceipt(_ context.Context, ws, taskID, status string, url, errText *string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	// PublishPlans 里的任务（建计划面）与 m.Publish（插件任务面）同契约
	for pi := range m.PublishPlans {
		for ti := range m.PublishPlans[pi].Tasks {
			t := &m.PublishPlans[pi].Tasks[ti]
			if t.ID == taskID {
				if t.Status == "published" && status == "published" {
					return nil
				}
				if t.Status != "ready" && t.Status != "filled" {
					return errors.New("任务状态不允许此回执（防双发）")
				}
				t.Status = status
				if url != nil {
					t.PublishedURL = url
				}
				return nil
			}
		}
	}
	for i, t := range m.Publish {
		if t.ID == taskID {
			if t.Status == "published" && status == "published" {
				return nil // 幂等：重复 published 回执短路
			}
			if t.Status != "ready" && t.Status != "filled" {
				return errors.New("任务状态不允许此回执（防双发）")
			}
			m.Publish[i].Status = status
			return nil
		}
	}
	return errors.New("not found")
}
func (m *Memory) ClaimBrowserTask(_ context.Context, ws, claimer string, kinds []string) (*BrowserTask, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, t := range m.Tasks {
		if t.Status == "pending" {
			t.Status = "claimed"
			m.Tasks[id] = t
			c := t
			return &c, nil
		}
	}
	return nil, nil
}

var _ = time.Now
