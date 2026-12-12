package store

import (
	"context"
	"time"
)

// AgentRunRecord 对位 Prisma AgentRun 的 Go 落库面（状态只能经 TransitionAgentRun 带 from 条件乐观锁改）。
type AgentRunRecord struct {
	ID                 string
	WorkspaceID        string
	AccountID          string
	MemberID           string
	Goal               string
	Status             string
	Messages           string
	Pending            *string
	WaitingOn          *string
	LeaseUntil         *time.Time
	QuotaResumeAt      *time.Time
	BotChatRef         *string
	BotMessageID       *string
	Answer             *string
	Error              *string
	Steps              int
	Rounds             int
	Episode            int
	AuthMode           string
	PreauthorizedTools string
	CallBudget         int
	Origin             string
	AgentTemplateID    *string
	ToolAllowlist      string
	ScheduledAgentID   *string
	ParentRunID        *string
	ProviderID         *string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// AgentStepRecord 对位 AgentStep 流水。
type AgentStepRecord struct {
	Seq    int
	RunID  string
	Kind   string // tool_call|tool_result|answer|rejected|error
	Tool   string
	Args   string
	Result string
	OK     bool
}

// AgentRunPatch 是 Transition/Patch 的可选字段面：指针 nil=不改；Clear* 表示置 NULL。
type AgentRunPatch struct {
	Messages           *string
	Pending            *string
	ClearPending       bool
	WaitingOn          *string
	ClearWaitingOn     bool
	Answer             *string
	ClearAnswer        bool
	Error              *string
	ClearError         bool
	LeaseUntil         *time.Time
	ClearLease         bool
	QuotaResumeAt      *time.Time
	ClearQuotaResumeAt bool
	Steps              *int
	Rounds             *int
	Episode            *int
	CallBudget         *int
}

func StrPtr(s string) *string { return &s }
func IntPtr(i int) *int       { return &i }

// AgentRunStore 是 agent 执行落库面：PG 与内存双实现同契约（契约测试覆盖内存，PG 同库回放待测试库）。
type AgentRunStore interface {
	CreateAgentRun(ctx context.Context, rec AgentRunRecord) error
	GetAgentRun(ctx context.Context, workspaceID, id string) (*AgentRunRecord, error)
	GetAgentRunByID(ctx context.Context, id string) (*AgentRunRecord, error)
	ListAgentRuns(ctx context.Context, workspaceID string, limit int) ([]AgentRunRecord, error)
	// TransitionAgentRun 带 from 条件的乐观锁迁移；false=已被人动过，调用方安静退出。
	TransitionAgentRun(ctx context.Context, id string, from []string, to string, patch AgentRunPatch) (bool, error)
	// PatchAgentRun 在 expectStatus 下补字段（messages/answer/pending 等），不改状态本身（to 可与现状态相同经 Transition 亦可）。
	PatchAgentRun(ctx context.Context, id, expectStatus string, patch AgentRunPatch) (bool, error)
	AppendAgentStep(ctx context.Context, step AgentStepRecord) error
	ListAgentSteps(ctx context.Context, runID string) ([]AgentStepRecord, error)
	CountAgentSteps(ctx context.Context, runID, kind, tool string) (int, error)
	CountAgentRunsByStatus(ctx context.Context, workspaceID, status string) (int, error)
	ListAgentRunsWaitingOn(ctx context.Context, token string) ([]AgentRunRecord, error)
	// ListAgentRunsByStatus 跨工作区按状态取（定时巡检用，createdAt 升序、limit 封顶）。
	ListAgentRunsByStatus(ctx context.Context, status string, limit int) ([]AgentRunRecord, error)
	// ClaimPendingCall 确认抢占：仅 awaiting_confirm 且 pending 非空者能清 pending（置空者才有权执行）。
	ClaimPendingCall(ctx context.Context, id string) (bool, error)
	// ClaimAgentLease 抢执行租约：仅 running 且租约为空/过期者得。
	ClaimAgentLease(ctx context.Context, id string, now time.Time, leaseUntil time.Time) (bool, error)
}
