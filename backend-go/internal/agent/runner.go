package agent

// 持久执行环：对位 run.ts 的 runAgentLoop + kick.ts + wake.ts 可迁面。
// 状态/流水/租约全走 store.AgentRunStore（PG/内存双实现）；叫醒只补 tool 回复再转 running，
// 真正续跑由 Kick 触发（进程内 goroutine；队列形态下由 jobs handler 调 RunNow）。

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"sync"
	"time"

	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
)

// ToolFactory 按运行记录组装本轮工具集（白名单/权限已在工厂内求交）。
type ToolFactory func(ctx context.Context, rec store.AgentRunRecord) (map[string]Tool, map[string]bool, error)

// Runner 是可持久恢复的执行环驱动。
type Runner struct {
	Store     store.AgentRunStore
	Complete  Completer
	Tools     ToolFactory
	CallsUsed func(ctx context.Context, runID string) int // nil=用本轮 completer 计数（LlmCallLog 接线后注入）
	Now       func() time.Time
	LeaseDur  time.Duration
	// SystemContext 上下文装载面（persona/memory/accounts/lessons 四块文本）；nil=用消息里已有的系统提示。
	SystemContext func(ctx context.Context, rec store.AgentRunRecord) (persona, memory, accounts, lessons string)
	// Artifacts 产物登记钩子（工具成功后回调；nil=不登记，见产物登记契约）。
	Artifacts func(ctx context.Context, rec store.AgentRunRecord, call PendingCall, result string)
	// Notify 终态通知钩子（done/failed 时回调；nil=不通知）。
	Notify func(ctx context.Context, rec store.AgentRunRecord, status string)

	mu       sync.Mutex
	inflight map[string]bool
	wg       sync.WaitGroup
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}
func (r *Runner) leaseDur() time.Duration {
	if r.LeaseDur > 0 {
		return r.LeaseDur
	}
	return time.Duration(LeaseMS) * time.Millisecond
}

// Kick 对位 kickAgentRun：立刻返回、后台跑；重复踢安全（租约兜底）。空 id 直接忽略。
func (r *Runner) Kick(runID string) {
	if runID == "" || r == nil {
		return
	}
	r.mu.Lock()
	if r.inflight == nil {
		r.inflight = map[string]bool{}
	}
	r.inflight[runID] = true
	r.wg.Add(1)
	r.mu.Unlock()
	go func() {
		defer func() {
			r.mu.Lock()
			delete(r.inflight, runID)
			r.mu.Unlock()
			r.wg.Done()
		}()
		_ = r.RunNow(context.Background(), runID) // 失败已落库为 failed；这里无调用方，不外抛
	}()
}

// Settle 对位 settleAgentKicks：等后台跑完（测试/优雅停机用，生产请求路径不调）。
func (r *Runner) Settle() {
	for i := 0; i < 50; i++ {
		r.mu.Lock()
		n := len(r.inflight)
		r.mu.Unlock()
		if n == 0 {
			return
		}
		r.wg.Wait()
	}
}

type storeSink struct {
	ctx   context.Context
	store store.AgentRunStore
}

func (s storeSink) Transition(runID string, from []string, to string) bool {
	patch := store.AgentRunPatch{}
	if to != StatusRunning {
		patch.ClearLease = true
	}
	ok, err := s.store.TransitionAgentRun(s.ctx, runID, from, to, patch)
	return err == nil && ok
}

func truncRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func (s storeSink) Step(runID, kind, tool, text string, ok bool) {
	step := store.AgentStepRecord{RunID: runID, Kind: kind, Tool: tool, OK: ok}
	if kind == "tool_call" {
		step.Args = text
	} else {
		step.Result = truncRunes(text, 4000)
	}
	_ = s.store.AppendAgentStep(s.ctx, step)
}

// RunNow 推进一步：抢租约→装工具→跑执行环→把结局字段落库。抢不到/状态不对安静返回 nil。
func (r *Runner) RunNow(ctx context.Context, runID string) error {
	if r.Store == nil || r.Complete == nil {
		return nil
	}
	rec, err := r.Store.GetAgentRunByID(ctx, runID)
	if err != nil || rec == nil || rec.Status != StatusRunning {
		return err
	}
	now := r.now()
	claimed, err := r.Store.ClaimAgentLease(ctx, runID, now, now.Add(r.leaseDur()))
	if err != nil || !claimed {
		return err
	}
	var messages []llm.Message
	if rec.Messages != "" {
		_ = json.Unmarshal([]byte(rec.Messages), &messages)
	}
	if len(messages) == 0 {
		_, _ = r.Store.TransitionAgentRun(ctx, runID, []string{StatusRunning}, StatusFailed, store.AgentRunPatch{Error: store.StrPtr("这次执行的对话记录为空，没法继续"), ClearLease: true})
		return nil
	}
	// 消费用户追问队列，确保 AppendUserNote 写入的追问能真正注入本轮对话上下文。
	if drained := r.DrainNotes(ctx, runID); len(drained) > 0 {
		messages = append(messages, drained...)
	}
	var tools map[string]Tool
	var pre map[string]bool
	if r.Tools != nil {
		tools, pre, err = r.Tools(ctx, *rec)
		if err != nil {
			_, _ = r.Store.TransitionAgentRun(ctx, runID, []string{StatusRunning}, StatusFailed, store.AgentRunPatch{Error: store.StrPtr(truncRunes(err.Error(), 300)), ClearLease: true})
			return nil
		}
	}
	if pre == nil && rec.PreauthorizedTools != "" {
		var list []string
		if json.Unmarshal([]byte(rec.PreauthorizedTools), &list) == nil {
			pre = map[string]bool{}
			for _, n := range list {
				pre[n] = true
			}
		}
	}
	calls := 0
	complete := func(c context.Context, req llm.Request) (llm.Result, error) {
		res, err := r.Complete(c, req)
		if err == nil {
			calls++
		}
		return res, err
	}
	callsUsed := func() int {
		if r.CallsUsed != nil {
			return r.CallsUsed(ctx, runID)
		}
		return calls
	}
	// 上下文装载：装载面在时按四块重建成系统提示（替换已有 system 或前置）。
	if r.SystemContext != nil {
		persona, memory, accounts, lessons := r.SystemContext(ctx, *rec)
		names := make([]string, 0, len(tools))
		for name := range tools {
			names = append(names, name)
		}
		sort.Strings(names)
		prompt := BuildSystemPrompt(persona, memory, names, rec.AuthMode, accounts, lessons)
		if len(messages) > 0 && messages[0].Role == "system" {
			messages[0].Content = prompt
		} else {
			messages = append([]llm.Message{{Role: "system", Content: prompt}}, messages...)
		}
	}
	sink := storeSink{ctx: ctx, store: r.Store}
	eng := &Engine{
		Complete: complete, Tools: tools, Budget: rec.CallBudget,
		CallsUsed: callsUsed,
		ToolUsed: func(tool string) int {
			n, _ := r.Store.CountAgentSteps(ctx, runID, "tool_call", tool)
			return n
		},
		Preauthorized: pre, AuthMode: rec.AuthMode,
		ToolResultHook: func(name, args, result string, ok bool) {
			if ok && r.Artifacts != nil {
				r.Artifacts(ctx, *rec, PendingCall{Name: name, Arguments: args}, result)
			}
		},
	}
	out := eng.Run(ctx, runID, sink, messages)
	// 结局字段落库（status 已由 sink 迁移，这里按现状态 patch 其余字段）。
	patch := store.AgentRunPatch{ClearLease: true}
	if len(out.Messages) > 0 {
		m := CapMessages(out.Messages, nil)
		patch.Messages = &m
	}
	if out.Rounds > 0 {
		rounds := rec.Rounds + out.Rounds
		patch.Rounds = &rounds
	}
	switch out.Status {
	case StatusDone:
		patch.Answer = store.StrPtr(out.Answer)
		_ = sinkStepAnswer(ctx, r.Store, runID, out.Answer, true)
	case StatusFailed:
		if out.Err != "" {
			patch.Error = store.StrPtr(out.Err)
		}
		if out.Answer != "" {
			patch.Answer = store.StrPtr(out.Answer)
		}
	case StatusAwaitingConfirm:
		call := map[string]any{"id": out.PendingID, "name": out.PendingTool, "arguments": out.PendingArgs}
		b, _ := json.Marshal(call)
		s := string(b)
		patch.Pending = &s
	case StatusWaitingBrowser:
		call := map[string]any{"id": out.PendingID, "name": out.PendingTool, "arguments": out.PendingArgs}
		b, _ := json.Marshal(call)
		s := string(b)
		patch.Pending = &s
		patch.WaitingOn = store.StrPtr(out.WaitingOn)
	case StatusWaitingQuota:
		if out.Err != "" {
			patch.Error = store.StrPtr(out.Err)
		}
	}
	_, _ = r.Store.PatchAgentRun(ctx, runID, out.Status, patch)
	if r.Notify != nil && (out.Status == StatusDone || out.Status == StatusFailed) {
		r.Notify(ctx, *rec, out.Status)
	}
	return nil
}

func sinkStepAnswer(ctx context.Context, st store.AgentRunStore, runID, answer string, ok bool) error {
	return st.AppendAgentStep(ctx, store.AgentStepRecord{RunID: runID, Kind: "answer", Result: truncRunes(answer, 4000), OK: ok})
}

// ResumeIfQuotaReset 对位 resumeIfQuotaReset：到点才翻回 running 并踢一脚（乐观锁防双踢）。
func (r *Runner) ResumeIfQuotaReset(ctx context.Context, runID string, quotaResumeAt *time.Time) bool {
	if quotaResumeAt != nil && quotaResumeAt.After(r.now()) {
		return false
	}
	ok, err := r.Store.TransitionAgentRun(ctx, runID, []string{StatusWaitingQuota}, StatusRunning, store.AgentRunPatch{ClearQuotaResumeAt: true, ClearError: true})
	if err != nil || !ok {
		return false
	}
	r.Kick(runID)
	return true
}

// CancelRun 对位 cancelAgentRun 的落库面：活着的状态都可终止，并连带终止其子运行（只一层）。
func (r *Runner) CancelRun(ctx context.Context, workspaceID, runID string) (*store.AgentRunRecord, error) {
	rec, err := r.Store.GetAgentRun(ctx, workspaceID, runID)
	if err != nil || rec == nil {
		return nil, err
	}
	stopped, err := r.Store.TransitionAgentRun(ctx, runID, LiveStatuses, StatusCancelled, store.AgentRunPatch{ClearPending: true, ClearWaitingOn: true, ClearLease: true, ClearQuotaResumeAt: true})
	if err != nil {
		return nil, err
	}
	if stopped {
		children, _ := r.Store.ListAgentRuns(ctx, workspaceID, 200)
		for _, c := range children {
			if c.ParentRunID != nil && *c.ParentRunID == runID && IsLive(c.Status) {
				_, _ = r.Store.TransitionAgentRun(ctx, c.ID, LiveStatuses, StatusCancelled, store.AgentRunPatch{ClearPending: true, ClearWaitingOn: true, ClearLease: true, ClearQuotaResumeAt: true, Error: store.StrPtr("发起它的那次任务被终止了")})
			}
		}
	}
	return r.Store.GetAgentRun(ctx, workspaceID, runID)
}

// ── 叫醒（wake.ts 可迁面）────────────────────────────────────────────────

// WaitTTL 挂起到期（对位 WAIT_TTL_MS：24h）。
const WaitTTL = 24 * time.Hour

// 等待令牌拼法（唯一出处）。
func BrowserWaitToken(id string) string  { return "browser:" + id }
func WorkflowWaitToken(id string) string { return "workflow:" + id }
func RunWaitToken(id string) string      { return "run:" + id }

// WaitOutcome 叫醒结果（给模型看的一句话结论 + 可选结构化数据）。
type WaitOutcome struct {
	OK      bool
	Summary string
	Data    any
}

// WakeContent 对位 wake 的 tool 回复拼装（成功 6000 / 失败 2000 截断由 resultForModel 口径）。
func WakeContent(o WaitOutcome) string {
	if o.OK {
		b, _ := json.Marshal(map[string]any{"ok": true, "summary": o.Summary, "data": o.Data})
		return truncRunes(string(b), 6000)
	}
	b, _ := json.Marshal(map[string]any{"ok": false, "error": o.Summary})
	return truncRunes(string(b), 2000)
}

// WakeRunsWaitingOn 叫醒所有在等 token 的运行：补 tool 回复→乐观锁转 running→写流水→踢。
// 返回真正叫醒的条数；单条失败不连坐其它。
func (r *Runner) WakeRunsWaitingOn(ctx context.Context, token string, outcome WaitOutcome) (int, error) {
	runs, err := r.Store.ListAgentRunsWaitingOn(ctx, token)
	if err != nil {
		return 0, err
	}
	content := WakeContent(outcome)
	woken := 0
	for _, run := range runs {
		var messages []llm.Message
		if run.Messages != "" {
			_ = json.Unmarshal([]byte(run.Messages), &messages)
		}
		toolName := ""
		if run.Pending != nil && *run.Pending != "" {
			var call struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			}
			if json.Unmarshal([]byte(*run.Pending), &call) == nil && call.ID != "" {
				toolName = call.Name
				messages = append(messages, llm.Message{Role: "tool", ToolCallID: call.ID, Content: content})
			}
		}
		if toolName == "" && (run.Pending == nil || *run.Pending == "") {
			messages = append(messages, llm.Message{Role: "user", Content: "【系统】你之前等的那件事有结果了：" + outcome.Summary})
		}
		capped := CapMessages(messages, nil)
		ok, err := r.Store.TransitionAgentRun(ctx, run.ID, []string{StatusWaitingBrowser}, StatusRunning, store.AgentRunPatch{ClearPending: true, ClearWaitingOn: true, Messages: &capped})
		if err != nil || !ok {
			continue
		}
		_ = r.Store.AppendAgentStep(ctx, store.AgentStepRecord{RunID: run.ID, Kind: "tool_result", Tool: toolName, Args: "{}", Result: truncRunes(content, 4000), OK: outcome.OK})
		woken++
		r.Kick(run.ID)
	}
	return woken, nil
}

// SettleChildRun 等子运行的自愈分派（run: 令牌）：子运行到终态则叫醒父运行；超时按 WAIT_TTL 收尾。
func (r *Runner) SettleChildRun(ctx context.Context, token string, waitingSince *time.Time) bool {
	if !strings.HasPrefix(token, "run:") {
		return false
	}
	childID := strings.TrimPrefix(token, "run:")
	child, err := r.Store.GetAgentRunByID(ctx, childID)
	if err != nil {
		return false
	}
	if child == nil {
		n, _ := r.WakeRunsWaitingOn(ctx, token, WaitOutcome{OK: false, Summary: "那次子任务的记录已经不在了，没能拿到结果"})
		return n > 0
	}
	switch child.Status {
	case StatusDone:
		ans := ""
		if child.Answer != nil {
			ans = *child.Answer
		}
		if ans == "" {
			ans = "子任务已经跑完了"
		}
		n, _ := r.WakeRunsWaitingOn(ctx, token, WaitOutcome{OK: true, Summary: ans})
		return n > 0
	case StatusFailed, StatusCancelled:
		summary := "子任务没跑成"
		if child.Error != nil && *child.Error != "" {
			summary = *child.Error
		} else if child.Status == StatusCancelled {
			summary = "子任务被用户终止了"
		}
		n, _ := r.WakeRunsWaitingOn(ctx, token, WaitOutcome{OK: false, Summary: summary})
		return n > 0
	}
	if waitingSince != nil && r.now().Sub(*waitingSince) >= WaitTTL {
		n, _ := r.WakeRunsWaitingOn(ctx, token, WaitOutcome{OK: false, Summary: "那次子任务跑了太久也没有结果，先不等了"})
		return n > 0
	}
	return false
}
