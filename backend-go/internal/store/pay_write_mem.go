package store

import (
	"context"
	"fmt"
	"time"

	"iyunci.cn/beacon/internal/pay"
)

func (m *Memory) CreatePayOrder(_ context.Context, o PayOrder) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.orders == nil {
		m.orders = map[string]*memOrder{}
	}
	id := "ord_" + o.OutTradeNo
	m.orders[o.OutTradeNo] = &memOrder{
		ID: id, OutTradeNo: o.OutTradeNo, TenantID: o.TenantID, MemberID: o.MemberID, Plan: o.Plan,
		PeriodMonths: o.PeriodMonths, AmountFen: o.AmountFen, Status: "created", Provider: o.Provider, CreatedAt: time.Now(),
	}
	return id, nil
}

func (m *Memory) SetOrderCodeURL(_ context.Context, orderID, codeURL string, expires time.Time, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, o := range m.orders {
		if o.ID == orderID {
			o.CodeExpiresAt = &expires
		}
	}
	return nil
}

func (m *Memory) FailPayOrder(_ context.Context, orderID, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, o := range m.orders {
		if o.ID == orderID {
			o.Status = "failed"
		}
	}
	return nil
}

func (m *Memory) GetPayOrder(_ context.Context, tenantID, outTradeNo string) (*PayOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.orders[outTradeNo]
	if !ok || o.TenantID != tenantID {
		return nil, nil
	}
	return memToPayOrder(o), nil
}

func memToPayOrder(o *memOrder) *PayOrder {
	return &PayOrder{
		ID: o.ID, OutTradeNo: o.OutTradeNo, TenantID: o.TenantID, MemberID: o.MemberID, Plan: o.Plan,
		PeriodMonths: o.PeriodMonths, AmountFen: o.AmountFen, Status: o.Status, Provider: o.Provider,
		CodeExpiresAt: o.CodeExpiresAt, GrantedDays: o.GrantedDays, NewPlanExpiresAt: o.NewPlanExpiresAt,
		PrevPlan: o.PrevPlan, PrevPlanExpiresAt: o.PrevPlanExpiresAt, PaidAt: o.PaidAt, CreatedAt: o.CreatedAt,
	}
}

func (m *Memory) ClosePayOrder(_ context.Context, outTradeNo, _ string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.orders[outTradeNo]
	if !ok || o.Status != "created" {
		return false, nil
	}
	o.Status = "closed"
	return true, nil
}

func (m *Memory) ConsumedCount(_ context.Context, tenantID string, _ time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.payConsumed[tenantID], nil
}

// SeedConsumed 契约测试种子：设置某租户已消耗真实 AI 次数。
func (m *Memory) SeedConsumed(tenantID string, n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.payConsumed == nil {
		m.payConsumed = map[string]int{}
	}
	m.payConsumed[tenantID] = n
}

func (m *Memory) FindActiveRefund(_ context.Context, orderID string) (*PayRefund, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, rf := range m.payRefunds {
		if rf.OrderID == orderID && (refundReconcilable[rf.Status] || rf.Status == "success") {
			c := *rf
			return &c, nil
		}
	}
	return nil, nil
}

func (m *Memory) GetRefundByNo(_ context.Context, outRefundNo string) (*PayRefund, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rf, ok := m.payRefunds[outRefundNo]
	if !ok {
		return nil, nil
	}
	c := *rf
	return &c, nil
}

func (m *Memory) CreatePayRefund(_ context.Context, rf PayRefund) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.payRefunds == nil {
		m.payRefunds = map[string]*PayRefund{}
	}
	if _, dup := m.payRefunds[rf.OutRefundNo]; dup {
		return "", fmt.Errorf("P2002 unique outRefundNo")
	}
	id := "rf_" + rf.OutRefundNo
	c := rf
	c.ID = id
	c.Status = "created"
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now()
	}
	m.payRefunds[rf.OutRefundNo] = &c
	return id, nil
}

func (m *Memory) RevivePayRefund(_ context.Context, id string, amountRefundFen, amountTotalFen int64, reason *string, operator string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, rf := range m.payRefunds {
		if rf.ID == id {
			if rf.Status != "failed" && rf.Status != "closed" {
				return false, nil
			}
			rf.Status = "created"
			rf.AmountRefundFen = amountRefundFen
			rf.AmountTotalFen = amountTotalFen
			rf.Reason = reason
			rf.Operator = operator
			return true, nil
		}
	}
	return false, nil
}

func (m *Memory) SetRefundIDs(_ context.Context, id string, refundID *string, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, rf := range m.payRefunds {
		if rf.ID == id {
			rf.RefundID = refundID
		}
	}
	return nil
}

func (m *Memory) SetRefundStatus(_ context.Context, id, status, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, rf := range m.payRefunds {
		if rf.ID == id {
			rf.Status = status
		}
	}
	return nil
}

func (m *Memory) ApplyRefundSuccess(_ context.Context, outRefundNo, refundID string, successAt time.Time) (bool, bool, bool, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rf, ok := m.payRefunds[outRefundNo]
	if !ok {
		return false, false, false, fmt.Sprintf("退款单不存在：%s", outRefundNo), nil
	}
	if rf.Status == "success" {
		return true, true, false, "", nil
	}
	if !refundReconcilable[rf.Status] {
		return true, true, false, "", nil
	}
	o := m.orders[rf.OutTradeNo]
	if o == nil {
		return false, false, false, "原订单不存在", nil
	}
	if m.tenants == nil {
		m.tenants = map[string]*memTenant{}
	}
	tn := m.tenants[rf.TenantID]
	if tn == nil {
		tn = &memTenant{}
		m.tenants[rf.TenantID] = tn
	}
	recoverable := safelyRecoverable(o.Plan, o.NewPlanExpiresAt, tn.Plan, tn.ExpiresAt)
	rf.Status = "success"
	if refundID != "" {
		rf.RefundID = &refundID
	}
	rf.PlanRecovered = recoverable
	if o.Status == "paid" {
		o.Status = "refunded"
	}
	if recoverable {
		prev := "free"
		if o.PrevPlan != nil {
			prev = *o.PrevPlan
		}
		tn.Plan = prev
		tn.ExpiresAt = o.PrevPlanExpiresAt
	}
	return true, false, recoverable, "", nil
}

func (m *Memory) ReconcileOrderNos(_ context.Context, since time.Time, limit int) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rows := []pay.PendingOrder{}
	for _, o := range m.orders {
		rows = append(rows, pay.PendingOrder{OutTradeNo: o.OutTradeNo, Status: o.Status, CreatedAt: o.CreatedAt})
	}
	return pay.SelectPendingOrders(rows, time.Now()), nil
}

func (m *Memory) ReconcileRefundNos(_ context.Context, limit int) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rows := []pay.PendingRefund{}
	for _, rf := range m.payRefunds {
		rows = append(rows, pay.PendingRefund{OutRefundNo: rf.OutRefundNo, Status: rf.Status, CreatedAt: rf.CreatedAt})
	}
	return pay.SelectPendingRefunds(rows), nil
}

func (m *Memory) RefundSetNonSuccess(_ context.Context, outRefundNo, status string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rf, ok := m.payRefunds[outRefundNo]; ok && refundReconcilable[rf.Status] {
		rf.Status = status
	}
	return nil
}

// FindPayOrderByOutTradeNo internal 运维退款用：按商户单号全局查（tenant 由订单本身带回）。
func (m *Memory) FindPayOrderByOutTradeNo(_ context.Context, outTradeNo string) (*PayOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.orders[outTradeNo]
	if !ok {
		return nil, nil
	}
	return memToPayOrder(o), nil
}
