package store

import (
	"context"
	"time"
)

func (m *Memory) GetTenantPlan(_ context.Context, tenantID string) (string, *time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.BillingPlan != "" {
		return m.BillingPlan, m.BillingExpiresAt, nil
	}
	// 支付兑现/回收写在 tenants 表（pay 真值点），读侧以它为准
	if t, ok := m.tenants[tenantID]; ok && t.Plan != "" {
		return t.Plan, t.ExpiresAt, nil
	}
	return "free", nil, nil
}
func (m *Memory) ListBillingOrders(_ context.Context, tenantID string, take int) ([]BillingOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := append([]BillingOrder{}, m.BillingOrders...)
	if len(out) > take {
		out = out[:take]
	}
	return out, nil
}
