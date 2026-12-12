package store

// worker 11 通道的数据面（纯 Go 化收尾步1b）：对位 lib/jobs/handlers.ts 各 job 的取数/落库。
// 只做数据面，管线逻辑在 api/worker_channels.go；PG 与内存双实现，内存仅供单测。

import (
	"context"
	"time"
)

type JobAccount struct {
	ID, WorkspaceID, TenantID, Name, Platform, PersonaCard, AutomationConfig string
	Handle                                                                   *string
}

type JobWorkspace struct {
	ID, TenantID, AutomationConfig string
}

type JobHot struct {
	ID, Source, Title, URL, Extra, Lifecycle string
	ClusterID                                string
	Rank                                     int
	Heat, PeakHeat                           float64
	PeakRank                                 *int
	IsMock                                   bool
	FirstSeenAt, LastSeenAt                  time.Time
}

type JobCluster struct {
	ID, Title, Sources, Summary string
	Heat                        float64
	IsSensitive                 bool
	MemberIDs                   []string
}

type JobCompetitor struct {
	ID, Platform, Handle, Name string
}

type JobPost struct {
	Platform, PlatformItemID, Title, Summary, URL string
	PublishedAt                                   *time.Time
	Metrics                                       map[string]float64
	HasMetrics                                    bool
}

type JobPublish struct {
	ID, AccountID, WorkspaceID, TenantID, Platform, AutomationConfig string
	Title, PlatformItemID                                            string
	HasItemID                                                        bool
	PublishedAt                                                      *time.Time
	Metrics                                                          string
	Handle                                                           *string
	SnapshotMilestones                                               []string
	SnapshotCount                                                    int
	TopicID                                                          string
	FromRecommend                                                    bool
}

type JobMemory struct {
	ID, WorkspaceID, Type, Content string
	AccountID                      *string
	Confidence                     float64
	HitCount                       int
	Active                         bool
	UpdatedAt                      time.Time
}

type JobIntegration struct {
	ID, WorkspaceID, Provider, PushSchedule, PushEvents string
	WebhookURL, InboundKey                              *string
}

type JobTopic struct {
	ID, AccountID, Title, Angle, SourceType, Queue, State string
	TotalScore                                            float64
	WindowHint, Evidence                                  string
	Mocked                                                bool
}

type JobChannels interface {
	JobAccounts(ctx context.Context) ([]JobAccount, error)
	JobWorkspaces(ctx context.Context) ([]JobWorkspace, error)
	HotBySource(ctx context.Context, source string) ([]JobHot, error)
	HotCreate(ctx context.Context, rows []JobHot) error
	HotUpdate(ctx context.Context, row JobHot) error
	HotDeleteIDs(ctx context.Context, ids []string) error
	HotSetLifecycle(ctx context.Context, ids []string, stage string) error
	HotClearMock(ctx context.Context, source string) error
	HotAllNonMock(ctx context.Context) ([]JobHot, error)
	ClusterReplace(ctx context.Context, clusters []JobCluster) error
	WatchCompetitors(ctx context.Context, workspaceID string) ([]JobCompetitor, error)
	WorkspaceIDs(ctx context.Context) ([]string, error)
	UpsertCrawled(ctx context.Context, competitorID string, posts []JobPost) (int, error)
	TouchCompetitor(ctx context.Context, id string) error
	PublishForBackfill(ctx context.Context, oldest time.Time) ([]JobPublish, error)
	AddSnapshot(ctx context.Context, publishID, metrics, source, milestone string) error
	UpdatePublishMetrics(ctx context.Context, id, metrics string) error
	MemoriesByWorkspace(ctx context.Context, workspaceID string) ([]JobMemory, error)
	UpdateMemory(ctx context.Context, id string, hitCount int, confidence float64, active bool) error
	DeleteMemories(ctx context.Context, ids []string) error
	EnabledIntegrations(ctx context.Context) ([]JobIntegration, error)
	TopicsByAccount(ctx context.Context, accountID string) ([]JobTopic, error)
	CreateJobTopics(ctx context.Context, rows []JobTopic) (int, error)
	ClearRecommendations(ctx context.Context, accountID string) error
	ReviewCandidates(ctx context.Context, from, to time.Time) ([]JobPublish, error)
	ReviewExists(ctx context.Context, accountID, kind, refID, period string) (bool, error)
	CreateReview(ctx context.Context, accountID, kind, refID, period, content string, mocked bool) error
	PublishByAccountSince(ctx context.Context, accountID string, since time.Time) ([]JobPublish, error)
	HasCollector(ctx context.Context, workspaceID string) (bool, error)
}
