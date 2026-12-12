package agent

import (
	"context"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/store"
)

func TestTickAgentRuns(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemory()
	now := time.Now()
	past := now.Add(-time.Hour)
	old := now.Add(-8 * 24 * time.Hour)
	seed := []store.AgentRunRecord{
		{ID: "q1", WorkspaceID: "ws1", Status: StatusWaitingQuota, QuotaResumeAt: &past, CreatedAt: past},
		{ID: "q2", WorkspaceID: "ws1", Status: StatusWaitingQuota, QuotaResumeAt: func() *time.Time { f := now.Add(time.Hour); return &f }(), CreatedAt: past},
		{ID: "c1", WorkspaceID: "ws1", Status: StatusAwaitingConfirm, UpdatedAt: old, CreatedAt: old},
		{ID: "c2", WorkspaceID: "ws1", Status: StatusAwaitingConfirm, UpdatedAt: now, CreatedAt: now},
		{ID: "p1", WorkspaceID: "ws2", Status: StatusQueued, CreatedAt: past},
	}
	for _, r := range seed {
		if err := mem.CreateAgentRun(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	r := &Runner{Store: mem}
	res := r.TickAgentRuns(ctx)
	if res.Resumed != 1 || res.ExpiredConfirms != 1 || res.Promoted != 1 {
		t.Fatalf("tick 结果不对: %+v", res)
	}
	get := func(id string) string {
		rec, _ := mem.GetAgentRunByID(ctx, id)
		return rec.Status
	}
	if get("q1") != StatusRunning || get("q2") != StatusWaitingQuota {
		t.Fatalf("额度恢复不对: %s %s", get("q1"), get("q2"))
	}
	if get("c1") != StatusCancelled || get("c2") != StatusAwaitingConfirm {
		t.Fatalf("确认超时不对: %s %s", get("c1"), get("c2"))
	}
	if get("p1") != StatusRunning {
		t.Fatalf("提拔不对: %s", get("p1"))
	}
	// 幂等：再跑一轮不应重复处理
	res = r.TickAgentRuns(ctx)
	if res.Resumed != 0 || res.ExpiredConfirms != 0 || res.Promoted != 0 {
		t.Fatalf("第二轮应无动作: %+v", res)
	}
}
