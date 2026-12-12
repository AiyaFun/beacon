package jobs

import (
	"context"
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/store"
)

func TestRegistryMigratedAndUnmigrated(t *testing.T) {
	if len(AllJobNames) != 17 || len(Schedules) != 16 {
		t.Fatalf("盘点数不对: names=%d schedules=%d", len(AllJobNames), len(Schedules))
	}
	r := BuildRegistry(&Deps{})
	for _, name := range []string{"reconcile_orders", "tick_agent_runs", "plan_expiry_notice", "purge_retention"} {
		if !r.Has(name) {
			t.Fatalf("已迁 %s 未注册", name)
		}
	}
	if _, err := r.Run(context.Background(), "ingest_hot", nil); err == nil || !strings.Contains(err.Error(), "通道未接") {
		t.Fatalf("无通道应明确闸门报错: %v", err)
	}
	// 无计费面：reconcile 如实跳过（与 TS detail 一致）
	detail, err := r.Run(context.Background(), "reconcile_orders", nil)
	if err != nil || detail != "这个版本没有计费面，跳过" {
		t.Fatalf("无计费面口径不对: %q %v", detail, err)
	}
}

func TestReconcileWithFakeMerchant(t *testing.T) {
	d := &Deps{PaymentEnabled: true,
		PendingOrders: func(context.Context) ([]string, error) { return []string{"o1", "o2", "o3"}, nil },
		SyncOrder:     func(_ context.Context, no string) bool { return no != "o2" },
	}
	detail, err := BuildRegistry(d).Run(context.Background(), "reconcile_orders", nil)
	if err != nil || detail != "待支付订单 3 单，补发 2 单" {
		t.Fatalf("对账不对: %q %v", detail, err)
	}
	// 商户未接：如实报错不假装
	d2 := &Deps{PaymentEnabled: true}
	if _, err := BuildRegistry(d2).Run(context.Background(), "reconcile_orders", nil); err == nil {
		t.Fatal("商户未接应报错")
	}
}

func TestPlanExpiryNoticeJob(t *testing.T) {
	now := time.Date(2026, 10, 18, 10, 0, 0, 0, time.UTC)
	notified := []string{}
	d := &Deps{
		Now: func() time.Time { return now },
		ExpiryTenants: func(_ context.Context, _, _ time.Time) ([]ExpiryTenant, error) {
			return []ExpiryTenant{
				{ID: "t1", Plan: "personal", ExpiresAt: now.Add(2 * 24 * time.Hour), WorkspaceIDs: []string{"ws1"}},
				{ID: "t2", Plan: "free", ExpiresAt: now.Add(2 * 24 * time.Hour), WorkspaceIDs: []string{"ws2"}},
			}, nil
		},
		SentRefIDs: func(context.Context, []string, string) ([]string, error) { return nil, nil },
		Notify: func(_ context.Context, ws, kind, refID, title, body string) error {
			notified = append(notified, ws+":"+refID)
			return nil
		},
	}
	detail, err := BuildRegistry(d).Run(context.Background(), "plan_expiry_notice", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(detail, "扫描 2 个到期窗口内租户 / 提醒 1 个") || len(notified) != 1 {
		t.Fatalf("到期提醒不对: %q %v", detail, notified)
	}
	// 退款对账失败 → -1 口径进 detail
	d.PaymentEnabled = true
	d.ReconcileRefunds = func(context.Context) (int, int, error) { return 0, 0, context.DeadlineExceeded }
	detail, _ = BuildRegistry(d).Run(context.Background(), "plan_expiry_notice", nil)
	if !strings.Contains(detail, "退款对账**没跑成**") {
		t.Fatalf("退款没跑成口径不对: %q", detail)
	}
}

func TestPurgeRetentionJobMemory(t *testing.T) {
	mem := store.NewMemory()
	old := time.Now().Add(-200 * 24 * time.Hour)
	tenant := "t1"
	mem.LlmCalls = []store.LlmCallRow{
		{TenantID: nil, CreatedAt: old},        // 孤儿旧日志 → 删
		{TenantID: &tenant, CreatedAt: old},    // 有租户归属 → 留
		{TenantID: nil, CreatedAt: time.Now()}, // 孤儿新日志 → 留
	}
	d := &Deps{Retention: mem}
	detail, err := BuildRegistry(d).Run(context.Background(), "purge_retention", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(detail, "孤儿日志 1 条") || !strings.Contains(detail, "removal_resweep") {
		t.Fatalf("清理 detail 不对: %q", detail)
	}
	if len(mem.LlmCalls) != 2 {
		t.Fatalf("应留 2 条: %d", len(mem.LlmCalls))
	}
}

func TestPlanExpiryNoticeGateWhenUnwired(t *testing.T) {
	// 数据面未组装时必须如实回闸门错误（轮26 前线上 failed 的口径），绝不假绿。
	_, err := BuildRegistry(&Deps{}).Run(context.Background(), "plan_expiry_notice", nil)
	if err == nil || !strings.Contains(err.Error(), "到期扫描/通知数据面未接") {
		t.Fatalf("未接闸门不对: %v", err)
	}
}
