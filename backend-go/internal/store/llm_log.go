package store

// LlmCallLog 记账落库（对位 Prisma LlmCallLog，只增不减的事实账本）。
// 周期口径（北京时间日/月）与 internal/llm/quota.go 的 BeijingDayStart/
// BeijingMonthStart 一致：计数查询由调用方传 since，本层不自划周期。
// callsUsed 口径：按 runId 数 mocked=false（执行器每轮按它数调用数）。

import (
	"context"
	"time"
)

type LlmCallRow struct {
	ID               string
	TenantID         *string
	Fn               string
	Provider         string
	Model            string
	Mocked           bool
	Degraded         bool
	PromptTokens     int
	CompletionTokens int
	CostUsd          float64
	Source           string // platform | byok | mock | unknown
	RunID            *string
	ByJob            *string
	CreatedAt        time.Time
}

// LlmLogStore 记账与计数面（PG/内存双实现，同一契约测试）。
type LlmLogStore interface {
	RecordLlmCall(ctx context.Context, row LlmCallRow) error
	// CountLlmCalls 数某租户某来源自 since 起的非 mock 调用（配额账本播种口径）。
	CountLlmCalls(ctx context.Context, tenantID, source string, since time.Time) (int, error)
	// CountRunLlmCalls 数一次执行烧掉的真实调用（mocked=false）。
	CountRunLlmCalls(ctx context.Context, runID string) (int, error)
	// CountTenantCallsSince 退款消耗判据口径：非 mock；excludeByJob=true 时剔除定时任务代跑。
	CountTenantCallsSince(ctx context.Context, tenantID string, since time.Time, excludeByJob bool) (int, error)
}
