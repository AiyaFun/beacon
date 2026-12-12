package store

import (
	"context"
	"time"
)

func (p *Postgres) GetTenantPlan(ctx context.Context, tenantID string) (string, *time.Time, error) {
	var plan string
	var exp *time.Time
	err := p.Pool.QueryRow(ctx, `SELECT COALESCE(plan,'free'),"planExpiresAt" FROM "Tenant" WHERE id=$1`, tenantID).Scan(&plan, &exp)
	return plan, exp, err
}
func (p *Postgres) ListBillingOrders(ctx context.Context, tenantID string, take int) ([]BillingOrder, error) {
	rows, err := p.Pool.Query(ctx, `SELECT "outTradeNo",plan,"periodMonths","amountFen",status,"createdAt","paidAt" FROM "PaymentOrder" WHERE "tenantId"=$1 ORDER BY "createdAt" DESC LIMIT $2`, tenantID, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BillingOrder
	for rows.Next() {
		var o BillingOrder
		if err := rows.Scan(&o.OutTradeNo, &o.Plan, &o.PeriodMonths, &o.AmountFen, &o.Status, &o.CreatedAt, &o.PaidAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}
