package agent

import (
	"context"
	"testing"

	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
)

func TestRunnerPersistsRunAndSteps(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemory()
	_ = mem.CreateAgentRun(ctx, store.AgentRunRecord{ID: "r1", WorkspaceID: "w1", AccountID: "a1", MemberID: "m1", Goal: "查选题", Status: StatusRunning, Messages: `[{"role":"system","content":"sys"},{"role":"user","content":"查选题"}]`, AuthMode: "unattended", CallBudget: 60})
	calls := 0
	runner := &Runner{Store: mem, Complete: func(ctx context.Context, req llm.Request) (llm.Result, error) {
		calls++
		if calls == 1 {
			return llm.Result{ToolCalls: []llm.ToolCall{{ID: "c1", Name: "lookup", Arguments: "{}"}}}, nil
		}
		return llm.Result{Text: "查完了"}, nil
	}, Tools: func(ctx context.Context, rec store.AgentRunRecord) (map[string]Tool, map[string]bool, error) {
		return map[string]Tool{"lookup": ToolFunc{D: llm.ToolDef{Name: "lookup"}, Run: func(ctx context.Context, args string) (string, error) { return "3 条", nil }}}, nil, nil
	}}
	if err := runner.RunNow(ctx, "r1"); err != nil {
		t.Fatal(err)
	}
	rec, _ := mem.GetAgentRun(ctx, "w1", "r1")
	if rec.Status != StatusDone || rec.Answer == nil || *rec.Answer != "查完了" {
		t.Fatalf("落库结局: %+v", rec)
	}
	steps, _ := mem.ListAgentSteps(ctx, "r1")
	if len(steps) < 3 {
		t.Fatalf("流水应含 tool_call/tool_result/answer: %+v", steps)
	}
	if rec.LeaseUntil != nil {
		t.Fatal("终态应清租约")
	}
	// 租约被占时 RunNow 安静退出
	_ = mem.CreateAgentRun(ctx, store.AgentRunRecord{ID: "r2", WorkspaceID: "w1", Status: StatusRunning, Messages: `[{"role":"user","content":"x"}]`, CallBudget: 60})
	lease := rec.UpdatedAt.Add(600_000_000_000)
	_ = lease
	if ok, _ := mem.ClaimAgentLease(ctx, "r2", rec.UpdatedAt, rec.UpdatedAt.Add(600_000_000_000)); !ok {
		t.Fatal("预占租约失败")
	}
	before, _ := mem.GetAgentRun(ctx, "w1", "r2")
	_ = runner.RunNow(ctx, "r2")
	after, _ := mem.GetAgentRun(ctx, "w1", "r2")
	if after.Status != before.Status || after.Steps != 0 {
		t.Fatal("租约被占不应推进")
	}
}

func TestRunnerWakeChildRun(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemory()
	pending := `{"id":"c9","name":"run_agent","arguments":"{}"}`
	waiting := "run:child1"
	_ = mem.CreateAgentRun(ctx, store.AgentRunRecord{ID: "p1", WorkspaceID: "w1", Status: StatusWaitingBrowser, Messages: `[{"role":"user","content":"派活"}]`, Pending: &pending, WaitingOn: &waiting, CallBudget: 60})
	_ = mem.CreateAgentRun(ctx, store.AgentRunRecord{ID: "child1", WorkspaceID: "w1", Status: StatusDone, Messages: `[]`, Answer: store.StrPtr("子任务答复"), CallBudget: 60})
	runner := &Runner{Store: mem, Complete: func(ctx context.Context, req llm.Request) (llm.Result, error) {
		return llm.Result{Text: "父续跑答复"}, nil
	}, Tools: func(ctx context.Context, rec store.AgentRunRecord) (map[string]Tool, map[string]bool, error) {
		return nil, nil, nil
	}}
	if !runner.SettleChildRun(ctx, "run:child1", nil) {
		t.Fatal("子运行终态应叫醒父运行")
	}
	runner.Settle()
	rec, _ := mem.GetAgentRun(ctx, "w1", "p1")
	if rec.Status != StatusDone {
		t.Fatalf("叫醒后续跑应 done: %+v", rec)
	}
	steps, _ := mem.ListAgentSteps(ctx, "p1")
	found := false
	for _, s := range steps {
		if s.Kind == "tool_result" && s.Tool == "run_agent" {
			found = true
		}
	}
	if !found {
		t.Fatalf("叫醒应补 tool_result 流水: %+v", steps)
	}
}

func TestNeedsConfirmMatrix(t *testing.T) {
	write := ToolFunc{Write: true}
	contract := ToolFunc{Write: true, Contract: true}
	read := ToolFunc{}
	cases := []struct {
		mode string
		tool Tool
		name string
		pre  map[string]bool
		want bool
	}{
		{"confirm_each", write, "w", nil, true},
		{"unattended", write, "w", nil, false},
		{"unattended", contract, "w", nil, true},
		{"confirm_each", contract, "w", map[string]bool{"w": true}, true},
		{"preauthorized", write, "w", map[string]bool{"w": true}, false},
		{"preauthorized", write, "x", map[string]bool{"w": true}, true},
		{"", read, "r", nil, false},
		{"bogus", write, "w", nil, true},
	}
	for i, c := range cases {
		e := &Engine{AuthMode: c.mode, Preauthorized: c.pre}
		if got := e.needsConfirm(c.tool, c.name); got != c.want {
			t.Fatalf("case %d: got %v want %v", i, got, c.want)
		}
	}
}
