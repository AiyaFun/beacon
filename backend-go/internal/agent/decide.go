package agent

// 确认裁决与追问（对位 lib/agent/run.ts 的 decidePendingCall/appendUserNote）。
// 关键顺序与 TS 一致：先抢占 pending（置空者才有权执行）再同步执行那一次调用；
// 拒绝补 tool 回复并记 rejected 流水；执行出 WaitFor 则 park 回 waiting_browser。
// 追问只有发起人能加；终态追问同一运行续跑（rounds 清零、episode+1、预算再给一段）。

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
)

// PendingCall 等待确认的那次调用（pending JSON 的形状）。
type PendingCall struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ExecutedCall 确认后同步执行的结果（WaitFor 非空 = 挂起等外部）。
type ExecutedCall struct {
	Message string
	OK      bool
	WaitFor string
}

// PendingExecutor 执行被确认的那次调用（api 层以工具注册表适配）。
type PendingExecutor func(ctx context.Context, call PendingCall) ExecutedCall

func parsePending(raw *string) *PendingCall {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil
	}
	var c PendingCall
	if json.Unmarshal([]byte(*raw), &c) != nil || c.Name == "" {
		return nil
	}
	return &c
}

// DecidePendingCall 确认/拒绝裁决。executor 仅在 approve 时用。
func (r *Runner) DecidePendingCall(ctx context.Context, workspaceID, memberID, runID string, approve bool, exec PendingExecutor) error {
	rec, err := r.Store.GetAgentRun(ctx, workspaceID, runID)
	if err != nil || rec == nil {
		return fmt.Errorf("运行记录不存在")
	}
	if rec.Status != StatusAwaitingConfirm || rec.Pending == nil {
		return nil // 不在等确认：幂等回（与 TS return viewOf 一致的静默面）
	}
	if rec.MemberID != memberID {
		return fmt.Errorf("只有发起这次执行的人能确认或拒绝")
	}
	call := parsePending(rec.Pending)
	if call == nil {
		_, _ = r.Store.TransitionAgentRun(ctx, runID, []string{StatusAwaitingConfirm}, StatusRunning, store.AgentRunPatch{ClearPending: true})
		r.Kick(runID)
		return nil
	}
	// 先抢占再执行：置空 pending 的那个请求才有权执行，另一个当场退出（防双击双跑）。
	claimed, err := r.Store.ClaimPendingCall(ctx, runID)
	if err != nil || !claimed {
		return err
	}
	var messages []llm.Message
	if rec.Messages != "" {
		_ = json.Unmarshal([]byte(rec.Messages), &messages)
	}
	if !approve {
		messages = append(messages, llm.Message{Role: "tool", ToolCallID: call.ID,
			Content: `{"ok":false,"error":"用户拒绝了这次操作"}`})
		_ = r.Store.AppendAgentStep(ctx, store.AgentStepRecord{RunID: runID, Kind: "rejected", Tool: call.Name, Args: call.Arguments, Result: "用户拒绝执行", OK: false})
		capped := CapMessages(messages, nil)
		if ok, _ := r.Store.TransitionAgentRun(ctx, runID, []string{StatusAwaitingConfirm}, StatusRunning, store.AgentRunPatch{Messages: &capped}); ok {
			r.Kick(runID)
		}
		return nil
	}
	if exec == nil {
		return fmt.Errorf("确认执行面未接（executor 未组装）")
	}
	executed := exec(ctx, *call)
	_ = r.Store.AppendAgentStep(ctx, store.AgentStepRecord{RunID: runID, Kind: "tool_result", Tool: call.Name, Args: call.Arguments, Result: truncRunes(executed.Message, 4000), OK: executed.OK})
	if r.Artifacts != nil && executed.OK {
		r.Artifacts(ctx, *rec, *call, executed.Message)
	}
	if executed.WaitFor != "" {
		// park：pending 重新写上（叫醒靠它对回 toolCallId），tool 回复先不写进对话。
		b, _ := json.Marshal(call)
		pending := string(b)
		capped := CapMessages(messages, nil)
		_, _ = r.Store.TransitionAgentRun(ctx, runID, []string{StatusAwaitingConfirm}, StatusWaitingBrowser,
			store.AgentRunPatch{Pending: &pending, WaitingOn: &executed.WaitFor, Messages: &capped, ClearLease: true})
		return nil
	}
	messages = append(messages, llm.Message{Role: "tool", ToolCallID: call.ID, Content: executed.Message})
	capped := CapMessages(messages, nil)
	if ok, _ := r.Store.TransitionAgentRun(ctx, runID, []string{StatusAwaitingConfirm}, StatusRunning, store.AgentRunPatch{Messages: &capped}); ok {
		r.Kick(runID)
	}
	return nil
}

// AppendUserNote 追问：记一条未送达追问；终态则同运行续跑。
func (r *Runner) AppendUserNote(ctx context.Context, workspaceID, memberID, runID, text string, budgetExtra int) error {
	rec, err := r.Store.GetAgentRun(ctx, workspaceID, runID)
	if err != nil || rec == nil {
		return fmt.Errorf("运行记录不存在")
	}
	if rec.MemberID != memberID {
		return fmt.Errorf("只有发起这次执行的人能接着追问")
	}
	t := strings.TrimSpace(text)
	if t == "" {
		return fmt.Errorf("说点什么吧")
	}
	notes, ok := r.noteStore()
	if !ok {
		return fmt.Errorf("追问存储面未接")
	}
	if err := notes.AppendRunNote(ctx, runID, t); err != nil {
		return err
	}
	switch rec.Status {
	case StatusDone, StatusFailed, StatusCancelled:
		rounds := 0
		episode := rec.Episode + 1
		budget := rec.CallBudget + budgetExtra
		ok2, _ := r.Store.TransitionAgentRun(ctx, runID,
			[]string{StatusDone, StatusFailed, StatusCancelled}, StatusRunning,
			store.AgentRunPatch{Rounds: &rounds, Episode: &episode, CallBudget: &budget, ClearError: true, ClearLease: true, ClearPending: true})
		if ok2 {
			r.Kick(runID)
		}
	}
	return nil
}

func (r *Runner) noteStore() (store.AgentNoteStore, bool) {
	if ns, ok := r.Store.(store.AgentNoteStore); ok {
		return ns, true
	}
	return nil, false
}

// DrainNotes 排干未送达追问成 user 消息（执行器在轮次与停步前调用）。
func (r *Runner) DrainNotes(ctx context.Context, runID string) []llm.Message {
	notes, ok := r.noteStore()
	if !ok {
		return nil
	}
	rows, err := notes.DrainRunNotes(ctx, runID)
	if err != nil {
		return nil
	}
	out := []llm.Message{}
	for _, n := range rows {
		out = append(out, llm.Message{Role: "user", Content: "【用户刚补充了一句】" + n.Text})
	}
	return out
}
