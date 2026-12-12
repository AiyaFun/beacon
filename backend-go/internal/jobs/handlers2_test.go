package jobs

import (
	"context"
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/store"
)

func TestRunAgentLoopJob(t *testing.T) {
	r := BuildRegistry(&Deps{})
	detail, err := r.Run(context.Background(), "run_agent_loop", map[string]any{})
	if err != nil || detail != "缺少 runId" {
		t.Fatalf("缺 runId 口径不对: %q %v", detail, err)
	}
	if _, err := r.Run(context.Background(), "run_agent_loop", map[string]any{"runId": "r1"}); err == nil {
		t.Fatal("Runner 未接应报错")
	}
}

func TestRunScheduledAgentsJob(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemory()
	// 北京时间 2026-10-18 09:05（周日）
	now := time.Date(2026, 10, 18, 9, 5, 0, 0, time.FixedZone("CST", 8*3600))
	mem.AgentData = &store.AgentDataState{Schedules: []store.AgentScheduleRow{
		{ID: "s1", WorkspaceID: "ws1", AccountID: "acc1", TargetKind: "task", AtHour: 9, AtMinute: 0, Enabled: true},
		{ID: "s2", WorkspaceID: "ws1", AccountID: "acc1", TargetKind: "task", AtHour: 9, AtMinute: 30, Enabled: true},
		{ID: "s3", WorkspaceID: "ws1", AccountID: "acc1", TargetKind: "task", AtHour: 9, AtMinute: 0, Enabled: true, LastRunDay: "2026-10-18"},
	}}
	started := []string{}
	d := &Deps{Schedules: mem, Now: func() time.Time { return now },
		StartScheduled: func(_ context.Context, row store.ScheduleTickRow) error {
			started = append(started, row.ID)
			return nil
		}}
	detail, err := BuildRegistry(d).Run(ctx, "run_scheduled_agents", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(started) != 1 || started[0] != "s1" {
		t.Fatalf("应只跑 s1: %v (%s)", started, detail)
	}
	if !strings.Contains(detail, "扫 3 条 · 跑 1") {
		t.Fatalf("detail 不对: %s", detail)
	}
	// 同日再跑：s1 已被抢占（lastRunDay=今天），不应重跑
	detail, _ = BuildRegistry(d).Run(ctx, "run_scheduled_agents", nil)
	if len(started) != 1 || !strings.Contains(detail, "跑 0") {
		t.Fatalf("同日重跑不对: %v %s", started, detail)
	}
	// 起跑面未接 → 如实报错
	if _, err := BuildRegistry(&Deps{Schedules: mem}).Run(ctx, "run_scheduled_agents", nil); err == nil {
		t.Fatal("起跑面未接应报错")
	}
}

func TestGatedJobsReasons(t *testing.T) {
	r := BuildRegistry(&Deps{})
	for _, name := range []string{"ingest_hot", "daily_recommend", "push_daily_brief", "sweep_local_recipes"} {
		if !r.Has(name) {
			t.Fatalf("%s 应登记闸门", name)
		}
		if _, err := r.Run(context.Background(), name, nil); err == nil || !strings.Contains(err.Error(), "通道未接") {
			t.Fatalf("%s 应回通道闸门原因: %v", name, err)
		}
	}
}
