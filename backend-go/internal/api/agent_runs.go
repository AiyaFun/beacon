package api

// POST /api/v1/runs 打通到执行环（fake Completer 级别）：建 AgentRun 落库 → Kick 后台跑 →
// GET 读真实 steps。无可用模型渠道时仍 501（绝不假装开始）。对外 API 强制 confirm_each
// （resolveAuth 的 api 覆写：不让模型 A 起草、模型 B 代签）。
// 未迁标注：persona/memory 上下文注入（loadContext）、工具语法纠偏与编造完成闸（run.ts 的
// nudge 系列）、通知与产物登记——见方案文档清单。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"

	"iyunci.cn/beacon/internal/agent"
	"iyunci.cn/beacon/internal/agenttools"
	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/skillrun"
	"iyunci.cn/beacon/internal/store"
	"iyunci.cn/beacon/internal/studio"
)

// agentCompleterOverride 供契约测试注入 fake Completer；生产恒 nil → 走真实网关组装。
var agentCompleterOverride agent.Completer

// agentRunSync 供契约测试同步跑完；生产恒 false（Kick 后台跑，调用方轮询 GET）。
var agentRunSync bool

func newRunID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "c" + hex.EncodeToString(b)
}

func (a *App) agentRunStore(w http.ResponseWriter) (store.AgentRunStore, bool) {
	rs, ok := a.Store.(store.AgentRunStore)
	if !ok {
		notMigrated(w, "agent run store")
		return nil, false
	}
	return rs, true
}

// agentCompleterFor 组装执行环的模型面：override 优先；否则经网关真上游层（无渠道 ready=false）。
func (a *App) agentCompleterFor(ctx context.Context, p *store.APIPrincipal) (agent.Completer, bool) {
	if agentCompleterOverride != nil {
		return agentCompleterOverride, true
	}
	sess := &store.Session{MemberID: p.MemberID, TenantID: p.TenantID, WorkspaceID: p.WorkspaceID, AccountID: p.AccountID, Role: p.Role}
	gw, res, ok := a.gatewayParts(ctx, sess)
	if !ok {
		return nil, false
	}
	tenant := p.TenantID
	return func(c context.Context, req llm.Request) (llm.Result, error) {
		return gw.Complete(c, tenant, res, req, "agent")
	}, true
}

// agentRunnerFor 组装持久 Runner（工具注册表接同一 store；子运行经 ChildRunner 起）。
func (a *App) agentRunnerFor(ctx context.Context, p *store.APIPrincipal, complete agent.Completer) *agent.Runner {
	rs := a.Store.(store.AgentRunStore)
	data, _ := a.Store.(store.AgentData)
	wf, _ := a.Store.(store.WorkflowsStore)
	runner := &agent.Runner{Store: rs, Complete: complete}
	runner.SystemContext = a.agentSystemContext(p)
	if artStore, ok := a.Store.(store.AgentArtifactStore); ok {
		runner.Artifacts = agent.ArtifactHook(artStore)
	}
	if notifyStore, ok := a.Store.(store.NotifyStore); ok {
		runner.Notify = func(c context.Context, rec store.AgentRunRecord, status string) {
			title := "AI 执行完成了"
			body := rec.Goal
			if status == agent.StatusFailed {
				title = "AI 执行没跑成"
			}
			ref := rec.ID + ":" + itoa(rec.Episode)
			link := "/runs"
			_ = notifyStore.CreateNotification(c, store.NotificationRow{
				WorkspaceID: rec.WorkspaceID, MemberID: &rec.MemberID,
				Kind: "agent_run", RefID: &ref, Title: title, Body: body, Link: &link,
			}, true)
		}
	}
	if tick, ok := a.Store.(store.ScheduleTickStore); ok {
		// 定时派出的运行终态回写那条定时（连败自停闸的记账咽喉，对位 reportScheduleOutcome）。
		prev := runner.Notify
		runner.Notify = func(c context.Context, rec store.AgentRunRecord, status string) {
			if prev != nil {
				prev(c, rec, status)
			}
			if rec.ScheduledAgentID != nil && *rec.ScheduledAgentID != "" {
				errText := ""
				if rec.Error != nil {
					errText = *rec.Error
				}
				_, _ = tick.MarkScheduleOutcome(c, *rec.ScheduledAgentID, status == agent.StatusDone, errText, 3)
			}
		}
	}
	if ls, ok := a.Store.(store.LlmLogStore); ok {
		// callsUsed 按 runId 数账本非 mock 行（对位 TS callsUsed 的 LlmCallLog 口径）。
		runner.CallsUsed = func(c context.Context, runID string) int {
			n, err := ls.CountRunLlmCalls(c, runID)
			if err != nil {
				return 0
			}
			return n
		}
	}
	backend := a.agentBackendFor(p, runner, data, rs, wf)
	registry := agenttools.BuildRegistry(backend)
	runner.Tools = func(c context.Context, rec store.AgentRunRecord) (map[string]agent.Tool, map[string]bool, error) {
		var allow []string
		if rec.ToolAllowlist != "" {
			_ = json.Unmarshal([]byte(rec.ToolAllowlist), &allow)
		}
		tc := agenttools.Context{
			TenantID: p.TenantID, WorkspaceID: rec.WorkspaceID, AccountID: rec.AccountID, MemberID: rec.MemberID,
			Role: p.Role, RunID: rec.ID,
		}
		if rec.ParentRunID != nil {
			tc.ParentRunID = *rec.ParentRunID
		}
		if rec.AgentTemplateID != nil && *rec.AgentTemplateID != "" && wf != nil {
			if tpl, err := wf.GetTemplate(c, *rec.AgentTemplateID); err == nil && tpl != nil && tpl.Slug != "" {
				tc.BotSlug = tpl.Slug
			}
		}
		return registry.ToolsFor(tc, allow), nil, nil
	}
	return runner
}

// agentBackendFor 组装工具 Backend（server 与 worker 共用一份口径，避免两处组装漂移）。
func (a *App) agentBackendFor(p *store.APIPrincipal, runner *agent.Runner, data store.AgentData, rs store.AgentRunStore, wf store.WorkflowsStore) agenttools.Backend {
	backend := agenttools.Backend{Data: data, Runs: rs, Workflows: wf, SchedulerEnabled: true}
	if ops, ok3 := a.Store.(store.OpSessionStore); ok3 {
		backend.OpSessions = ops
	}
	if jc, ok4 := a.Store.(store.JobChannels); ok4 {
		backend.HasCollector = jc.HasCollector
	}
	// 批3 通道组装：LLM（有渠道才通）、指标数据源（发布回流）、本机沙箱（默认关闭，env 显式开）。
	if upstream, ready := a.llmGatewayFor(context.Background(), &store.Session{TenantID: p.TenantID, WorkspaceID: p.WorkspaceID, AccountID: p.AccountID, Role: p.Role}); ready {
		backend.LLMComplete = func(c context.Context, _ agenttools.Context, system, user string) (string, error) {
			return upstream.Complete(c, llm.Request{Fn: "generation", Temperature: 0.6, Messages: []llm.Message{{Role: "system", Content: system}, {Role: "user", Content: user}}})
		}
	}
	if ws, ok2 := a.Store.(store.WebAppStore); ok2 {
		backend.Metrics = func(c context.Context, tc agenttools.Context) ([]agenttools.PublishMetric, error) {
			recs, err := ws.DataListRecords(c, tc.AccountID)
			if err != nil {
				return nil, err
			}
			out := []agenttools.PublishMetric{}
			for _, rec := range recs {
				m := agenttools.PublishMetric{ID: rec.ID, Platform: rec.Platform, PublishedHour: -1}
				if rec.Title != nil {
					m.Title = *rec.Title
				}
				var mm map[string]any
				_ = json.Unmarshal([]byte(rec.Metrics), &mm)
				m.Views = metricInt(mm, "views")
				m.Likes = metricInt(mm, "likes")
				m.Comments = metricInt(mm, "comments")
				out = append(out, m)
			}
			return out, nil
		}
	}
	if skRunner, okSkill := a.skillRunnerFor(context.Background(), &store.Session{TenantID: p.TenantID, WorkspaceID: p.WorkspaceID, AccountID: p.AccountID, Role: p.Role}); okSkill {
		backend.SkillRunner = func(c context.Context, tc agenttools.Context, skillID, draftID string) (agenttools.Result, error) {
			content, title := "", ""
			if ss, ok := a.Store.(store.StudioStore); ok && draftID != "" {
				if d, _ := ss.DraftByAccount(c, tc.AccountID, draftID); d != nil {
					title = d.Title
				}
				if _, txt, found, _ := ss.LastVersion(c, draftID); found {
					content = txt
				}
			}
			res := skRunner.Run(c, skillrun.Request{TenantID: tc.TenantID, SkillID: skillID, Content: content, Title: title})
			if !res.OK {
				return agenttools.Result{OK: false, Error: res.Error, Summary: res.Error}, nil
			}
			if ss, ok := a.Store.(store.StudioStore); ok && draftID != "" && strings.TrimSpace(res.Output) != "" {
				lastSeq, _, hasLast, _ := ss.LastVersion(c, draftID)
				_ = ss.VersionCreate(c, draftID, studio.NextSeq(lastSeq, hasLast), "ai", res.Output, "AI 助手技能「"+res.SkillName+"」改写")
			}
			return agenttools.Result{OK: true, Data: map[string]any{"skillName": res.SkillName, "outputKind": res.OutputKind}, Summary: "已跑完技能「" + res.SkillName + "」：" + truncRunes(res.Output, 240)}, nil
		}
	}
	a.assembleAgentChannels(&backend, p)
	backend.Local = agenttools.LocalFromEnv()
	backend.Local.Audit = func(event string, fields map[string]any) {
		if a.Log != nil {
			a.Log.Info("local_exec", "event", event, "fields", fields)
		}
	}
	backend.ChildRunner = func(c context.Context, tc agenttools.Context, tpl store.AgentTemplateRow, goal, draftID string) (agenttools.Result, error) {
		return a.startChildRun(c, p, runner, tc, tpl, goal)
	}
	return backend
}

// startChildRun 对位 startChildRun 的可迁面：起一条子运行并同步跑到终态，再把结局回给父工具。
func (a *App) startChildRun(ctx context.Context, p *store.APIPrincipal, runner *agent.Runner, tc agenttools.Context, tpl store.AgentTemplateRow, goal string) (agenttools.Result, error) {
	rs := a.Store.(store.AgentRunStore)
	childID := newRunID()
	cfgStr := tpl.AgentConfig
	sysPrompt, allowlistJSON, callBudget, _ := parseTemplateAgentConfig(&cfgStr, tpl.Name, tpl.Persona)
	msgs, _ := json.Marshal([]llm.Message{
		{Role: "system", Content: sysPrompt},
		{Role: "user", Content: goal},
	})
	rec := store.AgentRunRecord{
		ID: childID, WorkspaceID: tc.WorkspaceID, AccountID: tc.AccountID, MemberID: tc.MemberID,
		Goal: goal, Status: agent.StatusRunning, Messages: string(msgs), AuthMode: "unattended",
		PreauthorizedTools: "[]", CallBudget: callBudget, Origin: "workflow",
		AgentTemplateID: &tpl.ID, ToolAllowlist: allowlistJSON, ParentRunID: &tc.RunID,
	}
	if err := rs.CreateAgentRun(ctx, rec); err != nil {
		return agenttools.Result{OK: false, Error: err.Error(), Summary: "智能体没跑起来"}, nil
	}
	_ = runner.RunNow(ctx, childID)
	child, err := rs.GetAgentRun(ctx, tc.WorkspaceID, childID)
	if err != nil || child == nil {
		return agenttools.Result{OK: false, Error: "子运行记录读不到", Summary: "智能体没跑起来"}, nil
	}
	switch child.Status {
	case agent.StatusDone:
		ans := ""
		if child.Answer != nil {
			ans = *child.Answer
		}
		return agenttools.Result{OK: true, Data: map[string]any{"runId": childID}, Summary: ans}, nil
	case agent.StatusAwaitingConfirm:
		return agenttools.Result{OK: true, Data: map[string]any{"runId": childID}, Summary: "子任务停在等确认那一步，要用户在网页上点一下才会继续"}, nil
	default:
		errText := child.Status
		if child.Error != nil && *child.Error != "" {
			errText = *child.Error
		}
		return agenttools.Result{OK: false, Error: errText, Summary: "智能体没跑起来"}, nil
	}
}

func (a *App) v1RunsCreate(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	p, ok := a.requireBearer(w, r)
	if !ok {
		return
	}
	var body struct {
		Goal string `json:"goal"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	goal := strings.TrimSpace(body.Goal)
	if goal == "" {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "要说清楚让它做什么（goal）"})
		return
	}
	if len([]rune(goal)) > 2000 {
		goal = string([]rune(goal)[:2000])
	}
	rs, ok := a.agentRunStore(w)
	if !ok {
		return
	}
	complete, ready := a.agentCompleterFor(r.Context(), p)
	if !ready {
		notMigrated(w, "POST /api/v1/runs（无可用模型渠道）")
		return
	}
	// 队列准入（纯判定）：排满当场拒。
	running, _ := rs.CountAgentRunsByStatus(r.Context(), p.WorkspaceID, agent.StatusRunning)
	queued, _ := rs.CountAgentRunsByStatus(r.Context(), p.WorkspaceID, agent.StatusQueued)
	decision, derr := agent.DecideQueue(running, queued)
	if derr != nil {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": derr.Error()})
		return
	}
	registry := agenttools.BuildRegistry(agenttools.Backend{Data: mustAgentData(a), Runs: rs})
	tc := agenttools.Context{TenantID: p.TenantID, WorkspaceID: p.WorkspaceID, AccountID: p.AccountID, MemberID: p.MemberID, Role: p.Role}
	if len(registry.ToolsFor(tc, nil)) == 0 {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "你的角色没有任何可执行的权限，AI 助手无法代你操作系统"})
		return
	}
	msgs, _ := json.Marshal([]llm.Message{
		{Role: "system", Content: "你是烽火台的 AI 助手。用工具把用户交代的事做完；做不到就如实说，不要编造执行结果。写操作会先停下来等用户在网页上确认。"},
		{Role: "user", Content: goal},
	})
	runID := newRunID()
	rec := store.AgentRunRecord{
		ID: runID, WorkspaceID: p.WorkspaceID, AccountID: p.AccountID, MemberID: p.MemberID,
		Goal: goal, Status: decision.Status, Messages: string(msgs),
		// 对外 API 强制 confirm_each（resolveAuth 的 api 覆写，不随调用方参数变）。
		AuthMode: "confirm_each", PreauthorizedTools: "[]",
		CallBudget: agent.BudgetForPlan(""), Origin: "api", ToolAllowlist: "[]",
	}
	if err := rs.CreateAgentRun(r.Context(), rec); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if decision.Status == agent.StatusRunning {
		runner := a.agentRunnerFor(r.Context(), p, complete)
		if agentRunSync {
			_ = runner.RunNow(r.Context(), runID)
			if after, _ := rs.GetAgentRun(r.Context(), p.WorkspaceID, runID); after != nil {
				httpx.JSON(w, 200, map[string]any{"ok": true, "runId": runID, "status": after.Status})
				return
			}
		} else {
			runner.Kick(runID)
		}
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "runId": runID, "status": decision.Status})
}

func mustAgentData(a *App) store.AgentData {
	d, _ := a.Store.(store.AgentData)
	return d
}

// v1RunGetReal 优先读 AgentRunStore 的真实 steps；没有记录时回退旧只读面。
func (a *App) v1RunGetReal(w http.ResponseWriter, r *http.Request, params map[string]string) {
	p, ok := a.requireBearer(w, r)
	if !ok {
		return
	}
	if rs, ok2 := a.Store.(store.AgentRunStore); ok2 {
		rec, err := rs.GetAgentRun(r.Context(), p.WorkspaceID, params["id"])
		if err == nil && rec != nil {
			steps, _ := rs.ListAgentSteps(r.Context(), rec.ID)
			outSteps := []map[string]any{}
			for _, s := range steps {
				outSteps = append(outSteps, map[string]any{"seq": s.Seq, "kind": s.Kind, "tool": s.Tool, "ok": s.OK, "result": s.Result})
			}
			resp := map[string]any{"ok": true, "runId": rec.ID, "status": rec.Status, "answer": rec.Answer, "error": rec.Error, "steps": outSteps}
			if rec.Status == agent.StatusAwaitingConfirm && rec.Pending != nil {
				var call struct {
					Name string `json:"name"`
					Args string `json:"arguments"`
				}
				_ = json.Unmarshal([]byte(*rec.Pending), &call)
				resp["needsConfirm"] = map[string]any{"tool": call.Name, "args": call.Args, "hint": "这一步要人确认，你（调用方）确认不了。请让用户打开 /assistant?run=" + rec.ID + " 点一下。"}
			}
			if rec.Status == agent.StatusWaitingBrowser {
				resp["waitingFor"] = agent.WaitingText(rec.Status, rec.QuotaResumeAt, 0, strVal(rec.WaitingOn))
			}
			httpx.JSON(w, 200, resp)
			return
		}
	}
	a.v1RunGet(w, r, params)
}

// v1RunDeleteReal 优先走 AgentRunStore 的终止（含连带子运行）；否则回退旧面。
func (a *App) v1RunDeleteReal(w http.ResponseWriter, r *http.Request, params map[string]string) {
	p, ok := a.requireBearer(w, r)
	if !ok {
		return
	}
	if rs, ok2 := a.Store.(store.AgentRunStore); ok2 {
		rec, err := rs.GetAgentRun(r.Context(), p.WorkspaceID, params["id"])
		if err == nil && rec != nil {
			runner := &agent.Runner{Store: rs}
			after, err := runner.CancelRun(r.Context(), p.WorkspaceID, params["id"])
			if err != nil || after == nil {
				httpx.JSON(w, 404, map[string]any{"ok": false, "error": "运行不存在"})
				return
			}
			httpx.JSON(w, 200, map[string]any{"ok": true, "runId": after.ID, "status": after.Status})
			return
		}
	}
	a.v1RunDelete(w, r, params)
}

func strVal(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func metricInt(m map[string]any, key string) int64 {
	if m == nil {
		return 0
	}
	if f, ok := m[key].(float64); ok {
		return int64(f)
	}
	return 0
}
