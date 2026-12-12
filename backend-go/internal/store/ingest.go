package store

import (
	"context"
	"time"
)

type IngestPost struct {
	PlatformItemID string           `json:"platformItemId"`
	Title          string           `json:"title"`
	Summary        *string          `json:"summary,omitempty"`
	URL            *string          `json:"url,omitempty"`
	PublishedAt    *time.Time       `json:"publishedAt,omitempty"`
	Metrics        map[string]int64 `json:"metrics,omitempty"`
}
type IngestProfile struct {
	Name      *string `json:"name,omitempty"`
	Followers *int64  `json:"followers,omitempty"`
	Avatar    *string `json:"avatar,omitempty"`
	Bio       *string `json:"bio,omitempty"`
}
type IngestPayload struct {
	Platform      string         `json:"platform"`
	Handle        string         `json:"handle"`
	AutoSubscribe *bool          `json:"autoSubscribe,omitempty"`
	Profile       *IngestProfile `json:"profile,omitempty"`
	Posts         []IngestPost   `json:"posts"`
	Source        *string        `json:"source,omitempty"`
}
type IngestResult struct {
	OK              bool   `json:"ok"`
	Competitor      string `json:"competitor,omitempty"`
	Posts           int    `json:"posts,omitempty"`
	WithMetrics     int    `json:"withMetrics,omitempty"`
	ProfileUpdated  bool   `json:"profileUpdated,omitempty"`
	NewlySubscribed *bool  `json:"newlySubscribed,omitempty"`
	Error           string `json:"error,omitempty"`
	Code            string `json:"code,omitempty"`
}

type CompleteOutcome struct {
	OK           bool
	Result       *string
	Error        *string
	RetriedAfter *string
	Data         any
	Parsed       any
}
type CompleteResult struct {
	OK     bool   `json:"ok"`
	Status string `json:"status,omitempty"`
	Error  string `json:"error,omitempty"`
}

// IngestStore 是第二批 ingest 写域（与 Store 分开接口，逐步并入）。
type IngestStore interface {
	IngestCompetitor(ctx context.Context, workspaceID string, p IngestPayload) (*IngestResult, error)
	CompleteBrowserTask(ctx context.Context, workspaceID, taskID, claimer string, o CompleteOutcome) (*CompleteResult, error)
	GetBrowserTaskRaw(ctx context.Context, workspaceID, taskID string) (*BrowserTask, error)
	CreateAccount(ctx context.Context, workspaceID, name, platform string, handle *string) (*Account, bool, error)
}
