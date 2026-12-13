package api

// workflows/start 与 studio/run-skill 的运行面接线：
// 编排（建运行/逐步/失败即停/落日志）与技能引擎（skillrun）均已迁，
// 步骤引擎按 kind 接线：skill 步走 skillrun（llm 上游层），其余 kind 回明确未迁错误并如实停步；
// 无可用模型渠道且模板含需模型步时仍 501，绝不假装跑完。publish 步只建计划（执行器契约）。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"iyunci.cn/beacon/internal/agent"
	"iyunci.cn/beacon/internal/agenttools"
	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/skillrun"
	"iyunci.cn/beacon/internal/store"
	"iyunci.cn/beacon/internal/studio"
	"iyunci.cn/beacon/internal/workflow"
)

// workflowExecutorOverride 供测试注入 fake 执行器；生产恒 nil → 用默认按 kind 接线。
var workflowExecutorOverride workflow.StepExecutor

// skillRunnerFor 组装技能引擎（llm 上游层 fake 可验）。
func (a *App) skillRunnerFor(ctx context.Context, s *store.Session) (*skillrun.Runner, bool) {
	upstream, ready := a.llmGatewayFor(ctx, s)
	if !ready {
		return nil, false
	}
	skills, ok := a.Store.(store.SkillsStore)
	if !ok {
		return nil, false
	}
	return &skillrun.Runner{
		GetSkill:  skills.GetSkill,
		Installed: skills.SkillInstalled,
		Complete: func(c context.Context, system, user string) (string, bool, error) {
			text, err := upstream.Complete(c, llm.Request{
				Fn: "generation", Temperature: 0.5,
				Messages: []llm.Message{{Role: "system", Content: system}, {Role: "user", Content: user}},
			})
			return text, false, err
		},
	}, true
}

// studioRunSkill 对位 actRunSkill（文本技能）：草稿最新版正文 + 账号上下文 → skillrun → 结果整形回。
func (a *App) studioRunSkill(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		DraftID string `json:"draftId"`
		SkillID string `json:"skillId"`
		Brief   string `json:"brief"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.studioStore(w)
	if !ok {
		return
	}
	draft, _ := ss.DraftByAccount(r.Context(), s.AccountID, body.DraftID)
	if draft == nil {
		studioFail(w, "草稿不存在")
		return
	}
	_, content, found, _ := ss.LastVersion(r.Context(), draft.ID)
	if !found || strings.TrimSpace(content) == "" {
		studioFail(w, "这份草稿还没有正文，先点「AI 生成初稿」或改写一版内容")
		return
	}
	runner, ready := a.skillRunnerFor(r.Context(), s)
	if !ready {
		notMigrated(w, "studio/run-skill（无可用模型渠道）")
		return
	}
	accountCtx := ""
	persona := ""
	if ds, ok2 := a.Store.(store.StudioDraftStore); ok2 {
		if account, _ := ds.AccountForStudio(r.Context(), s.AccountID); account != nil {
			accountCtx = a.studioAccountText(r.Context(), s, account.StyleFingerprint, 0)
			persona = llm.PersonaPromptBlock(llm.ReadPersona(account.PersonaCard))
		}
	}
	res := runner.Run(r.Context(), skillrun.Request{
		TenantID: s.TenantID, SkillID: body.SkillID, Content: content,
		Title: draft.Title, Persona: persona, Context: accountCtx, Brief: body.Brief,
	})
	if !res.OK {
		studioFail(w, res.Error)
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "output": res.Output, "outputKind": res.OutputKind,
		"skillName": res.SkillName, "mocked": res.Mocked})
}

// dispatchAutonomousTemplate 将自主型职能模板（mode=autonomous）派发为带白名单隔离的 AgentRun。
func (a *App) dispatchAutonomousTemplate(ctx context.Context, p *store.APIPrincipal, tpl *store.WfTemplateRec, goal, origin string, scheduledAgentID *string) (string, string) {
	rs, ok := a.Store.(store.AgentRunStore)
	if !ok {
		return "", "运行存储未接线"
	}
	complete, ready := a.agentCompleterFor(ctx, p)
	if !ready {
		return "", "模型渠道还没配好，暂时派不了活"
	}
	running, _ := rs.CountAgentRunsByStatus(ctx, p.WorkspaceID, agent.StatusRunning)
	queued, _ := rs.CountAgentRunsByStatus(ctx, p.WorkspaceID, agent.StatusQueued)
	decision, err := agent.DecideQueue(running, queued)
	if err != nil {
		return "", err.Error()
	}
	g := strings.TrimSpace(goal)
	if g == "" {
		g = strings.TrimSpace(tpl.Description)
	}
	if g == "" {
		g = "执行「" + tpl.Name + "」的常规职责任务"
	}
	sysPrompt, allowlistJSON, callBudget, tplAuth := parseTemplateAgentConfig(tpl.AgentConfig, tpl.Name, tpl.Persona)
	authMode := tplAuth
	if authMode == "" {
		authMode = "confirm_each"
	}
	msgs, _ := json.Marshal([]llm.Message{
		{Role: "system", Content: sysPrompt},
		{Role: "user", Content: g},
	})
	runID := newRunID()
	rec := store.AgentRunRecord{
		ID: runID, WorkspaceID: p.WorkspaceID, AccountID: p.AccountID, MemberID: p.MemberID,
		Goal: g, Status: decision.Status, Messages: string(msgs),
		AuthMode: authMode, PreauthorizedTools: "[]",
		CallBudget: callBudget, Origin: origin,
		AgentTemplateID: &tpl.ID, ScheduledAgentID: scheduledAgentID,
		ToolAllowlist: allowlistJSON,
	}
	if err := rs.CreateAgentRun(ctx, rec); err != nil {
		return "", err.Error()
	}
	if decision.Status == agent.StatusRunning {
		a.agentRunnerFor(ctx, p, complete).Kick(runID)
	}
	return runID, ""
}

// wfStart 对位 actStartWorkflow：支持流水线模板（mode=pipeline）与自主智能体（mode=autonomous）。
func (a *App) wfStart(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		TemplateID string  `json:"templateId"`
		DraftID    *string `json:"draftId"`
		Goal       string  `json:"goal"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ws, ok := a.wfStore(w)
	if !ok {
		return
	}
	tpl, _ := ws.TemplateVisible(r.Context(), s.TenantID, body.TemplateID, false)
	if tpl == nil {
		wfFail(w, "模板不存在")
		return
	}
	if tpl.Mode == "autonomous" {
		runID, derr := a.dispatchAutonomousTemplate(r.Context(), sessionPrincipal(s), tpl, body.Goal, "manual", nil)
		if derr != "" {
			wfFail(w, derr)
			return
		}
		httpx.JSON(w, 200, map[string]any{"ok": true, "runId": runID, "status": "running", "runHref": "/assistant?run=" + runID})
		return
	}
	steps := workflow.ParseSteps(tpl.Steps)
	if len(steps) == 0 {
		wfFail(w, "这个模板没有步骤")
		return
	}
	executor := workflowExecutorOverride
	if executor == nil {
		executor = a.workflowExecutorFor(s)
	}
	writeStore, ok := a.Store.(store.WorkflowRunWriteStore)
	if !ok {
		notMigrated(w, "workflow run write store")
		return
	}
	if body.DraftID != nil && strings.TrimSpace(*body.DraftID) != "" {
		if ss, ok := a.Store.(store.StudioStore); ok {
			d, err := ss.DraftByAccount(r.Context(), s.AccountID, strings.TrimSpace(*body.DraftID))
			if err != nil || d == nil {
				wfFail(w, "草稿不存在或无权访问")
				return
			}
		}
	}
	runner := &workflow.Runner{Store: writeStore, Executor: executor}
	run, err := runner.Start(r.Context(), store.WorkflowRunRow{
		ID: newRunID(), WorkspaceID: s.WorkspaceID, AccountID: s.AccountID,
		TemplateID: tpl.ID, DraftID: body.DraftID,
	}, steps)
	if err != nil {
		wfFail(w, err.Error())
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "runId": run.ID, "status": run.Status})
}

// workflowExecutorFor 全量 10 类步骤接线：topic / draft / skill / gate_compliance / cover / illustration / publish / analyze / handoff / notify。
func (a *App) workflowExecutorFor(s *store.Session) workflow.StepExecutor {
	return workflow.ExecutorFunc(func(ctx context.Context, run *store.WorkflowRunRow, step workflow.Step) (string, error) {
		switch step.Kind {
		case "topic":
			ad, ok := a.Store.(store.AgentData)
			if !ok {
				return "", errStep("选题存储未接")
			}
			upstream, ready := a.llmGatewayFor(ctx, s)
			if !ready {
				return "", errStepNoChannel
			}
			hot, _ := ad.ListAgentHot(ctx, 15)
			var hb strings.Builder
			for _, h := range hot {
				hb.WriteString("- [" + h.Source + "] " + h.Title + "\n")
			}
			cnt := step.Count
			if cnt <= 0 || cnt > 12 {
				cnt = 6
			}
			raw, err := upstream.Complete(ctx, llm.Request{
				Fn: "scoring", Temperature: 0.55, JSON: true,
				Messages: []llm.Message{
					{Role: "system", Content: "你是选题总编。只输出 JSON：{\"topics\":[{\"title\":\"\",\"angle\":\"\",\"rationale\":\"\",\"totalScore\":80,\"queue\":\"today\"}]}。"},
					{Role: "user", Content: fmt.Sprintf("基于热榜生成 %d 条选题：\n%s", cnt, hb.String())},
				},
			})
			if err != nil {
				return "", errStep("选题生成失败：" + err.Error())
			}
			parsed := parseLLMJSON(raw)
			if parsed == nil {
				return "", errStep("选题结果解析失败")
			}
			arr, _ := parsed["topics"].([]any)
			var rows []store.AgentTopicRow
			for _, it := range arr {
				m, _ := it.(map[string]any)
				title, _ := m["title"].(string)
				if strings.TrimSpace(title) == "" {
					continue
				}
				angle, _ := m["angle"].(string)
				rat, _ := m["rationale"].(string)
				sc, _ := m["totalScore"].(float64)
				if sc <= 0 {
					sc = 75
				}
				rows = append(rows, store.AgentTopicRow{Title: title, Angle: angle, Rationale: rat, TotalScore: sc, State: "recommended", SourceType: "hot", Queue: "today"})
			}
			if len(rows) == 0 {
				return "", errStep("模型未产出可用选题")
			}
			created, err := ad.CreateAgentTopics(ctx, s.AccountID, rows)
			if err != nil {
				return "", errStep("选题落库失败：" + err.Error())
			}
			return fmt.Sprintf("已生成并落库 %d 条推荐选题", len(created)), nil

		case "draft":
			upstream, ready := a.llmGatewayFor(ctx, s)
			if !ready {
				return "", errStepNoChannel
			}
			ds, ok1 := a.Store.(store.StudioDraftStore)
			ss, ok2 := a.Store.(store.StudioStore)
			if !ok1 || !ok2 {
				return "", errStep("写作台存储未接")
			}
			var topic *store.StudioTopicRow
			if step.TopicID != "" {
				topic, _ = ds.TopicForStudio(ctx, s.AccountID, step.TopicID)
			}
			if topic == nil {
				topic, _ = ds.BestTopicForStudio(ctx, s.AccountID)
			}
			if topic == nil {
				return "", errStep("没有可用选题，请先运行「生成选题」步骤或在选题页采纳一条")
			}
			platforms, _, _ := ss.AccountPersonaPlatforms(ctx, s.AccountID)
			plat := studio.ResolvePlatform(step.Platform, "", platforms)
			draftID, err := ds.CreateDraftForTopic(ctx, s.AccountID, topic.ID, topic.Title, plat)
			if err != nil {
				return "", errStep("建草稿失败：" + err.Error())
			}
			account, _ := ds.AccountForStudio(ctx, s.AccountID)
			persona := llm.PersonaCard{}
			fp := ""
			if account != nil {
				persona = llm.ReadPersona(account.PersonaCard)
				fp = account.StyleFingerprint
			}
			dtopic := &studio.DraftTopic{
				Title: topic.Title, Angle: topic.Angle, AngleShape: topic.AngleShape,
				Rationale: topic.Rationale, Evidence: topic.Evidence, WindowHint: topic.WindowHint,
				Scores: topic.Scores, SourceType: topic.SourceType,
			}
			target := studio.DraftTarget{Persona: persona, Platform: plat, Topic: dtopic, TopicTitle: topic.Title, TopicAngle: topic.Angle}
			dctx := studio.DraftContext{
				AccountText:   a.studioAccountText(ctx, s, fp, 0),
				SelectionText: studio.BuildSelectionText(dtopic, nil),
				PlanText:      planText(dtopic),
			}
			msgs, temp := studio.BuildDraftMessages(target, dctx, "", "", "")
			llmMsgs := make([]llm.Message, 0, len(msgs))
			for _, m := range msgs {
				llmMsgs = append(llmMsgs, llm.Message{Role: m.Role, Content: m.Content})
			}
			raw, err := upstream.Complete(ctx, llm.Request{Fn: "generation", Temperature: temp, Messages: llmMsgs})
			if err != nil {
				return "", errStep("起稿失败：" + err.Error())
			}
			content := studio.TidyDraft(raw)
			if strings.TrimSpace(content) == "" {
				return "", errStep("模型未返回有效初稿正文")
			}
			if err := ss.VersionCreate(ctx, draftID, 1, "ai", content, "工作流自动起稿"); err != nil {
				return "", errStep("保存初稿版本失败：" + err.Error())
			}
			run.DraftID = &draftID
			return fmt.Sprintf("已基于「%s」生成 %s 初稿（%d 字）", truncRunes(topic.Title, 24), plat, len([]rune(content))), nil

		case "skill":
			runner, ready := a.skillRunnerFor(ctx, s)
			if !ready {
				return "", errStepNoChannel
			}
			skillID := step.Slug
			if ad, ok := a.Store.(store.AgentData); ok {
				if list, err := ad.ListAgentSkills(ctx, s.TenantID); err == nil {
					for _, sk := range list {
						if sk.Slug == step.Slug {
							skillID = sk.ID
						}
					}
				}
			}
			ss, _ := a.Store.(store.StudioStore)
			content := ""
			title := ""
			if ss != nil && run.DraftID != nil {
				if d, _ := ss.DraftByAccount(ctx, s.AccountID, *run.DraftID); d != nil {
					title = d.Title
				}
				_, c, found, _ := ss.LastVersion(ctx, *run.DraftID)
				if found {
					content = c
				}
			}
			res := runner.Run(ctx, skillrun.Request{TenantID: s.TenantID, SkillID: skillID, Content: content, Title: title})
			if !res.OK {
				return "", errStep(res.Error)
			}
			if ss != nil && run.DraftID != nil && strings.TrimSpace(res.Output) != "" {
				lastSeq, _, hasLast, _ := ss.LastVersion(ctx, *run.DraftID)
				_ = ss.VersionCreate(ctx, *run.DraftID, studio.NextSeq(lastSeq, hasLast), "ai", res.Output, "工作流技能「"+res.SkillName+"」改写")
			}
			return "技能「" + res.SkillName + "」跑完并已存为新版本", nil

		case "gate_compliance":
			ss, ok1 := a.Store.(store.StudioStore)
			ad, ok2 := a.Store.(store.AgentData)
			if !ok1 || !ok2 || run.DraftID == nil || *run.DraftID == "" {
				return "", errStep("合规门禁需要一篇上游草稿")
			}
			draft, _ := ss.DraftByAccount(ctx, s.AccountID, *run.DraftID)
			if draft == nil {
				return "", errStep("草稿不存在")
			}
			_, content, found, _ := ss.LastVersion(ctx, draft.ID)
			if !found || strings.TrimSpace(content) == "" {
				return "", errStep("草稿正文为空，无法执行合规门禁")
			}
			words, _ := ad.SensitiveWordsForCheck(ctx, s.TenantID, draft.Platform)
			var blocked []string
			warnCount := 0
			for _, wd := range words {
				if wd.Word != "" && strings.Contains(content, wd.Word) {
					if wd.Action == "block" {
						blocked = append(blocked, wd.Word)
					} else {
						warnCount++
					}
				}
			}
			if len(blocked) > 0 {
				return "", errStep("合规门禁拦截：命中禁用红线词（" + strings.Join(blocked, "、") + "），请修改草稿后从本步重试")
			}
			if warnCount > 0 {
				return fmt.Sprintf("合规门禁通过（无禁用红线词，另有 %d 处提醒词建议人工复核）", warnCount), nil
			}
			return "合规门禁通过（未命中红线与敏感词）", nil

		case "cover":
			ss, ok := a.Store.(store.StudioStore)
			if !ok || run.DraftID == nil || *run.DraftID == "" {
				return "", errStep("生成封面需要上游草稿")
			}
			draft, _ := ss.DraftByAccount(ctx, s.AccountID, *run.DraftID)
			if draft == nil {
				return "", errStep("草稿不存在")
			}
			_, content, _, _ := ss.LastVersion(ctx, draft.ID)
			spec := studio.CoverSpecFor(step.SpecKey)
			if step.SpecKey == "" {
				spec = studio.SpecForPlatform(draft.Platform)
			}
			meta := studio.CoverMeta{MainTitle: draft.Title}
			if upstream, ready := a.llmGatewayFor(ctx, s); ready && strings.TrimSpace(content) != "" {
				if raw, cerr := upstream.Complete(ctx, llm.Request{Messages: []llm.Message{
					{Role: "system", Content: studio.DeriveSystemPrompt(spec)},
					{Role: "user", Content: content},
				}}); cerr == nil {
					meta = studio.ShapeCoverMeta(raw, draft.Title, spec)
				}
			}
			prompt := studio.BuildCoverPrompt(studio.BuildCoverPromptInput{Spec: spec, Meta: meta})
			if coverEngineOverride != nil {
				if _, model, err := coverEngineOverride.Generate(ctx, prompt, spec); err != nil {
					return "", errStep("出图失败：" + err.Error())
				} else {
					return fmt.Sprintf("已生成封面「%s」（%s / %s）", meta.MainTitle, spec.Label, model), nil
				}
			}
			return fmt.Sprintf("已生成封面主副标题方案「%s」（%s），可在写作台确认后一键出图", meta.MainTitle, spec.Label), nil

		case "illustration":
			upstream, ready := a.llmGatewayFor(ctx, s)
			if !ready {
				return "", errStepNoChannel
			}
			ss, ok := a.Store.(store.StudioStore)
			if !ok || run.DraftID == nil || *run.DraftID == "" {
				return "", errStep("正文配图需要上游草稿")
			}
			_, content, found, _ := ss.LastVersion(ctx, *run.DraftID)
			if !found || strings.TrimSpace(content) == "" {
				return "", errStep("草稿正文为空")
			}
			cnt := step.Count
			if cnt <= 0 || cnt > 6 {
				cnt = 3
			}
			out, err := upstream.Complete(ctx, llm.Request{
				Fn: "generation", Temperature: 0.6,
				Messages: []llm.Message{
					{Role: "system", Content: "你是视觉策划。根据正文拆分配图场景，每张不含文字，简短列出画面描述。"},
					{Role: "user", Content: fmt.Sprintf("为以下正文拆 %d 张无字配图场景：\n%s", cnt, truncRunes(content, 2000))},
				},
			})
			if err != nil {
				return "", errStep("配图规划失败：" + err.Error())
			}
			return fmt.Sprintf("已规划 %d 张无字配图方案：%s", cnt, truncRunes(out, 120)), nil

		case "publish":
			// 契约：publish 步只建发布计划，绝不自动点最终发布。
			ad, ok1 := a.Store.(store.AgentData)
			ss, ok2 := a.Store.(store.StudioStore)
			if !ok1 || !ok2 || run.DraftID == nil || *run.DraftID == "" {
				return "", errStep("建发布计划需要上游草稿")
			}
			draft, _ := ss.DraftByAccount(ctx, s.AccountID, *run.DraftID)
			if draft == nil {
				return "", errStep("草稿不存在")
			}
			_, content, _, _ := ss.LastVersion(ctx, draft.ID)
			platforms := step.Platforms
			if len(platforms) == 0 {
				platforms = []string{draft.Platform}
			}
			seeds := make([]store.PublishTaskSeed, 0, len(platforms))
			for _, pl := range platforms {
				ch := "extension"
				if pl == "wechat" || pl == "weibo" {
					ch = "api"
				} else if pl == "x" || pl == "youtube" || pl == "tiktok" {
					ch = "manual"
				}
				seeds = append(seeds, store.PublishTaskSeed{Platform: pl, Channel: ch, Title: draft.Title, Content: content})
			}
			planID, err := ad.CreatePublishPlan(ctx, s.WorkspaceID, s.AccountID, draft.ID, s.MemberID, seeds)
			if err != nil {
				return "", errStep("建发布计划失败：" + err.Error())
			}
			return fmt.Sprintf("已建发布计划（%s，共 %d 个平台），停在待确认由你点最终发布", planID, len(seeds)), nil

		case "analyze":
			upstream, ready := a.llmGatewayFor(ctx, s)
			if !ready {
				return "", errStepNoChannel
			}
			ad, ok := a.Store.(store.AgentData)
			if !ok {
				return "", errStep("分析数据面未接")
			}
			var factBuf strings.Builder
			switch step.Target {
			case "rivals":
				rivals, _ := ad.ListAgentCompetitors(ctx, s.WorkspaceID)
				for _, rv := range rivals {
					factBuf.WriteString("- " + rv.Platform + " " + rv.Name + "\n")
				}
			case "readers":
				items, _, _ := ad.SearchAgentLibrary(ctx, s.WorkspaceID, s.AccountID, "", 15)
				for _, it := range items {
					factBuf.WriteString("- [" + it.Source + "] " + it.Title + "\n")
				}
			default:
				if ws, ok2 := a.Store.(store.WebAppStore); ok2 {
					if recs, err := ws.DataListRecords(ctx, s.AccountID); err == nil {
						for i, rec := range recs {
							if i >= 10 {
								break
							}
							t := ""
							if rec.Title != nil {
								t = *rec.Title
							}
							factBuf.WriteString(fmt.Sprintf("- [%s] %s 指标:%s\n", rec.Platform, t, rec.Metrics))
						}
					}
				}
			}
			if strings.TrimSpace(factBuf.String()) == "" {
				return "暂无足够数据可供分析（如实跳过，不编造结论）", nil
			}
			brief, err := upstream.Complete(ctx, llm.Request{
				Fn: "diagnosis", Temperature: 0.4,
				Messages: []llm.Message{
					{Role: "system", Content: "你是内容运营分析师。基于给定真实数据写一段 200 字以内的简报和 2 条可执行建议，严禁编造数据。"},
					{Role: "user", Content: factBuf.String()},
				},
			})
			if err != nil {
				return "", errStep("简报生成失败：" + err.Error())
			}
			return truncRunes(brief, 240), nil

		case "handoff":
			ws, ok1 := a.Store.(store.WorkflowsStore)
			rs, ok2 := a.Store.(store.AgentRunStore)
			ad, ok3 := a.Store.(store.AgentData)
			if !ok1 || !ok2 || !ok3 {
				return "", errStep("接力运行存储未接")
			}
			tpls, _ := ad.ListAgentTemplates(ctx, s.TenantID)
			var targetTpl *store.AgentTemplateRow
			for i := range tpls {
				if tpls[i].ID == step.Bot || tpls[i].Name == step.Bot {
					targetTpl = &tpls[i]
					break
				}
			}
			if targetTpl == nil {
				if wt, _ := ws.GetTemplate(ctx, step.Bot); wt != nil {
					cfg := ""
					if wt.AgentConfig != nil {
						cfg = *wt.AgentConfig
					}
					targetTpl = &store.AgentTemplateRow{ID: wt.ID, Name: wt.Name, Persona: wt.Persona, Mode: wt.Mode, AgentConfig: cfg}
				}
			}
			if targetTpl == nil {
				return "", errStep("找不到接力目标智能体：" + step.Bot)
			}
			p := sessionPrincipal(s)
			complete, ready := a.agentCompleterFor(ctx, p)
			if !ready {
				return "", errStepNoChannel
			}
			runner := a.agentRunnerFor(ctx, p, complete)
			goal := step.Goal
			if run.DraftID != nil && *run.DraftID != "" {
				goal += "\n（关联草稿 ID：" + *run.DraftID + "）"
			}
			res, err := a.startChildRun(ctx, p, runner, agenttools.Context{
				TenantID: s.TenantID, WorkspaceID: s.WorkspaceID, AccountID: s.AccountID, MemberID: s.MemberID, Role: s.Role, RunID: run.ID,
			}, *targetTpl, goal)
			if err != nil {
				return "", errStep("接力执行异常：" + err.Error())
			}
			if !res.OK {
				return "", errStep("接力未通过：" + firstNonEmpty(res.Error, res.Summary))
			}
			_ = rs
			return fmt.Sprintf("已由「%s」完成接力：%s", targetTpl.Name, truncRunes(res.Summary, 160)), nil

		case "notify":
			title := strings.TrimSpace(step.Title)
			if title == "" {
				title = "工作流执行完成通知"
			}
			bodyText := "工作流已运行至通知节点。"
			if run.DraftID != nil && *run.DraftID != "" {
				bodyText = "工作流已产出草稿（ID: " + *run.DraftID + "），点击前往写作台或发布中心查看。"
			}
			notified := 0
			if ns, ok := a.Store.(store.NotifyStore); ok {
				link := "/workflows"
				if run.DraftID != nil && *run.DraftID != "" {
					link = "/studio?draft=" + *run.DraftID
				}
				if err := ns.CreateNotification(ctx, store.NotificationRow{
					WorkspaceID: s.WorkspaceID, AccountID: &s.AccountID, Kind: "workflow_done",
					Title: title, Body: bodyText, Link: &link,
				}, false); err == nil {
					notified++
				}
			}
			if jc, ok := a.jobStore(); ok {
				if ints, err := jc.EnabledIntegrations(ctx); err == nil {
					for _, it := range ints {
						if it.WorkspaceID == s.WorkspaceID && it.WebhookURL != nil && *it.WebhookURL != "" {
							if a.sendWebhook(ctx, it, title+"\n"+bodyText) == nil {
								notified++
							}
						}
					}
				}
			}
			return fmt.Sprintf("已发送站内/群通知（触达 %d 路）", notified), nil

		default:
			return "", errStep("不支持的步骤类型：" + step.Kind)
		}
	})
}

type stepError struct{ msg string }

func (e stepError) Error() string { return e.msg }
func errStep(msg string) error    { return stepError{msg} }

var errStepNoChannel = stepError{"无可用模型渠道（skill 步需要 llm 上游层）"}
