package agent

import (
	"context"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/llm"
)

type memSink struct {
	status string
	steps  []string
}

func (s *memSink) Transition(_ string, from []string, to string) bool {
	for _, f := range from {
		if s.status == f {
			s.status = to
			return true
		}
	}
	return false
}
func (s *memSink) Step(_, kind, tool, _ string, ok bool) {
	s.steps = append(s.steps, kind+":"+tool)
}
func (s *memSink) countTool(tool string) int {
	n := 0
	for _, st := range s.steps {
		if st == "tool_call:"+tool {
			n++
		}
	}
	return n
}

// fake LLM：第一轮要调工具，第二轮给最终答复（接第 1 项 Result 形状）。
func scripted(results []llm.Result) (Completer, *int) {
	i := 0
	return func(ctx context.Context, req llm.Request) (llm.Result, error) {
		r := results[i]
		if i < len(results)-1 {
			i++
		}
		return r, nil
	}, &i
}

func TestEngineToolThenDone(t *testing.T) {
	sink := &memSink{status: StatusRunning}
	complete, _ := scripted([]llm.Result{
		{Text: "", ToolCalls: []llm.ToolCall{{ID: "c1", Name: "lookup", Arguments: "{}"}}},
		{Text: "最终答复"},
	})
	eng := &Engine{Complete: complete, Budget: 60,
		Tools: map[string]Tool{"lookup": ToolFunc{D: llm.ToolDef{Name: "lookup"}, Run: func(ctx context.Context, args string) (string, error) { return "查到 3 条", nil }}},
	}
	eng.ToolUsed = sink.countTool
	out := eng.Run(context.Background(), "r1", sink, []llm.Message{{Role: "user", Content: "帮我查"}})
	if out.Status != StatusDone || out.Answer != "最终答复" || sink.status != StatusDone {
		t.Fatalf("执行环: %+v sink=%s", out, sink.status)
	}
	if sink.countTool("lookup") != 1 {
		t.Fatalf("流水: %v", sink.steps)
	}
}

func TestEngineConfirmParkAndBudget(t *testing.T) {
	sink := &memSink{status: StatusRunning}
	complete, _ := scripted([]llm.Result{
		{ToolCalls: []llm.ToolCall{{ID: "c1", Name: "publish", Arguments: "{}"}}},
		{Text: "不该走到"},
	})
	eng := &Engine{Complete: complete, Budget: 60, ToolUsed: sink.countTool,
		Tools: map[string]Tool{"publish": ToolFunc{D: llm.ToolDef{Name: "publish"}, Write: true, Run: func(ctx context.Context, args string) (string, error) { return "发了", nil }}},
	}
	out := eng.Run(context.Background(), "r1", sink, []llm.Message{{Role: "user", Content: "发"}})
	if out.Status != StatusAwaitingConfirm || out.PendingTool != "publish" || sink.status != StatusAwaitingConfirm {
		t.Fatalf("写操作应停确认: %+v %s", out, sink.status)
	}
	// 预算耗尽 → waiting_quota
	sink2 := &memSink{status: StatusRunning}
	eng2 := &Engine{Complete: complete, Budget: 5, CallsUsed: func() int { return 5 }, Tools: eng.Tools, ToolUsed: sink2.countTool}
	out = eng2.Run(context.Background(), "r2", sink2, []llm.Message{{Role: "user", Content: "x"}})
	if out.Status != StatusWaitingQuota || sink2.status != StatusWaitingQuota {
		t.Fatalf("预算闸: %+v %s", out, sink2.status)
	}
}

func TestEngineToolCap(t *testing.T) {
	sink := &memSink{status: StatusRunning}
	// run_advisor 上限 1：模型连调两次，第二次被 cap 理由回灌，第三轮收尾。
	complete, _ := scripted([]llm.Result{
		{ToolCalls: []llm.ToolCall{{ID: "c1", Name: "run_advisor", Arguments: "{}"}}},
		{ToolCalls: []llm.ToolCall{{ID: "c2", Name: "run_advisor", Arguments: "{}"}}},
		{Text: "好，不开了"},
	})
	executed := 0
	eng := &Engine{Complete: complete, Budget: 60, ToolUsed: sink.countTool, AuthMode: "unattended",
		Tools: map[string]Tool{"run_advisor": ToolFunc{D: llm.ToolDef{Name: "run_advisor"}, Costly: true, Run: func(ctx context.Context, args string) (string, error) { executed++; return "会诊完", nil }}},
	}
	out := eng.Run(context.Background(), "r1", sink, []llm.Message{{Role: "user", Content: "x"}})
	if out.Status != StatusDone || executed != 1 {
		t.Fatalf("cap 后应只真跑一次: %+v executed=%d", out, executed)
	}
	if ToolCapReason(2, "run_advisor") == "" || ToolCapReason(1, "run_advisor") != "" || ToolCapReason(99, "lookup") != "" {
		t.Fatal("ToolCapReason 口径错（含本次、used>cap 才拒）")
	}
}

func TestQueueBudgetState(t *testing.T) {
	if d, err := DecideQueue(2, 0); err != nil || d.Status != StatusRunning {
		t.Fatalf("有空位直跑: %+v %v", d, err)
	}
	if d, _ := DecideQueue(1, 2); d.Status != StatusQueued || d.QueuePosition != 3 {
		t.Fatalf("有人排队一律队尾: %+v", d)
	}
	if _, err := DecideQueue(0, 10); err == nil || !strings.Contains(err.Error(), "排队的任务已经有 10 个了") {
		t.Fatalf("排满当场拒: %v", err)
	}
	if BudgetForPlan("free") != 15 || BudgetForPlan("enterprise") != 120 || BudgetForPlan("team") != 15 {
		t.Fatal("预算档错")
	}
	if !IsLive(StatusWaitingQuota) || IsLive(StatusDone) || !IsTerminal(StatusCancelled) {
		t.Fatal("状态集错")
	}
	if WaitingText(StatusQueued, nil, 2, "") != "同时在跑的任务已经满了，这一条排在第 2 位，前面的跑完就自动开始" {
		t.Fatal("waitingText 口径错")
	}
}

func TestCapMessagesPruneAndFold(t *testing.T) {
	big := strings.Repeat("数", 1000)
	msgs := []llm.Message{{Role: "system", Content: "sys"}}
	msgs = append(msgs, llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Name: "search", Arguments: "{}"}}})
	msgs = append(msgs, llm.Message{Role: "tool", ToolCallID: "1", Content: `{"ok":true,"summary":"` + big + `"}`})
	for i := 0; i < 8; i++ {
		msgs = append(msgs, llm.Message{Role: "user", Content: strings.Repeat("问", 30000)})
		msgs = append(msgs, llm.Message{Role: "assistant", Content: strings.Repeat("答", 30000)})
	}
	out := CapMessages(msgs, nil)
	if len([]rune(out)) > MaxMessagesChars {
		t.Fatalf("折叠后仍超限: %d", len(out))
	}
	if !strings.Contains(out, "pruned") && !strings.Contains(out, "前面的过程已折叠") {
		t.Fatal("应走剪枝或折叠")
	}
	// 不超限原样
	small := CapMessages([]llm.Message{{Role: "user", Content: "hi"}}, nil)
	if !strings.Contains(small, "hi") {
		t.Fatal("小消息原样")
	}
	// SafeCut 不拆配对
	pair := []llm.Message{{Role: "system", Content: "s"}, {Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "1", Name: "t"}}}, {Role: "tool", ToolCallID: "1", Content: "r"}, {Role: "user", Content: "u"}}
	if c := SafeCut(pair, 2); pair[c].Role == "tool" {
		t.Fatal("SafeCut 造了孤儿 tool")
	}
}
