package api

import (
	"context"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/agent"
	"iyunci.cn/beacon/internal/bot"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
)

// bot dispatch 真派活 fake 全链：身份解析注入 → DecideQueue 建行 → Kick 跑到 done
// → Tasks 按 botChatRef 圈定 → Stop/未绑定话术。真发送与 OA 绑定存储仍是闸门。
func TestBotDispatchFakeChain(t *testing.T) {
	_, mem := testApp(t)
	a := &App{Store: mem}
	ctx := context.Background()
	runner := &agent.Runner{
		Store: mem,
		Complete: func(context.Context, llm.Request) (llm.Result, error) {
			return llm.Result{Text: "报告：活干完了"}, nil
		},
		Tools: func(context.Context, store.AgentRunRecord) (map[string]agent.Tool, map[string]bool, error) {
			return map[string]agent.Tool{}, nil, nil
		},
	}
	botDispatchRunnerOverride = runner
	botDispatchResolveOverride = func(context.Context, string, string) *bot.DispatchMember {
		return &bot.DispatchMember{MemberID: "m-disp", TenantID: "t1", Role: "editor", TenantMatch: true, Active: true}
	}
	defer func() { botDispatchRunnerOverride = nil; botDispatchResolveOverride = nil }()

	d := botDispatcher{a: a, integ: &bot.Integration{Provider: "feishu"}}
	req := bot.DispatchRequest{
		WorkspaceID: "ws1",
		Key:         bot.ChatKey{WorkspaceID: "ws1", IntegrationID: "int1", ChatID: "oc1"},
		Text:        "写一条朋友圈", SenderID: "ou_1",
	}
	msg, err := d.Run(ctx, req)
	if err != nil || !strings.Contains(msg, "派好了") {
		t.Fatalf("Run: %q %v", msg, err)
	}
	runner.Settle()
	rows, _ := mem.ListAgentRuns(ctx, "ws1", 10)
	if len(rows) != 1 {
		t.Fatalf("应建 1 条 run: %d", len(rows))
	}
	run := rows[0]
	if run.Status != agent.StatusDone || run.Origin != "bot" || run.BotChatRef == nil || *run.BotChatRef != "feishu:int1:oc1" {
		t.Fatalf("run 落盘不对: %+v", run)
	}
	msg, _ = d.Tasks(ctx, req)
	if !strings.Contains(msg, "跑完了") {
		t.Fatalf("Tasks: %q", msg)
	}
	msg, _ = d.Stop(ctx, req)
	if !strings.Contains(msg, "没有正在跑") {
		t.Fatalf("Stop 终态后: %q", msg)
	}
	// 未绑定（生产默认路径）：如实回绑定话术，不建 run。
	botDispatchResolveOverride = func(context.Context, string, string) *bot.DispatchMember { return nil }
	msg, _ = d.Run(ctx, req)
	if !strings.Contains(msg, "绑定") {
		t.Fatalf("未绑定话术: %q", msg)
	}
	rows, _ = mem.ListAgentRuns(ctx, "ws1", 10)
	if len(rows) != 1 {
		t.Fatalf("未绑定不应建 run: %d", len(rows))
	}
}

// preset dispatch + schedules/run-now fake 全链（会话口）。
func TestPresetDispatchAndRunNow(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "editor")
	ctx := context.Background()
	agentCompleterOverride = func(context.Context, llm.Request) (llm.Result, error) {
		return llm.Result{Text: "预设活干完了"}, nil
	}
	agentRunSync = true
	defer func() { agentCompleterOverride = nil; agentRunSync = false }()

	ws := a.Store.(store.WorkflowsStore)
	presetID, err := ws.PresetCreate(ctx, store.PresetRec{
		ID: "preset1", TenantID: "t1", WorkspaceID: "ws1", Title: "日报", Goal: "写日报",
		AuthMode: "unattended", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = presetID
	rec := do(a, "POST", "/api/app/workflows/presets/dispatch", h, `{"id":"preset1"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"runId"`) {
		t.Fatalf("dispatch: %d %s", rec.Code, rec.Body.String())
	}
	// 定时 run-now（task 形）：countsAsToday 后同日不可再算今天。
	if _, err := ws.ScheduleCreate(ctx, store.ScheduleRec{
		ID: "sch1", WorkspaceID: "ws1", AccountID: "acc1", TargetKind: "task",
		TaskPresetID: &presetID, AtHour: 9, Enabled: true, CreatedBy: "m1",
	}); err != nil {
		t.Fatal(err)
	}
	// schedule 的预设派活会 Kick 后台跑；agentRunSync 只影响 v1 口，这里等结算。
	rec = do(a, "POST", "/api/app/workflows/schedules/run-now", h, `{"id":"sch1","countsAsToday":true}`)
	if rec.Code != 200 {
		t.Fatalf("run-now: %d %s", rec.Code, rec.Body.String())
	}
	sc, _ := ws.ScheduleGet(ctx, "ws1", "sch1")
	if sc == nil || sc.LastRunDay == nil || *sc.LastRunDay != beijingToday() {
		t.Fatalf("run-now 应写 lastRunDay: %+v", sc)
	}
	rec = do(a, "POST", "/api/app/workflows/schedules/run-now", h, `{"id":"sch1","countsAsToday":true}`)
	if !strings.Contains(rec.Body.String(), "今天已经跑过") {
		t.Fatalf("同日 countsAsToday 应拒: %d %s", rec.Code, rec.Body.String())
	}
	// 不存在的预设如实报错。
	rec = do(a, "POST", "/api/app/workflows/presets/dispatch", h, `{"id":"nope"}`)
	if !strings.Contains(rec.Body.String(), "不存在") {
		t.Fatalf("坏 preset: %d %s", rec.Code, rec.Body.String())
	}
}
