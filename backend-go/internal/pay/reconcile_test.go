package pay

import (
	"testing"
	"time"
)

func TestRefundStateAndSelect(t *testing.T) {
	if ToRefundState("SUCCESS") != "SUCCESS" || ToRefundState("CLOSED") != "CLOSED" || ToRefundState("PROCESSING") != "ABNORMAL" || ToRefundState("") != "ABNORMAL" {
		t.Fatal("toRefundState 口径错（未知一律 ABNORMAL）")
	}
	now := time.Date(2026, 10, 18, 12, 0, 0, 0, time.UTC)
	orders := []PendingOrder{
		{OutTradeNo: "new", Status: "created", CreatedAt: now.Add(-time.Hour)},
		{OutTradeNo: "old", Status: "created", CreatedAt: now.Add(-8 * 24 * time.Hour)},
		{OutTradeNo: "paid", Status: "paid", CreatedAt: now.Add(-time.Hour)},
		{OutTradeNo: "mid", Status: "created", CreatedAt: now.Add(-2 * time.Hour)},
	}
	got := SelectPendingOrders(orders, now)
	if len(got) != 2 || got[0] != "mid" || got[1] != "new" {
		t.Fatalf("订单对账筛选（7天窗/最早优先）: %v", got)
	}
	refunds := []PendingRefund{
		{OutRefundNo: "r1", Status: "success", CreatedAt: now.Add(-3 * time.Hour)},
		{OutRefundNo: "r2", Status: "processing", CreatedAt: now.Add(-2 * time.Hour)},
		{OutRefundNo: "r3", Status: "unknown", CreatedAt: now.Add(-time.Hour)},
		{OutRefundNo: "r4", Status: "failed", CreatedAt: now},
	}
	got = SelectPendingRefunds(refunds)
	if len(got) != 2 || got[0] != "r2" || got[1] != "r3" {
		t.Fatalf("退款对账筛选（可复核态）: %v", got)
	}
	if DecideRefundSync(false, "processing", false) != "missing" || DecideRefundSync(true, "success", false) != "skip" ||
		DecideRefundSync(true, "processing", true) != "skip" || DecideRefundSync(true, "abnormal", false) != "apply" {
		t.Fatal("DecideRefundSync 短路口径错")
	}
}

func TestRunReconcileIsolation(t *testing.T) {
	scanned, settled := RunReconcile([]string{"a", "boom", "c"}, func(s string) bool {
		if s == "boom" {
			panic("单条炸了")
		}
		return s == "a"
	})
	if scanned != 3 || settled != 1 {
		t.Fatalf("单条失败不拖垮整轮: scanned=%d settled=%d", scanned, settled)
	}
}
