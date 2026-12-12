package store

import (
	"context"
	"time"
)

type BillingOrder struct {
	OutTradeNo   string     `json:"outTradeNo"`
	Plan         string     `json:"plan"`
	PeriodMonths int        `json:"periodMonths"`
	AmountFen    int        `json:"amountFen"`
	Status       string     `json:"status"`
	CreatedAt    time.Time  `json:"createdAt"`
	PaidAt       *time.Time `json:"paidAt"`
}

type BillingStore interface {
	GetTenantPlan(ctx context.Context, tenantID string) (plan string, expiresAt *time.Time, err error)
	ListBillingOrders(ctx context.Context, tenantID string, take int) ([]BillingOrder, error)
}

// ── billing 读面补充（轮5）：用量与价值小票（对位 TS getUsageBill 与价值计数口径）──

type BillingUsage struct {
	ByFn      []struct{ Fn string; Count int } `json:"byFn"`
	Last7Days []struct {
		Label string `json:"label"`
		Count int    `json:"count"`
	} `json:"last7Days"`
}

type BillingValue struct {
	Recommended, Adopted, Drafts, Published, Blocked, Derived, Memories, Total int
}

type BillingReadStore interface {
	BillingUsage(ctx context.Context, tenantID string, monthStart time.Time, days []time.Time) (*BillingUsage, error)
	BillingValueReceipt(ctx context.Context, accountID, workspaceID string, monthStart time.Time) (*BillingValue, error)
}
