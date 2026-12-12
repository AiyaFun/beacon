package store

import (
	"context"
	"time"
)

// ── 网页 extension/desktop、topics、data 域数据层 ──

type Topic struct {
	ID, AccountID, Title, Angle, SourceType string
	SourceRef                               *string
	State                                   string
}

type MemoryEntryRec struct {
	ID, WorkspaceID, Type, Content string
	AccountID                      *string
	Confidence                     float64
	HitCount                       int
	Active                         bool
	Embedding                      string // JSON float[]（与 PG MemoryEntry.embedding 同口径，轮21）
}

type PublishRec struct {
	ID, AccountID, Platform string
	Title                   *string
	PlatformItemID          *string
	NeedsBackfill           bool
	FromRecommend           bool
	PublishedAt             *time.Time
	Metrics                 string
	Snapshots               []SnapshotRec
}
type SnapshotRec struct {
	TakenAt   time.Time
	Metrics   string
	Source    *string
	Milestone *string
}

type WebAppStore interface {
	GetWorkspaceConfig(ctx context.Context, ws string) (agentToolConfig string, browserRead bool, err error)
	SetAgentToolConfig(ctx context.Context, ws, cfg string) error
	SetBrowserReadEnabled(ctx context.Context, ws string, enabled bool) error
	// CancelPendingBrowserTask 只取消 pending，返回是否成功（wake 叫醒旁路未迁，见 docs）。
	CancelPendingBrowserTask(ctx context.Context, ws, taskID string) (bool, error)

	GetTopic(ctx context.Context, accountID, topicID string) (*Topic, error)
	// VoteTopic 实现一人一票：同值撤票、异值改票、无票新建。返回最终状态描述。
	VoteTopic(ctx context.Context, topicID, memberID, value string) error
	SetTopicState(ctx context.Context, topicID, state string, rejectReason *string) error
	MarkInspirationUsed(ctx context.Context, id string) error
	// WritePreferenceMemory 与 TS writeMemory 口径：同类同内容去重累加 hitCount/confidence（注入守卫在 API 层）。
	WritePreferenceMemory(ctx context.Context, ws, accountID, typ, content string, confidence float64) error

	DataGetRecord(ctx context.Context, accountID, id string) (*PublishRec, error)
	DataFindByItemID(ctx context.Context, accountID, itemID string) (*PublishRec, error)
	DataCreateRecord(ctx context.Context, rec PublishRec) (string, error)
	DataUpdateRecordMetrics(ctx context.Context, id, metricsJSON string) error
	DataAttachItemID(ctx context.Context, accountID, id, itemID string) (clash bool, err error)
	DataAddSnapshot(ctx context.Context, publishID, metricsJSON string) error
	DataImportOwnPost(ctx context.Context, accountID, platform, title string, publishedAt *time.Time, metricsJSON string) error
	DataListRecords(ctx context.Context, accountID string) ([]PublishRec, error)
}
