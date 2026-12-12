package store

import (
	"context"
	"fmt"
	"iyunci.cn/beacon/internal/pay"
	"time"
)

func (p *Postgres) FulfillOrder(ctx context.Context, outTradeNo, txID string, amount *int64, paidAt time.Time) (bool, bool, string, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return false, false, "", err
	}
	defer tx.Rollback(ctx)
	var orderID, tenantID, plan, status string
	var period int
	var amountFen int64
	err = tx.QueryRow(ctx, `SELECT id,"tenantId",plan,"periodMonths","amountFen",status FROM "PaymentOrder" WHERE "outTradeNo"=$1`, outTradeNo).Scan(&orderID, &tenantID, &plan, &period, &amountFen, &status)
	if err != nil {
		return false, false, fmt.Sprintf("订单不存在：%s", outTradeNo), nil
	}
	if amount != nil && *amount != amountFen {
		_, _ = tx.Exec(ctx, `UPDATE "PaymentOrder" SET status='failed',"failReason"=$2,"closedAt"=now() WHERE id=$1 AND status='created'`, orderID, fmt.Sprintf("金额不匹配：下单 %d 分，实收 %d 分", amountFen, *amount))
		_ = tx.Commit(ctx)
		return false, false, fmt.Sprintf("金额不匹配：下单 %d 分，实收 %d 分", amountFen, *amount), nil
	}
	if status != "created" {
		return true, true, "", nil
	}
	// 行锁（schema 限定由 search_path 承担，见 NewPostgres）
	var curPlan string
	var curExp *time.Time
	if _, err := tx.Exec(ctx, `SELECT 1 FROM "Tenant" WHERE id=$1 FOR UPDATE`, tenantID); err != nil {
		return false, false, "", err
	}
	if err := tx.QueryRow(ctx, `SELECT plan,"planExpiresAt" FROM "Tenant" WHERE id=$1`, tenantID).Scan(&curPlan, &curExp); err != nil {
		return false, false, "租户不存在", nil
	}
	g := pay.ComputeGrant(curPlan, curExp, plan, period, paidAt)
	tag, err := tx.Exec(ctx, `UPDATE "PaymentOrder" SET status='paid',"transactionId"=$2,"paidAt"=$3,"prevPlan"=$4,"prevPlanExpiresAt"=$5,"grantedDays"=$6,"newPlanExpiresAt"=$7 WHERE id=$1 AND status='created'`, orderID, txID, paidAt, curPlan, curExp, g.GrantedDays, g.NewExpiresAt)
	if err != nil {
		return false, false, "", err
	}
	if tag.RowsAffected() == 0 {
		return true, true, "", nil
	}
	if _, err := tx.Exec(ctx, `UPDATE "Tenant" SET plan=$2,"planExpiresAt"=$3 WHERE id=$1`, tenantID, plan, g.NewExpiresAt); err != nil {
		return false, false, "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, false, "", err
	}
	return true, false, "", nil
}
func (p *Postgres) RecordNotify(ctx context.Context, notifyID, outTradeNo, eventType string) (bool, error) {
	var processed bool
	err := p.Pool.QueryRow(ctx, `SELECT processed FROM "WxPayNotifyLog" WHERE "notifyId"=$1`, notifyID).Scan(&processed)
	if err == nil {
		return processed, nil
	}
	_, err = p.Pool.Exec(ctx, `INSERT INTO "WxPayNotifyLog"(id,"notifyId","outTradeNo","eventType") VALUES($1,$2,$3,$4) ON CONFLICT ("notifyId") DO NOTHING`, newCUIDish(), notifyID, outTradeNo, eventType)
	return false, err
}
func (p *Postgres) MarkNotifyProcessed(ctx context.Context, notifyID string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "WxPayNotifyLog" SET processed=true WHERE "notifyId"=$1`, notifyID)
	return err
}
