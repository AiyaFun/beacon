package agent

import (
	"context"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

func seedConfirmRun(t *testing.T, mem *store.Memory) {
	t.Helper()
	pending := `{"id":"c1","name":"create_draft","arguments":"{}"}`
	err := mem.CreateAgentRun(context.Background(), store.AgentRunRecord{
		ID: "r1", WorkspaceID: "ws1", MemberID: "m1", Status: StatusAwaitingConfirm,
		Pending: &pending, Messages: `[{"role":"user","content":"写一篇"}]`,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDecidePendingCall(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemory()
	seedConfirmRun(t, mem)
	r := &Runner{Store: mem}
	// 别人不能确认
	if err := r.DecidePendingCall(ctx, "ws1", "m2", "r1", true, nil); err == nil {
		t.Fatal("非发起人应报错")
	}
	// 拒绝：补 tool 回复 + rejected 流水 + 回 running
	if err := r.DecidePendingCall(ctx, "ws1", "m1", "r1", false, nil); err != nil {
		t.Fatal(err)
	}
	rec, _ := mem.GetAgentRun(ctx, "ws1", "r1")
	if rec.Status != StatusRunning {
		t.Fatalf("拒绝后应 running: %s", rec.Status)
	}
	steps, _ := mem.ListAgentSteps(ctx, "r1")
	found := false
	for _, s := range steps {
		if s.Kind == "rejected" {
			found = true
		}
	}
	if !found {
		t.Fatal("应记 rejected 流水")
	}

	// 同意：同步执行 + 回 running；第二次裁决幂等（已不在等确认）
	mem2 := store.NewMemory()
	seedConfirmRun(t, mem2)
	r2 := &Runner{Store: mem2}
	executed := 0
	exec := func(context.Context, PendingCall) ExecutedCall {
		executed++
		return ExecutedCall{OK: true, Message: `{"ok":true,"draftId":"d9","artifacts":[{"kind":"draft","refId":"d9","label":"新建草稿"}]}`}
	}
	artifacts := 0
	r2.Artifacts = func(ctx context.Context, rec store.AgentRunRecord, call PendingCall, result string) {
		artifacts += len(ParseArtifacts(result))
	}
	if err := r2.DecidePendingCall(ctx, "ws1", "m1", "r1", true, exec); err != nil {
		t.Fatal(err)
	}
	if executed != 1 || artifacts != 1 {
		t.Fatalf("执行/产物不对: %d %d", executed, artifacts)
	}
	rec, _ = mem2.GetAgentRun(ctx, "ws1", "r1")
	if rec.Status != StatusRunning || !strings.Contains(rec.Messages, "draftId") {
		t.Fatalf("同意后不对: %s %s", rec.Status, rec.Messages)
	}
	// WaitFor：park 回 waiting_browser，pending 恢复
	mem3 := store.NewMemory()
	seedConfirmRun(t, mem3)
	r3 := &Runner{Store: mem3}
	execWait := func(context.Context, PendingCall) ExecutedCall {
		return ExecutedCall{OK: true, Message: "已排队", WaitFor: "browser:t1"}
	}
	if err := r3.DecidePendingCall(ctx, "ws1", "m1", "r1", true, execWait); err != nil {
		t.Fatal(err)
	}
	rec, _ = mem3.GetAgentRun(ctx, "ws1", "r1")
	if rec.Status != StatusWaitingBrowser || rec.Pending == nil || rec.WaitingOn == nil {
		t.Fatalf("park 不对: %+v", rec)
	}
}

func TestAppendUserNote(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemory()
	_ = mem.CreateAgentRun(ctx, store.AgentRunRecord{ID: "r1", WorkspaceID: "ws1", MemberID: "m1", Status: StatusDone, CallBudget: 10})
	r := &Runner{Store: mem}
	if err := r.AppendUserNote(ctx, "ws1", "m2", "r1", "再改改", 20); err == nil {
		t.Fatal("非发起人应报错")
	}
	if err := r.AppendUserNote(ctx, "ws1", "m1", "r1", "  ", 20); err == nil {
		t.Fatal("空追问应报错")
	}
	if err := r.AppendUserNote(ctx, "ws1", "m1", "r1", "标题再改改", 20); err != nil {
		t.Fatal(err)
	}
	rec, _ := mem.GetAgentRun(ctx, "ws1", "r1")
	if rec.Status != StatusRunning || rec.CallBudget != 30 || rec.Episode != 1 {
		t.Fatalf("续跑不对: %+v", rec)
	}
	notes := r.DrainNotes(ctx, "r1")
	if len(notes) != 1 || !strings.Contains(notes[0].Content, "标题再改改") {
		t.Fatalf("排干不对: %+v", notes)
	}
	if again := r.DrainNotes(ctx, "r1"); len(again) != 0 {
		t.Fatal("已消费不应再排")
	}
}
