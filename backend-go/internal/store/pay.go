package store

import (
	"context"
	"fmt"
	"iyunci.cn/beacon/internal/pay"
	"time"
)

type PayStore interface {
	FulfillOrder(ctx context.Context, outTradeNo, transactionID string, amountTotalFen *int64, paidAt time.Time) (ok bool, alreadyDone bool, reason string, err error)
	RecordNotify(ctx context.Context, notifyID, outTradeNo, eventType string) (duplicateProcessed bool, err error)
	MarkNotifyProcessed(ctx context.Context, notifyID string) error
}
type memOrder struct {
	OutTradeNo, TenantID, Plan string
	PeriodMonths               int
	AmountFen                  int64
	Status                     string
	ID, MemberID, Provider     string
	CodeExpiresAt              *time.Time
	GrantedDays                *int
	NewPlanExpiresAt           *time.Time
	PrevPlan                   *string
	PrevPlanExpiresAt          *time.Time
	PaidAt                     *time.Time
	CreatedAt                  time.Time
}

func (m *Memory) FulfillOrder(_ context.Context, outTradeNo, txID string, amount *int64, paidAt time.Time) (bool, bool, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.orders == nil {
		m.orders = map[string]*memOrder{}
	}
	o, ok := m.orders[outTradeNo]
	if !ok {
		return false, false, fmt.Sprintf("订单不存在：%s", outTradeNo), nil
	}
	if amount != nil && *amount != o.AmountFen {
		if o.Status == "created" {
			o.Status = "failed"
		}
		return false, false, fmt.Sprintf("金额不匹配：下单 %d 分，实收 %d 分", o.AmountFen, *amount), nil
	}
	if o.Status != "created" {
		return true, true, "", nil
	}
	// 内存版租户到期保存在 m.tenants
	if m.tenants == nil {
		m.tenants = map[string]*memTenant{}
	}
	tn := m.tenants[o.TenantID]
	if tn == nil {
		tn = &memTenant{}
		m.tenants[o.TenantID] = tn
	}
	g := pay.ComputeGrant(tn.Plan, tn.ExpiresAt, o.Plan, o.PeriodMonths, paidAt)
	o.Status = "paid"
	prev := tn.Plan
	o.PrevPlan = &prev
	o.PrevPlanExpiresAt = tn.ExpiresAt
	gd := g.GrantedDays
	o.GrantedDays = &gd
	o.NewPlanExpiresAt = &g.NewExpiresAt
	o.PaidAt = &paidAt
	tn.Plan = o.Plan
	tn.ExpiresAt = &g.NewExpiresAt
	return true, false, "", nil
}

type memTenant struct {
	Plan      string
	ExpiresAt *time.Time
}

func (m *Memory) RecordNotify(_ context.Context, notifyID, outTradeNo, eventType string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.notifies == nil {
		m.notifies = map[string]bool{}
	}
	if p, ok := m.notifies[notifyID]; ok {
		return p, nil
	}
	m.notifies[notifyID] = false
	return false, nil
}
func (m *Memory) MarkNotifyProcessed(_ context.Context, notifyID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.notifies == nil {
		m.notifies = map[string]bool{}
	}
	m.notifies[notifyID] = true
	return nil
}
func (m *Memory) SeedOrder(o memOrder) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.orders == nil {
		m.orders = map[string]*memOrder{}
	}
	c := o
	m.orders[o.OutTradeNo] = &c
}

func (m *Memory) SeedTestOrder(outTradeNo, tenantID, plan string, periodMonths int, amountFen int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.orders == nil {
		m.orders = map[string]*memOrder{}
	}
	m.orders[outTradeNo] = &memOrder{OutTradeNo: outTradeNo, TenantID: tenantID, Plan: plan, PeriodMonths: periodMonths, AmountFen: amountFen, Status: "created"}
}

// ── 支付写面（下单/查单关单/退款）──

type PayOrder struct {
	ID, OutTradeNo, TenantID, MemberID, Plan, Status, Provider string
	PeriodMonths                                               int
	AmountFen                                                  int64
	CodeURL                                                    *string
	CodeExpiresAt, PaidAt, ClosedAt                            *time.Time
	TransactionID, PrevPlan, FailReason                        *string
	PrevPlanExpiresAt, NewPlanExpiresAt                        *time.Time
	GrantedDays                                                *int
	CreatedAt                                                  time.Time
}

type PayRefund struct {
	ID, OutRefundNo, OrderID, OutTradeNo, TenantID, Operator, Status string
	AmountRefundFen, AmountTotalFen                                  int64
	Reason, RefundID                                                 *string
	PlanRecovered                                                    bool
	CreatedAt                                                        time.Time
}

type PayWriteStore interface {
	CreatePayOrder(ctx context.Context, o PayOrder) (string, error)
	SetOrderCodeURL(ctx context.Context, orderID, codeURL string, expires time.Time, requestID string) error
	FailPayOrder(ctx context.Context, orderID, reason string) error
	GetPayOrder(ctx context.Context, tenantID, outTradeNo string) (*PayOrder, error)
	ClosePayOrder(ctx context.Context, outTradeNo, reason string) (bool, error)
	ConsumedCount(ctx context.Context, tenantID string, since time.Time) (int, error)
	FindActiveRefund(ctx context.Context, orderID string) (*PayRefund, error)
	GetRefundByNo(ctx context.Context, outRefundNo string) (*PayRefund, error)
	CreatePayRefund(ctx context.Context, rf PayRefund) (string, error)
	RevivePayRefund(ctx context.Context, id string, amountRefundFen, amountTotalFen int64, reason *string, operator string) (bool, error)
	SetRefundIDs(ctx context.Context, id string, refundID *string, requestID string) error
	SetRefundStatus(ctx context.Context, id, status, failReason string) error
	// ApplyRefundSuccess 退款兑现唯一真值点：条件写 可复核态→success + 订单 refunded + 安全回收套餐（事务内再判）。
	ApplyRefundSuccess(ctx context.Context, outRefundNo, refundID string, successAt time.Time) (ok bool, alreadyDone bool, planRecovered bool, reason string, err error)
	RefundSetNonSuccess(ctx context.Context, outRefundNo, status string) error
	// ReconcileOrderNos 待对账订单（created、since 之后、最早优先、上限 limit）——筛选口径在 pay.SelectPendingOrders，store 只按条件取数。
	ReconcileOrderNos(ctx context.Context, since time.Time, limit int) ([]string, error)
	// ReconcileRefundNos 待对账退款（可复核态、最早优先、上限 limit）。
	ReconcileRefundNos(ctx context.Context, limit int) ([]string, error)
}

var refundReconcilable = map[string]bool{"created": true, "processing": true, "unknown": true, "abnormal": true}

func safelyRecoverable(orderPlan string, orderNewExp *time.Time, tenantPlan string, tenantExp *time.Time) bool {
	if tenantPlan != orderPlan {
		return false
	}
	if orderNewExp == nil || tenantExp == nil {
		return false
	}
	return tenantExp.Equal(*orderNewExp)
}
