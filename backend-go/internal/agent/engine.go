package agent

// 最小执行环：对位 run.ts 主循环的可迁骨架（轮次/每轮工具数/预算/工具上限/
// 确认闸/终态），以注入的 llm 网关 Complete 与 Tool 接口驱动。
// 与 TS 的边界：真实工具注册表、租约/kick、DB 流水与通知未迁；本环只在
// 内存 Sink 上跑，供契约测试以 fake LLM 验证调度与状态机。

import (
	"context"
	"encoding/json"
	"strings"

	"iyunci.cn/beacon/internal/llm"
)

// 执行常量（对位 run.ts）。
const (
	MaxRounds       = 12
	MaxCallsPerTurn = 5
	LeaseMS         = 10 * 60_000
)

// Tool 是执行环的工具面（对位 AgentTool 的三必答：写？花钱？+定义与执行）。
type Tool interface {
	Def() llm.ToolDef
	IsWrite() bool
	IsCostly() bool
	IsContract() bool
	Execute(ctx context.Context, args string) (string, error)
}

// Waiter 是可选面：工具执行后要等外部结果时给出等待令牌（<类型>:<id>），执行环挂起。
type Waiter interface {
	WaitToken() string
}

// ToolFunc 便于测试/适配的函数式 Tool。
type ToolFunc struct {
	D        llm.ToolDef
	Write    bool
	Costly   bool
	Contract bool
	Wait     string
	Run      func(ctx context.Context, args string) (string, error)
}

func (t ToolFunc) Def() llm.ToolDef  { return t.D }
func (t ToolFunc) IsWrite() bool     { return t.Write }
func (t ToolFunc) IsCostly() bool    { return t.Costly }
func (t ToolFunc) IsContract() bool  { return t.Contract }
func (t ToolFunc) WaitToken() string { return t.Wait }
func (t ToolFunc) Execute(ctx context.Context, args string) (string, error) {
	return t.Run(ctx, args)
}

// Sink 是执行环的落点：状态迁移（乐观锁语义）与流水。
type Sink interface {
	Transition(runID string, from []string, to string) bool
	Step(runID, kind, tool, text string, ok bool)
}

// Completer 是执行环对 LLM 的全部要求（接第 1 项 Gateway.Complete 的形状）。
type Completer func(ctx context.Context, req llm.Request) (llm.Result, error)

// Engine 执行环配置。
type Engine struct {
	Complete      Completer
	Tools         map[string]Tool
	Budget        int // 本次执行最多几次模型调用（BudgetForPlan 给）
	CallsUsed     func() int
	ToolUsed      func(tool string) int // 数 tool_call 流水（含本次口径由调用方保证）
	Preauthorized map[string]bool
	AuthMode      string // confirm_each|preauthorized|unattended（见 needsConfirm）
	ToolCapCheck  func(used int, tool string) string
	// ToolResultHook 工具执行后回调（产物登记用）；在 tool_result 流水之后调。
	ToolResultHook func(name, args, result string, ok bool)
}

// Outcome 是一次 Run 的结局。
type Outcome struct {
	Status      string // done | awaiting_confirm | waiting_browser | waiting_quota | failed
	Answer      string
	PendingTool string
	PendingArgs string
	PendingID   string
	WaitingOn   string
	Err         string
	Messages    []llm.Message
	Rounds      int
}

// needsConfirm 对位 TS 三档 + contract 机制闸：
// 非 risky（非 write 且非 costly）不停；contract 任何档都停；unattended 非 contract 不停；
// preauthorized 只豁免勾选的；其余（含 confirm_each 与未知档）都停。
func (e *Engine) needsConfirm(t Tool, name string) bool {
	if !t.IsWrite() && !t.IsCostly() {
		return false
	}
	if t.IsContract() {
		return true
	}
	if e.AuthMode == "unattended" {
		return false
	}
	if e.AuthMode == "preauthorized" && e.Preauthorized[name] {
		return false
	}
	return true
}

// modelContent 工具返回已是 {ok:...} 的模型 JSON 时原样回灌，否则包装 summary（对位 resultForModel）。
func modelContent(text string) string {
	var m map[string]any
	if err := json.Unmarshal([]byte(text), &m); err == nil {
		if _, ok := m["ok"]; ok {
			return text
		}
	}
	return mustJSON(map[string]any{"ok": true, "summary": text})
}

// Run 主循环：从 running 起跑（状态由调用方先置 running 并在结局时经 Sink 迁移）。
func (e *Engine) Run(ctx context.Context, runID string, sink Sink, messages []llm.Message) Outcome {
	toolCap := e.ToolCapCheck
	if toolCap == nil {
		toolCap = ToolCapReason
	}
	defs := make([]llm.ToolDef, 0, len(e.Tools))
	toolNames := make([]string, 0, len(e.Tools))
	for _, t := range e.Tools {
		defs = append(defs, t.Def())
		toolNames = append(toolNames, t.Def().Name)
	}
	calledAnyTool := false
	calledGap := false
	countNudges := func(prefix string) int {
		n := 0
		for _, m := range messages {
			if m.Role == "user" && strings.HasPrefix(m.Content, prefix) {
				n++
			}
		}
		return n
	}
	rounds := 0
	for round := 0; round < MaxRounds; round++ {
		if e.Budget > 0 && e.CallsUsed != nil && e.CallsUsed() >= e.Budget {
			sink.Transition(runID, []string{StatusRunning}, StatusWaitingQuota)
			return Outcome{Status: StatusWaitingQuota, Err: "本次执行的模型调用预算已用完", Messages: messages, Rounds: rounds}
		}
		res, err := e.Complete(ctx, llm.Request{Fn: "agent", RunID: runID, Messages: messages, Tools: defs, Temperature: 0.7})
		if err != nil {
			sink.Transition(runID, []string{StatusRunning}, StatusFailed)
			return Outcome{Status: StatusFailed, Err: err.Error(), Messages: messages, Rounds: rounds}
		}
		rounds++
		if len(res.ToolCalls) == 0 {
			answer := strings.TrimSpace(res.Text)
			// 纠偏闸（见 nudge.go）：写成正文的调用 → 让它重发；摊手未记缺口 → 打回一次；
			// 零工具调用的编造完成 → 打回到顶判 failed。调过工具的运行不走编造闸。
			if countNudges(ToolSyntaxNudgePrefix) < MaxToolSyntaxNudges && LooksLikeUnsentToolCall(answer, toolNames) {
				sink.Step(runID, "tool_result", "", "模型把工具调用写成了正文（没有按工具调用的格式发出来），已让它重发。", false)
				messages = append(messages,
					llm.Message{Role: "assistant", Content: answer},
					llm.Message{Role: "user", Content: ToolSyntaxNudgeText()})
				continue
			}
			if countNudges(GapNudgePrefix) < MaxGapNudges && LooksLikeGaveUp(answer, toolNames, calledGap) {
				sink.Step(runID, "tool_result", "", "模型说做不到，却没有先查工具、也没记下缺口，已打回一次让它记缺口。", false)
				messages = append(messages,
					llm.Message{Role: "assistant", Content: answer},
					llm.Message{Role: "user", Content: GapNudgeText(toolNames)})
				continue
			}
			if !calledAnyTool {
				if fab := LooksLikeFabricatedCompletion(answer, toolNames); fab != "" {
					if countNudges(FactNudgePrefix) < MaxFactNudges {
						sink.Step(runID, "tool_result", "", FabStepNote[fab], false)
						messages = append(messages,
							llm.Message{Role: "assistant", Content: answer},
							llm.Message{Role: "user", Content: FabNudgeText(fab, toolNames)})
						continue
					}
					messages = append(messages, llm.Message{Role: "assistant", Content: res.Text})
					sink.Transition(runID, []string{StatusRunning}, StatusFailed)
					return Outcome{Status: StatusFailed, Err: FabFailError[fab], Answer: res.Text, Messages: messages, Rounds: rounds}
				}
			}
			messages = append(messages, llm.Message{Role: "assistant", Content: res.Text})
			sink.Transition(runID, []string{StatusRunning}, StatusDone)
			return Outcome{Status: StatusDone, Answer: res.Text, Messages: messages, Rounds: rounds}
		}
		calledAnyTool = true
		for _, c := range res.ToolCalls {
			if c.Name == "report_capability_gap" {
				calledGap = true
			}
		}
		calls := res.ToolCalls
		if len(calls) > MaxCallsPerTurn {
			calls = calls[:MaxCallsPerTurn]
		}
		messages = append(messages, llm.Message{Role: "assistant", Content: res.Text, ToolCalls: calls})
		parked := false
		var out Outcome
		for _, call := range calls {
			tool, ok := e.Tools[call.Name]
			sink.Step(runID, "tool_call", call.Name, call.Arguments, ok)
			if !ok {
				messages = append(messages, llm.Message{Role: "tool", ToolCallID: call.ID,
					Content: `{"ok":false,"error":"未知工具"}`})
				continue
			}
			// 工具上限：used 含本次（tool_call 刚落流水）。
			used := 0
			if e.ToolUsed != nil {
				used = e.ToolUsed(call.Name)
			}
			if reason := toolCap(used, call.Name); reason != "" {
				messages = append(messages, llm.Message{Role: "tool", ToolCallID: call.ID,
					Content: mustJSON(map[string]any{"ok": false, "error": reason})})
				continue
			}
			if e.needsConfirm(tool, call.Name) {
				sink.Transition(runID, []string{StatusRunning}, StatusAwaitingConfirm)
				out = Outcome{Status: StatusAwaitingConfirm, PendingTool: call.Name, PendingArgs: call.Arguments, PendingID: call.ID, Messages: messages, Rounds: rounds}
				parked = true
				break
			}
			text, terr := tool.Execute(ctx, call.Arguments)
			if terr != nil {
				sink.Step(runID, "tool_result", call.Name, terr.Error(), false)
				messages = append(messages, llm.Message{Role: "tool", ToolCallID: call.ID,
					Content: mustJSON(map[string]any{"ok": false, "error": terr.Error()})})
				continue
			}
			sink.Step(runID, "tool_result", call.Name, text, true)
			if e.ToolResultHook != nil {
				e.ToolResultHook(call.Name, call.Arguments, text, true)
			}
			if w, ok := tool.(Waiter); ok && w.WaitToken() != "" {
				sink.Transition(runID, []string{StatusRunning}, StatusWaitingBrowser)
				out = Outcome{Status: StatusWaitingBrowser, WaitingOn: w.WaitToken(), PendingTool: call.Name, PendingArgs: call.Arguments, PendingID: call.ID, Messages: messages, Rounds: rounds}
				parked = true
				break
			}
			messages = append(messages, llm.Message{Role: "tool", ToolCallID: call.ID,
				Content: modelContent(text)})
		}
		if parked {
			return out
		}
	}
	sink.Transition(runID, []string{StatusRunning}, StatusFailed)
	return Outcome{Status: StatusFailed, Err: "轮次用完仍未完成", Messages: messages, Rounds: rounds}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// JoinAnswer 把多轮文本拼成最终答复（调试用）。
func JoinAnswer(parts []string) string { return strings.Join(parts, "") }
