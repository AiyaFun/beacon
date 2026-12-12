package pay

// 退款回调状态映射与对账纯逻辑：对位 TS lib/pay/order.ts 的
// toRefundState / REFUND_RECONCILABLE / reconcilePending{Orders,Refunds}。
// 对账的查单与兑现依赖通道与 DB，由调用方注入；本文件只管「选谁、怎么算」。

import (
	"sort"
	"time"
)

// ToRefundState 微信 refund_status → RefundState（回调不会出现 PROCESSING；
// 未知一律 ABNORMAL，与 TS 一致）。
func ToRefundState(s string) string {
	switch s {
	case "SUCCESS":
		return "SUCCESS"
	case "CLOSED":
		return "CLOSED"
	}
	return "ABNORMAL"
}

// RefundReconcilable 可复核态：只有这些状态的退款单才会被查单/回调翻转。
var RefundReconcilable = []string{"created", "processing", "unknown", "abnormal"}

func IsRefundReconcilable(status string) bool {
	for _, s := range RefundReconcilable {
		if s == status {
			return true
		}
	}
	return false
}

// PendingOrder 待对账订单行（纯判定用）。
type PendingOrder struct {
	OutTradeNo string
	Status     string
	CreatedAt  time.Time
}

// PendingRefund 待对账退款行。
type PendingRefund struct {
	OutRefundNo string
	Status      string
	CreatedAt   time.Time
}

const (
	// ReconcileWindowDays 对账窗口：二维码 2h 失效，7 天外的单微信侧已自动关闭。
	ReconcileWindowDays = 7
	// ReconcileTake 一轮对账上限：剩下的下一轮继续，它们不会消失。
	ReconcileTake = 200
)

// SelectPendingOrders 对位 reconcilePendingOrders 的筛选：status=created、
// 7 天内、最老优先、上限 200。
func SelectPendingOrders(rows []PendingOrder, now time.Time) []string {
	cutoff := now.Add(-ReconcileWindowDays * 24 * time.Hour)
	var sel []PendingOrder
	for _, r := range rows {
		if r.Status == "created" && !r.CreatedAt.Before(cutoff) {
			sel = append(sel, r)
		}
	}
	sort.SliceStable(sel, func(i, j int) bool { return sel[i].CreatedAt.Before(sel[j].CreatedAt) })
	if len(sel) > ReconcileTake {
		sel = sel[:ReconcileTake]
	}
	out := make([]string, len(sel))
	for i, r := range sel {
		out[i] = r.OutTradeNo
	}
	return out
}

// SelectPendingRefunds 对位 reconcilePendingRefunds 的筛选：可复核态、最老优先、上限 200。
func SelectPendingRefunds(rows []PendingRefund) []string {
	var sel []PendingRefund
	for _, r := range rows {
		if IsRefundReconcilable(r.Status) {
			sel = append(sel, r)
		}
	}
	sort.SliceStable(sel, func(i, j int) bool { return sel[i].CreatedAt.Before(sel[j].CreatedAt) })
	if len(sel) > ReconcileTake {
		sel = sel[:ReconcileTake]
	}
	out := make([]string, len(sel))
	for i, r := range sel {
		out[i] = r.OutRefundNo
	}
	return out
}

// RunReconcile 对账主循环的隔离口径：单条失败不让其余的这一轮也不对账
// （sync 出错视为未结算、继续下一条）。settled 数 sync 回报 true 的条数。
func RunReconcile[T any](items []T, sync func(T) bool) (scanned, settled int) {
	for _, it := range items {
		scanned++
		func() {
			defer func() { _ = recover() }()
			if sync(it) {
				settled++
			}
		}()
	}
	return scanned, settled
}

// DecideRefundSync 对位 syncRefundFromWechat 的短路口径：退款单不存在→报错；
// 非可复核态（已终态）→ 不查（skip）；查单失败 → 不动（skip）。
func DecideRefundSync(exists bool, currentStatus string, queryFailed bool) string {
	if !exists {
		return "missing"
	}
	if !IsRefundReconcilable(currentStatus) {
		return "skip"
	}
	if queryFailed {
		return "skip"
	}
	return "apply"
}
