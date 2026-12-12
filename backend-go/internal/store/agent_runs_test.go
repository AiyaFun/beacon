package store

import (
	"context"
	"testing"
	"time"
)

// AgentRunStore 契约：内存实现全量验证；PG 实现同接口同语义，待测试库同库回放（见方案文档验证债）。
func TestAgentRunStoreContract(t *testing.T) {
	ctx := context.Background()
	var st AgentRunStore = NewMemory()
	rec := AgentRunRecord{ID: "r1", WorkspaceID: "w1", AccountID: "a1", MemberID: "m1", Goal: "做一件事", Status: "running", Messages: "[]", CallBudget: 15}
	if err := st.CreateAgentRun(ctx, rec); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetAgentRun(ctx, "w1", "r1")
	if err != nil || got == nil || got.Goal != "做一件事" {
		t.Fatalf("get: %v %+v", err, got)
	}
	if other, _ := st.GetAgentRun(ctx, "w2", "r1"); other != nil {
		t.Fatal("跨工作区不应读到")
	}
	// 乐观锁：from 不匹配不动
	ok, _ := st.TransitionAgentRun(ctx, "r1", []string{"queued"}, "done", AgentRunPatch{})
	if ok {
		t.Fatal("from 不匹配应落空")
	}
	// 流水 seq 自增与 steps 同步
	_ = st.AppendAgentStep(ctx, AgentStepRecord{RunID: "r1", Kind: "tool_call", Tool: "list_topics", Args: "{}", OK: true})
	_ = st.AppendAgentStep(ctx, AgentStepRecord{RunID: "r1", Kind: "tool_result", Tool: "list_topics", Result: "好", OK: true})
	steps, _ := st.ListAgentSteps(ctx, "r1")
	if len(steps) != 2 || steps[0].Seq != 1 || steps[1].Seq != 2 {
		t.Fatalf("steps: %+v", steps)
	}
	if n, _ := st.CountAgentSteps(ctx, "r1", "tool_call", "list_topics"); n != 1 {
		t.Fatalf("count=%d", n)
	}
	got, _ = st.GetAgentRun(ctx, "w1", "r1")
	if got.Steps != 2 {
		t.Fatalf("run.steps=%d 应与流水同步", got.Steps)
	}
	// 租约：抢到后未过期抢不到，过期后可再抢
	now := time.Now()
	lease := now.Add(10 * time.Minute)
	if ok, _ := st.ClaimAgentLease(ctx, "r1", now, lease); !ok {
		t.Fatal("首次抢租约应成功")
	}
	if ok, _ := st.ClaimAgentLease(ctx, "r1", now, lease); ok {
		t.Fatal("租约未过期不应被抢")
	}
	if ok, _ := st.ClaimAgentLease(ctx, "r1", lease.Add(time.Second), lease.Add(20*time.Minute)); !ok {
		t.Fatal("租约过期应可接手")
	}
	// 挂起 + waitingOn 反查 + patch
	ans := "等浏览器"
	ok, _ = st.TransitionAgentRun(ctx, "r1", []string{"running"}, "waiting_browser", AgentRunPatch{WaitingOn: StrPtr("browser:t1"), Pending: StrPtr(`{"id":"c1","name":"dispatch_browser_task","arguments":"{}"}`), ClearLease: true})
	if !ok {
		t.Fatal("转 waiting_browser 应成功")
	}
	waiting, _ := st.ListAgentRunsWaitingOn(ctx, "browser:t1")
	if len(waiting) != 1 {
		t.Fatalf("waitingOn 反查=%d", len(waiting))
	}
	_ = ans
	ok, _ = st.PatchAgentRun(ctx, "r1", "waiting_browser", AgentRunPatch{ClearWaitingOn: true, ClearPending: true})
	if !ok {
		t.Fatal("patch 应成功")
	}
	got, _ = st.GetAgentRun(ctx, "w1", "r1")
	if got.WaitingOn != nil || got.Pending != nil || got.LeaseUntil != nil {
		t.Fatal("Clear* 应置空")
	}
	// 计数
	if n, _ := st.CountAgentRunsByStatus(ctx, "w1", "waiting_browser"); n != 1 {
		t.Fatalf("countByStatus=%d", n)
	}
	rows, _ := st.ListAgentRuns(ctx, "w1", 10)
	if len(rows) != 1 {
		t.Fatalf("list=%d", len(rows))
	}
}
