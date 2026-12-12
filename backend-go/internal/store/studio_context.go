package store

import (
	"context"
	"time"
)

// ── studio 上下文装载的数据面（对位 draft-core 的 resolveDraftTarget/loadDraftContext 查库部分）──

type StudioTopicRow struct {
	ID, Title, Angle, AngleShape, Rationale, Evidence, WindowHint, Scores, SourceType, State string
	SourceRef                                                                                *string
	TotalScore                                                                               float64
	CreatedAt                                                                                time.Time
}

type StudioAccountRow struct {
	ID, PersonaCard, StyleFingerprint string
}

// StudioDraftStore 是 draft/stream 的定位与上下文查库面（PG/内存双实现）。
type StudioDraftStore interface {
	AccountForStudio(ctx context.Context, accountID string) (*StudioAccountRow, error)
	// DraftTopicForStudio 按账号取草稿与其选题（草稿不存在回 nil,nil）。
	DraftTopicForStudio(ctx context.Context, accountID, draftID string) (*AgentDraftRow, *StudioTopicRow, error)
	// TopicForStudio 取可用选题（state ∈ drafting/accepted/recommended 才算可用）。
	TopicForStudio(ctx context.Context, accountID, topicID string) (*StudioTopicRow, error)
	BestTopicForStudio(ctx context.Context, accountID string) (*StudioTopicRow, error)
	CreateDraftForTopic(ctx context.Context, accountID, topicID, title, platform string) (string, error)
	AdvisorOpinionForStudio(ctx context.Context, id string) (personaName, suggestion, rationale string, found bool, err error)
}

// AdvisorOpinionRow 智囊团意见（selectionCtx 用）。
type AdvisorOpinionRow struct {
	PersonaName, Suggestion, Rationale string
}
