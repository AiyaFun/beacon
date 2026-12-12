package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func (p *Postgres) CreatePayOrder(ctx context.Context, o PayOrder) (string, error) {
	id := newCUIDish()
	_, err := p.Pool.Exec(ctx, `INSERT INTO "PaymentOrder"(id,"outTradeNo","tenantId","memberId",plan,"periodMonths","amountFen",provider,"updatedAt") VALUES($1,$2,$3,$4,$5,$6,$7,$8,now())`,
		id, o.OutTradeNo, o.TenantID, o.MemberID, o.Plan, o.PeriodMonths, o.AmountFen, o.Provider)
	return id, err
}

func (p *Postgres) SetOrderCodeURL(ctx context.Context, orderID, codeURL string, expires time.Time, requestID string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "PaymentOrder" SET "codeUrl"=$2,"codeExpiresAt"=$3,"requestId"=$4 WHERE id=$1`, orderID, codeURL, expires, requestID)
	return err
}

func (p *Postgres) FailPayOrder(ctx context.Context, orderID, reason string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "PaymentOrder" SET status='failed',"failReason"=$2,"closedAt"=now() WHERE id=$1`, orderID, reason)
	return err
}

const payOrderCols = `id,"outTradeNo","tenantId","memberId",plan,"periodMonths","amountFen",status,provider,"codeUrl","codeExpiresAt","paidAt","closedAt","transactionId","prevPlan","prevPlanExpiresAt","grantedDays","newPlanExpiresAt","failReason","createdAt"`

func scanPayOrder(row pgx.Row) (*PayOrder, error) {
	var o PayOrder
	var granted *int
	err := row.Scan(&o.ID, &o.OutTradeNo, &o.TenantID, &o.MemberID, &o.Plan, &o.PeriodMonths, &o.AmountFen, &o.Status, &o.Provider, &o.CodeURL, &o.CodeExpiresAt, &o.PaidAt, &o.ClosedAt, &o.TransactionID, &o.PrevPlan, &o.PrevPlanExpiresAt, &granted, &o.NewPlanExpiresAt, &o.FailReason, &o.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	o.GrantedDays = granted
	return &o, nil
}

func (p *Postgres) GetPayOrder(ctx context.Context, tenantID, outTradeNo string) (*PayOrder, error) {
	return scanPayOrder(p.Pool.QueryRow(ctx, `SELECT `+payOrderCols+` FROM "PaymentOrder" WHERE "tenantId"=$1 AND "outTradeNo"=$2`, tenantID, outTradeNo))
}

func (p *Postgres) ClosePayOrder(ctx context.Context, outTradeNo, reason string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "PaymentOrder" SET status='closed',"closedAt"=now(),"failReason"=$2 WHERE "outTradeNo"=$1 AND status='created'`, outTradeNo, reason)
	return tag.RowsAffected() > 0, err
}

func (p *Postgres) ConsumedCount(ctx context.Context, tenantID string, since time.Time) (int, error) {
	var n int
	err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM "LlmCallLog" WHERE "tenantId"=$1 AND mocked=false AND "byJob" IS NULL AND "createdAt">=$2`, tenantID, since).Scan(&n)
	return n, err
}

const payRefundCols = `id,"outRefundNo","orderId","outTradeNo","tenantId","amountRefundFen","amountTotalFen",reason,operator,status,"refundId","planRecovered"`

func scanPayRefund(row pgx.Row) (*PayRefund, error) {
	var rf PayRefund
	err := row.Scan(&rf.ID, &rf.OutRefundNo, &rf.OrderID, &rf.OutTradeNo, &rf.TenantID, &rf.AmountRefundFen, &rf.AmountTotalFen, &rf.Reason, &rf.Operator, &rf.Status, &rf.RefundID, &rf.PlanRecovered)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rf, nil
}

func (p *Postgres) FindActiveRefund(ctx context.Context, orderID string) (*PayRefund, error) {
	return scanPayRefund(p.Pool.QueryRow(ctx, `SELECT `+payRefundCols+` FROM "WxPayRefund" WHERE "orderId"=$1 AND status IN ('created','processing','unknown','abnormal','success') LIMIT 1`, orderID))
}

func (p *Postgres) GetRefundByNo(ctx context.Context, outRefundNo string) (*PayRefund, error) {
	return scanPayRefund(p.Pool.QueryRow(ctx, `SELECT `+payRefundCols+` FROM "WxPayRefund" WHERE "outRefundNo"=$1`, outRefundNo))
}

func (p *Postgres) CreatePayRefund(ctx context.Context, rf PayRefund) (string, error) {
	id := newCUIDish()
	_, err := p.Pool.Exec(ctx, `INSERT INTO "WxPayRefund"(id,"outRefundNo","orderId","outTradeNo","tenantId","amountRefundFen","amountTotalFen",reason,operator,"updatedAt") VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,now())`,
		id, rf.OutRefundNo, rf.OrderID, rf.OutTradeNo, rf.TenantID, rf.AmountRefundFen, rf.AmountTotalFen, rf.Reason, rf.Operator)
	return id, err
}

func (p *Postgres) RevivePayRefund(ctx context.Context, id string, amountRefundFen, amountTotalFen int64, reason *string, operator string) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `UPDATE "WxPayRefund" SET status='created',"amountRefundFen"=$2,"amountTotalFen"=$3,reason=$4,operator=$5,"failReason"=NULL WHERE id=$1 AND status IN ('failed','closed')`, id, amountRefundFen, amountTotalFen, reason, operator)
	return tag.RowsAffected() > 0, err
}

func (p *Postgres) SetRefundIDs(ctx context.Context, id string, refundID *string, requestID string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "WxPayRefund" SET "refundId"=$2,"requestId"=$3 WHERE id=$1`, id, refundID, requestID)
	return err
}

func (p *Postgres) SetRefundStatus(ctx context.Context, id, status, failReason string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "WxPayRefund" SET status=$2,"failReason"=$3 WHERE id=$1`, id, status, failReason)
	return err
}

func (p *Postgres) ApplyRefundSuccess(ctx context.Context, outRefundNo, refundID string, successAt time.Time) (bool, bool, bool, string, error) {
	rf, err := p.GetRefundByNo(ctx, outRefundNo)
	if err != nil {
		return false, false, false, "", err
	}
	if rf == nil {
		return false, false, false, fmt.Sprintf("退款单不存在：%s", outRefundNo), nil
	}
	if rf.Status == "success" {
		return true, true, false, "", nil
	}
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return false, false, false, "", err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT 1 FROM "Tenant" WHERE id=$1 FOR UPDATE`, rf.TenantID); err != nil {
		return false, false, false, "", err
	}
	var orderPlan string
	var prevPlan *string
	var prevExp, newExp *time.Time
	if err := tx.QueryRow(ctx, `SELECT plan,"prevPlan","prevPlanExpiresAt","newPlanExpiresAt" FROM "PaymentOrder" WHERE id=$1`, rf.OrderID).Scan(&orderPlan, &prevPlan, &prevExp, &newExp); err != nil {
		return false, false, false, "原订单不存在", nil
	}
	var tenantPlan string
	var tenantExp *time.Time
	if err := tx.QueryRow(ctx, `SELECT plan,"planExpiresAt" FROM "Tenant" WHERE id=$1`, rf.TenantID).Scan(&tenantPlan, &tenantExp); err != nil {
		return false, false, false, "租户不存在", nil
	}
	recoverable := safelyRecoverable(orderPlan, newExp, tenantPlan, tenantExp)
	var recoveredPlan *string
	var recoveredExp *time.Time
	if recoverable {
		rp := "free"
		if prevPlan != nil {
			rp = *prevPlan
		}
		recoveredPlan = &rp
		recoveredExp = prevExp
	}
	var rid *string
	if refundID != "" {
		rid = &refundID
	}
	tag, err := tx.Exec(ctx, `UPDATE "WxPayRefund" SET status='success',"refundId"=COALESCE($2,"refundId"),"successAt"=$3,"planRecovered"=$4,"recoveredPlan"=$5,"recoveredPlanExpiresAt"=$6 WHERE id=$1 AND status IN ('created','processing','unknown','abnormal')`,
		rf.ID, rid, successAt, recoverable, recoveredPlan, recoveredExp)
	if err != nil {
		if strings.Contains(err.Error(), "23505") {
			_ = tx.Rollback(ctx)
			return true, true, false, "", nil
		}
		return false, false, false, "", err
	}
	if tag.RowsAffected() == 0 {
		return true, true, false, "", nil
	}
	if _, err := tx.Exec(ctx, `UPDATE "PaymentOrder" SET status='refunded' WHERE id=$1 AND status='paid'`, rf.OrderID); err != nil {
		return false, false, false, "", err
	}
	if recoverable {
		if _, err := tx.Exec(ctx, `UPDATE "Tenant" SET plan=$2,"planExpiresAt"=$3 WHERE id=$1`, rf.TenantID, *recoveredPlan, recoveredExp); err != nil {
			return false, false, false, "", err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return false, false, false, "", err
	}
	return true, false, recoverable, "", nil
}

func (p *Postgres) ReconcileOrderNos(ctx context.Context, since time.Time, limit int) ([]string, error) {
	rows, err := p.Pool.Query(ctx, `SELECT "outTradeNo" FROM "PaymentOrder" WHERE status='created' AND "createdAt">=$1 ORDER BY "createdAt" ASC LIMIT $2`, since, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var no string
		if err := rows.Scan(&no); err == nil {
			out = append(out, no)
		}
	}
	return out, nil
}

func (p *Postgres) ReconcileRefundNos(ctx context.Context, limit int) ([]string, error) {
	rows, err := p.Pool.Query(ctx, `SELECT "outRefundNo" FROM "WxPayRefund" WHERE status IN ('created','processing','unknown','abnormal') ORDER BY "createdAt" ASC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var no string
		if err := rows.Scan(&no); err == nil {
			out = append(out, no)
		}
	}
	return out, nil
}

func (p *Postgres) RefundSetNonSuccess(ctx context.Context, outRefundNo, status string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "WxPayRefund" SET status=$2,"failReason"=$3 WHERE "outRefundNo"=$1 AND status IN ('created','processing','unknown','abnormal')`, outRefundNo, status, "微信退款状态 "+strings.ToUpper(status))
	return err
}

// FindPayOrderByOutTradeNo internal 运维退款用：按商户单号全局查。
func (p *Postgres) FindPayOrderByOutTradeNo(ctx context.Context, outTradeNo string) (*PayOrder, error) {
	return scanPayOrder(p.Pool.QueryRow(ctx, `SELECT `+payOrderCols+` FROM "PaymentOrder" WHERE "outTradeNo"=$1`, outTradeNo))
}
