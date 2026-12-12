package store

import (
	"context"
	"testing"
	"time"
)

// TestLlmLogContract 记账双实现契约（内存实现跑全量；PG 同契约待同库回放）。
func TestLlmLogContract(t *testing.T) {
	ctx := context.Background()
	runContract := func(t *testing.T, ls LlmLogStore) {
		tenant := "t1"
		other := "t2"
		runID := "run1"
		job := "daily_recommend"
		now := time.Now()
		rows := []LlmCallRow{
			{TenantID: &tenant, Fn: "chat", Provider: "p", Model: "m", Source: "platform", RunID: &runID, CreatedAt: now},
			{TenantID: &tenant, Fn: "agent", Provider: "p", Model: "m", Source: "platform", RunID: &runID, CreatedAt: now},
			{TenantID: &tenant, Fn: "chat", Provider: "mock", Model: "mock", Source: "mock", Mocked: true, RunID: &runID, CreatedAt: now},
			{TenantID: &tenant, Fn: "chat", Provider: "p", Model: "m", Source: "byok", CreatedAt: now},
			{TenantID: &tenant, Fn: "chat", Provider: "p", Model: "m", Source: "platform", ByJob: &job, CreatedAt: now},
			{TenantID: &other, Fn: "chat", Provider: "p", Model: "m", Source: "platform", RunID: &runID, CreatedAt: now},
			{TenantID: &tenant, Fn: "chat", Provider: "p", Model: "m", Source: "platform", CreatedAt: now.Add(-48 * time.Hour)},
		}
		for _, r := range rows {
			if err := ls.RecordLlmCall(ctx, r); err != nil {
				t.Fatal(err)
			}
		}
		since := now.Add(-time.Hour)
		if n, _ := ls.CountLlmCalls(ctx, tenant, "platform", since); n != 3 {
			t.Fatalf("platform 近期应 3（含 byJob 行）: %d", n)
		}
		if n, _ := ls.CountLlmCalls(ctx, tenant, "byok", since); n != 1 {
			t.Fatalf("byok 应 1: %d", n)
		}
		if n, _ := ls.CountLlmCalls(ctx, tenant, "", since); n != 4 {
			t.Fatalf("全部来源应 4: %d", n)
		}
		if n, _ := ls.CountRunLlmCalls(ctx, runID); n != 3 {
			t.Fatalf("run 非 mock 应 3（跨租户同 runId 也数，账本事实）: %d", n)
		}
		if n, _ := ls.CountTenantCallsSince(ctx, tenant, since, false); n != 4 {
			t.Fatalf("租户消耗应 4: %d", n)
		}
		if n, _ := ls.CountTenantCallsSince(ctx, tenant, since, true); n != 3 {
			t.Fatalf("剔除 byJob 后应 3: %d", n)
		}
		if n, _ := ls.CountTenantCallsSince(ctx, tenant, now.Add(-72*time.Hour), true); n != 4 {
			t.Fatalf("72h 窗口剔 byJob 应 4（含 48h 前一行）: %d", n)
		}
	}
	t.Run("memory", func(t *testing.T) { runContract(t, NewMemory()) })
}
