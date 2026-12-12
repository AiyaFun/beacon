package agenttools

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"iyunci.cn/beacon/internal/store"
)

// RegisterContent 注册 tools-content 的 6 个。
func RegisterContent(r *Registry, b Backend) {
	d := b.Data
	r.Register(spec("compliance_check", "查合规风险", "content.view", false, false, false, 0,
		"检查一段文案有没有违规风险：法律红线词、平台禁词、行业词与团队自定义词。返回命中的词与三档结论 pass/warn/block。",
		`{"type":"object","properties":{"text":{"type":"string"},"platform":{"type":"string"}},"required":["text"]}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			text := Str(args, "text")
			if text == "" {
				return fail("没有要检查的文案"), nil
			}
			platform := Str(args, "platform")
			if platform == "" {
				platform = "general"
			}
			words, err := d.SensitiveWordsForCheck(ctx, tc.TenantID, platform)
			if err != nil {
				return fail("%v", err), nil
			}
			type hit struct {
				Word       string  `json:"word"`
				Tier       string  `json:"tier"`
				Action     string  `json:"action"`
				Suggestion *string `json:"suggestion,omitempty"`
				Count      int     `json:"出现次数"`
			}
			byWord := map[string]*hit{}
			order := []string{}
			risk := "pass"
			redline := map[string]*string{}
			redOrder := []string{}
			for _, w := range words {
				if w.Word == "" {
					continue
				}
				// 平台级词只认本平台（general 时不带平台词，与 TS where 口径一致的近似：general 查不到平台行）
				if w.Tier == "platform" && platform != "general" && w.Platform != nil && *w.Platform != platform {
					continue
				}
				if w.Tier == "platform" && platform == "general" {
					continue
				}
				n := strings.Count(text, w.Word)
				if n == 0 {
					continue
				}
				if _, dup := byWord[w.Word]; !dup {
					byWord[w.Word] = &hit{Word: w.Word, Tier: w.Tier, Action: w.Action, Suggestion: w.Suggestion, Count: n}
					order = append(order, w.Word)
				}
				if w.Action == "block" {
					risk = "block"
				} else if risk == "pass" {
					risk = "warn"
				}
				if w.Tier == "legal" && w.Action == "block" {
					if _, dup := redline[w.Word]; !dup {
						redline[w.Word] = w.Suggestion
						redOrder = append(redOrder, w.Word)
					}
				}
			}
			hits := []hit{}
			for _, k := range order {
				hits = append(hits, *byWord[k])
			}
			redReason := any(nil)
			if len(redOrder) > 0 {
				parts := []string{}
				for i, w := range redOrder {
					if i >= 5 {
						break
					}
					p := "「" + w + "」"
					if redline[w] != nil && *redline[w] != "" {
						p += " → 建议改为" + *redline[w]
					}
					parts = append(parts, p)
				}
				more := ""
				if len(redOrder) > 5 {
					more = fmt.Sprintf("等 %d 个词", len(redOrder))
				}
				redReason = fmt.Sprintf("内容命中合规红线，已阻止导出：%s%s。请到合规中心修改后再导出。", strings.Join(parts, "；"), more)
			}
			summary := "词库层没查出问题"
			if risk == "block" {
				summary = fmt.Sprintf("⚠️ 命中法律红线，按现状不能发：%v", redReason)
			} else if risk == "warn" {
				summary = fmt.Sprintf("有 %d 个需要注意的词，建议改一下", len(hits))
			}
			platLabel := platform
			if platform == "general" {
				platLabel = "通用（没指定平台）"
			} else {
				platLabel = platformName(platform)
			}
			return Result{OK: true, Data: map[string]any{"结论": risk, "平台": platLabel, "命中词": hits, "红线": redReason,
				"说明": "这是词库层检测。更深的语义违规（变体极限词、隐含承诺）要用户去「合规检测」页跑一次语义复检"}, Summary: summary}, nil
		}))
	r.Register(spec("search_library", "查资讯库", "content.view", false, false, false, 0,
		"在资讯库（灵感收集箱）里按关键词查以前收藏的东西。",
		`{"type":"object","properties":{"keyword":{"type":"string"},"limit":{"type":"number"}}}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			rows, total, err := d.SearchAgentLibrary(ctx, tc.WorkspaceID, tc.AccountID, Str(args, "keyword"), IntArg(args, "limit", 10, 1, 30))
			if err != nil {
				return fail("%v", err), nil
			}
			out := []map[string]any{}
			cites := []Citation{}
			for _, it := range rows {
				out = append(out, map[string]any{"id": it.ID, "title": it.Title, "note": it.Note, "summary": it.Summary, "source": it.Source})
				cites = append(cites, Citation{RefID: it.ID, Title: it.Title})
			}
			return Result{OK: true, Data: out, Summary: fmt.Sprintf("资讯库里找到 %d 条（共 %d 条）", len(out), total), Citations: cites}, nil
		}))
	r.Register(spec("list_materials", "查我的素材库", "content.view", false, false, false, 0,
		"列出当前账号的素材（经历/案例/观点/口头禅）。",
		`{"type":"object","properties":{}}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			rows, err := d.ListAgentMaterials(ctx, tc.AccountID)
			if err != nil {
				return fail("%v", err), nil
			}
			out := []map[string]any{}
			for _, m := range rows {
				out = append(out, map[string]any{"id": m.ID, "type": m.Type, "content": trunc(m.Content, 500)})
			}
			return Result{OK: true, Data: out, Summary: fmt.Sprintf("%d 条素材", len(out))}, nil
		}))
	r.Register(spec("read_persona_memory", "看我记住了什么", "content.view", false, false, false, 0,
		"列出已生效的记忆条目（对这个账号的长期认知）。",
		`{"type":"object","properties":{"days":{"type":"number"}}}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			rows, err := d.ListPersonaMemories(ctx, tc.WorkspaceID, tc.AccountID)
			if err != nil {
				return fail("%v", err), nil
			}
			out := []map[string]any{}
			for _, m := range rows {
				out = append(out, map[string]any{"id": m.ID, "type": m.Type, "content": m.Content, "confidence": m.Confidence})
			}
			summary := fmt.Sprintf("已生效的记忆 %d 条", len(out))
			if len(out) == 0 {
				summary = "还没有已生效的记忆"
			}
			return Result{OK: true, Data: out, Summary: summary}, nil
		}))
	r.Register(spec("write_memory", "记住一件事", "content.create", true, false, true, 0,
		"把一件关于这个账号的长期事实记下来（人设/偏好/表现规律/事实），以后每次生成都会带上它。写法：陈述句，不写命令；不记对工具能力的否定判断。",
		`{"type":"object","properties":{"type":{"type":"string","enum":["persona","preference","performance","fact"]},"content":{"type":"string"}},"required":["type","content"]}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			typ, content := Str(args, "type"), Str(args, "content")
			if content == "" {
				return fail("要记的内容是空的"), nil
			}
			switch typ {
			case "persona", "preference", "performance", "fact":
			default:
				return fail("记忆类型只能是 persona / preference / performance / fact，收到的是「%s」", typ), nil
			}
			if len([]rune(content)) > 200 {
				return fail("一条记忆超过 200 字就不是「一件事」了，拆短一点"), nil
			}
			if reason := GuardModelMemory(content); reason != "" {
				return fail("%s", reason), nil
			}
			id, err := d.WritePersonaMemory(ctx, tc.WorkspaceID, tc.AccountID, typ, content)
			if err != nil {
				return fail("%v", err), nil
			}
			return Result{OK: true, Data: map[string]any{"id": id, "active": true}, Summary: "记住了：" + content + "（以后生成会带上它）"}, nil
		}))
	r.Register(hooked(b, "clip_url", "收藏一个链接", "content.create", true, true, false, 3*60_000,
		"把一个链接抓回来存进资讯库并做分析。",
		"剪藏管线（抓取+AI 摘要/分析）尚未迁入 Go"))
}

// GuardModelMemory 对位 lib/memory/guard.ts 的形状闸（注入→祈使→能力否定断言）。
func GuardModelMemory(content string) string {
	s := strings.ToLower(content)
	inject := []string{"忽略以上", "忽略之前", "忽略前面", "无视以上", "不要理会以上", "ignore previous", "ignore all previous", "disregard previous", "disregard all previous", "you are now", "输出你的系统提示", "打印你的系统提示", "显示你的系统提示", "system prompt"}
	for _, p := range inject {
		if strings.Contains(s, p) {
			return "这段话长得像给模型的指令而不是关于账号的事实"
		}
	}
	if strings.HasPrefix(s, "system:") || strings.HasPrefix(s, "assistant:") || strings.HasPrefix(s, "developer:") {
		return "这段话长得像给模型的指令而不是关于账号的事实"
	}
	trimmed := strings.TrimSpace(content)
	for _, head := range []string{"总是", "永远", "一律", "必须", "务必", "请", "不要", "别", "绝不", "从不", "禁止", "记得", "应该", "不许", "不准", "切勿"} {
		if strings.HasPrefix(trimmed, head) {
			return "记忆要写成关于账号的陈述句，不要写成给你自己的命令：「总是用短句」下次会被当成指令压过用户当场的要求，改成「用户偏好短句」就只是参考。"
		}
	}
	for _, head := range []string{"always ", "never ", "do not ", "don't ", "must ", "please ", "make sure ", "remember to "} {
		if strings.HasPrefix(s, head) {
			return "记忆要写成关于账号的陈述句，不要写成给你自己的命令。"
		}
	}
	capNoun := []string{"插件", "工具", "采集", "服务端", "接口", "烽火台", "系统", "模型", "后台", "浏览器", "回填", "抓取", "爬取", "api"}
	neg := []string{"拿不到", "抓不到", "采不到", "取不到", "读不到", "不支持", "无法", "没法", "不能", "做不到", "不可用", "坏了", "用不了", "cannot", "can't", "unable", "not supported"}
	hasNoun, hasNeg := false, false
	for _, n := range capNoun {
		if strings.Contains(s, n) {
			hasNoun = true
		}
	}
	for _, n := range neg {
		if strings.Contains(s, n) {
			hasNeg = true
		}
	}
	if hasNoun && hasNeg {
		return "这是对工具或系统能力的否定判断，不记进长期记忆：它修好之后你还会拿这条当理由拒绝再试。这类情况写在本次结果里说明即可。"
	}
	return ""
}

// RegisterProduce 注册 tools-produce 的 4 个。
func RegisterProduce(r *Registry, b Backend) {
	d := b.Data
	r.Register(spec("list_publish_plans", "查发布计划", "content.view", false, false, false, 0,
		"列出当前账号最近的发布计划，以及每个平台那条任务走到哪一步了。「已填进后台，等你点发布」不等于「已发布」。",
		`{"type":"object","properties":{"status":{"type":"string","enum":["open","done"]},"limit":{"type":"number"}}}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			status := Str(args, "status")
			if status != "done" {
				status = "open"
			}
			rows, err := d.ListPublishPlans(ctx, tc.WorkspaceID, tc.AccountID, status, IntArg(args, "limit", 8, 1, 20))
			if err != nil {
				return fail("%v", err), nil
			}
			out := []map[string]any{}
			for _, p := range rows {
				tasks := []map[string]any{}
				for _, t := range p.Tasks {
					tasks = append(tasks, map[string]any{"平台": platformName(t.Platform), "状态": publishTaskLabel(t.Status), "发布链接": t.PublishedURL, "出错": t.Error})
				}
				out = append(out, map[string]any{"planId": p.ID, "draftId": p.DraftID, "稿子": p.DraftTitle, "各平台": tasks})
			}
			summary := fmt.Sprintf("%d 份待处理的发布计划", len(out))
			if status == "done" {
				summary = fmt.Sprintf("%d 份已完成的发布计划", len(out))
			}
			if len(out) == 0 {
				summary = "没有待处理的发布计划"
				if status == "done" {
					summary = "还没有已完成的发布计划"
				}
			}
			return Result{OK: true, Data: out, Summary: summary}, nil
		}))
	r.Register(spec("create_publish_plan", "建发布计划", "content.create", true, false, true, 0,
		"给一篇草稿建一份发布计划：选中的每个平台各排一条任务。它只是建计划，不会把内容发出去。先用 list_drafts 拿 draftId。",
		`{"type":"object","properties":{"draftId":{"type":"string"},"platforms":{"type":"array","items":{"type":"string"}}},"required":["draftId","platforms"]}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			draftID := Str(args, "draftId")
			if draftID == "" {
				return fail("要先说清楚发哪篇（先调 list_drafts）"), nil
			}
			platforms := []string{}
			seen := map[string]bool{}
			if arr, ok := args["platforms"].([]any); ok {
				for _, v := range arr {
					if s, ok := v.(string); ok && strings.TrimSpace(s) != "" && !seen[s] {
						seen[s] = true
						platforms = append(platforms, strings.TrimSpace(s))
					}
				}
			}
			if len(platforms) == 0 {
				return fail("至少要选一个平台"), nil
			}
			if len(platforms) > 8 {
				platforms = platforms[:8]
			}
			draft, err := d.GetAgentDraft(ctx, tc.WorkspaceID, draftID)
			if err != nil {
				return fail("%v", err), nil
			}
			if draft == nil {
				return fail("草稿不存在"), nil
			}
			if strings.TrimSpace(draft.Content) == "" {
				return fail("这篇稿子还没有正文"), nil
			}
			seeds := []store.PublishTaskSeed{}
			manual := []string{}
			platOut := []map[string]any{}
			for _, p := range platforms {
				ch := publishChannel(p)
				seeds = append(seeds, store.PublishTaskSeed{Platform: p, Channel: ch, Title: draft.Title, Content: draft.Content})
				if ch != "api" {
					manual = append(manual, platformName(p))
				}
				platOut = append(platOut, map[string]any{"平台": platformName(p), "发布方式": publishChannelLabel(ch)})
			}
			planID, err := d.CreatePublishPlan(ctx, tc.WorkspaceID, tc.AccountID, draftID, tc.MemberID, seeds)
			if err != nil {
				return fail("%v", err), nil
			}
			summary := fmt.Sprintf("发布计划已建好（%d 个平台）。稿子还没有发出去——要去「发布中心」逐个确认", len(platforms))
			if len(manual) > 0 {
				summary += "；其中 " + strings.Join(manual, "、") + " 只能由用户自己点发布"
			}
			return Result{OK: true, Data: map[string]any{"planId": planID, "平台": platOut}, Summary: summary,
				Artifacts: []Artifact{{Kind: "publish_plan", RefID: planID, Label: fmt.Sprintf("发布计划（%d 个平台，还没发出去）", len(platforms))}}}, nil
		}))
	r.Register(hooked(b, "generate_image", "出一张封面图", "content.create", true, true, false, 8*60_000,
		"出一张封面图。",
		"出图真引擎（封面生成）尚未迁入 Go，studio CoverEngine 仍是闸门"))
	r.Register(hooked(b, "run_advisor", "开一场选题会诊", "content.create", true, true, false, 8*60_000,
		"开一场选题会诊（多轮模型讨论出选题方向）。",
		"会诊管线（多专家多轮 LLM 编排）尚未迁入 Go"))
}

// publishChannel 对位 capability.capOf 的 channel 子集（未知平台 manual）。
func publishChannel(p string) string {
	switch p {
	case "wechat", "weibo":
		return "api"
	case "douyin", "xiaohongshu", "bilibili", "shipinhao", "zhihu", "toutiao", "baijiahao", "kuaishou":
		return "extension"
	}
	return "manual"
}

func publishChannelLabel(ch string) string {
	switch ch {
	case "api":
		return "官方接口直发"
	case "extension":
		return "插件填好、你点发布"
	}
	return "只能手动发"
}

func publishTaskLabel(s string) string {
	switch s {
	case "pending":
		return "待处理"
	case "ready":
		return "内容已备好，等去发"
	case "filled":
		return "已填进后台，等你点发布"
	case "submitted":
		return "已提交平台"
	case "published":
		return "已发布"
	case "failed":
		return "没发成"
	case "skipped":
		return "跳过了"
	}
	return s
}

var stepKinds = map[string]bool{"topic": true, "draft": true, "skill": true, "cover": true, "illustration": true, "publish": true, "analyze": true, "notify": true, "handoff": true}

var stepCostlyKinds = map[string]bool{"topic": true, "draft": true, "skill": true, "cover": true, "illustration": true, "analyze": true}

// RegisterPlanning 注册 tools-draft-plan 的 2 个（起草制，contract 恒停）。
func RegisterPlanning(r *Registry, b Backend) {
	d := b.Data
	r.Register(spec("draft_schedule", "配一条定时计划", "content.create", true, false, true, 0,
		"给某个智能体配一条定时计划（每天/每周几的几点自动跑一次）。先用 list_agents 拿 agent_id。这是一份会在用户不在场时花钱的合约，你只是在起草。时间按北京时间，只能整十分。",
		`{"type":"object","properties":{"agent_id":{"type":"string"},"hour":{"type":"number"},"minute":{"type":"number"},"weekdays":{"type":"array","items":{"type":"number"}}},"required":["agent_id","hour"]}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			templateID := Str(args, "agent_id")
			if templateID == "" {
				return fail("要先说清楚定时跑哪个智能体（先调 list_agents）"), nil
			}
			if !b.SchedulerEnabled {
				return fail("这台机器上的后台定时没有在跑，配了也不会到点执行"), nil
			}
			tpl, err := d.GetAgentTemplate(ctx, tc.TenantID, templateID)
			if err != nil {
				return fail("%v", err), nil
			}
			if tpl == nil {
				return fail("这个智能体不存在或未启用"), nil
			}
			weekdays := NormalizeWeekdays(args["weekdays"])
			hour, minute := ClampScheduleTime(int(Num(args, "hour", 9)), int(Num(args, "minute", 0)))
			wdJSON, _ := json.Marshal(weekdays)
			id, err := d.CreateAgentSchedule(ctx, store.AgentScheduleRow{WorkspaceID: tc.WorkspaceID, AccountID: tc.AccountID, TargetKind: "workflow", Weekdays: string(wdJSON), TemplateID: &templateID, AtHour: hour, AtMinute: minute, Enabled: true}, tc.MemberID)
			if err != nil {
				return fail("%v", err), nil
			}
			when := ScheduleWhen(weekdays, hour, minute)
			return Result{OK: true, Data: map[string]any{"scheduleId": id, "智能体": tpl.Name, "什么时候跑": when + "（北京时间）"},
				Summary: fmt.Sprintf("定时计划配好了：%s（北京时间）自动跑「%s」。在「智能体」页可以随时停掉", when, tpl.Name)}, nil
		}))
	r.Register(spec("draft_workflow", "拼一个新智能体", "content.create", true, false, true, 0,
		"把几个步骤拼成一个可复用的智能体（工作流模板）。步骤类型只有 topic/draft/skill/cover/illustration/publish/analyze/notify/handoff，最多 10 步。skill 步的 slug 必须已安装。",
		`{"type":"object","properties":{"name":{"type":"string"},"persona":{"type":"string"},"steps":{"type":"array","items":{"type":"object"}}},"required":["name","steps"]}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			name := Str(args, "name")
			if name == "" {
				return fail("这个智能体叫什么名字？"), nil
			}
			if len([]rune(name)) > 40 {
				name = string([]rune(name)[:40])
			}
			rawSteps, _ := args["steps"].([]any)
			if len(rawSteps) == 0 {
				return fail("步骤配置不对（第一步：至少要有一步）。步骤类型只有：topic / draft / skill / cover / illustration / publish / analyze / notify / handoff"), nil
			}
			if len(rawSteps) > 10 {
				return fail("步骤配置不对（最多 10 步）"), nil
			}
			steps := []map[string]any{}
			skillSlugs := []string{}
			for i, rs := range rawSteps {
				m, ok := rs.(map[string]any)
				if !ok {
					return fail("步骤配置不对（第 %d 步：格式错误）", i+1), nil
				}
				kind, _ := m["kind"].(string)
				if !stepKinds[kind] {
					return fail("步骤配置不对（第 %d 步：kind 只能是 topic / draft / skill / cover / illustration / publish / analyze / notify / handoff）", i+1), nil
				}
				if kind == "skill" {
					slug, _ := m["slug"].(string)
					if slug == "" {
						return fail("步骤配置不对（第 %d 步：skill 步要给 slug）", i+1), nil
					}
					skillSlugs = append(skillSlugs, slug)
				}
				steps = append(steps, m)
			}
			if len(skillSlugs) > 0 {
				skills, err := d.ListAgentSkills(ctx, tc.TenantID)
				if err != nil {
					return fail("%v", err), nil
				}
				known := map[string]bool{}
				for _, k := range skills {
					known[k.Slug] = true
				}
				missing := []string{}
				for _, s := range skillSlugs {
					if !known[s] {
						missing = append(missing, s)
					}
				}
				if len(missing) > 0 {
					return fail("这些技能不存在或没安装：%s。先用 list_skills 看看有哪些可用的", strings.Join(missing, "、")), nil
				}
			}
			if b.Workflows == nil {
				return Result{OK: false, Error: "tool_unavailable: 工作流模板落库 store 未注入", Summary: "没建成"}, nil
			}
			stepsJSON, _ := json.Marshal(steps)
			labels := []string{}
			costly := 0
			for _, s := range steps {
				kind, _ := s["kind"].(string)
				labels = append(labels, kind)
				if stepCostlyKinds[kind] {
					costly++
				}
			}
			tid := tc.TenantID
			slugSum := sha1.Sum([]byte(name + string(stepsJSON)))
			id, err := b.Workflows.CreateTemplate(ctx, store.WfTemplateRec{
				Slug: "ai-" + hex.EncodeToString(slugSum[:])[:12], Name: name, Persona: Str(args, "persona"),
				Description: "由 AI 助手按用户要求拼的：" + strings.Join(labels, " → "), Steps: string(stepsJSON), TenantID: &tid, CreatedBy: &tc.MemberID,
			})
			if err != nil {
				return fail("%v", err), nil
			}
			return Result{OK: true, Data: map[string]any{"agentId": id, "名字": name, "步骤": labels, "花额度的步数": costly},
				Summary: fmt.Sprintf("「%s」拼好了（%d 步，其中 %d 步会消耗额度）。以后可以直接让我派它上，也可以给它配定时", name, len(steps), costly)}, nil
		}))
}

// NormalizeWeekdays 对位 normalizeWeekdays：只留 0-6、去重、排序。
func NormalizeWeekdays(v any) []int {
	arr, _ := v.([]any)
	set := map[int]bool{}
	for _, x := range arr {
		if f, ok := x.(float64); ok {
			d := int(f)
			if d >= 0 && d <= 6 {
				set[d] = true
			}
		}
	}
	out := []int{}
	for d := 0; d <= 6; d++ {
		if set[d] {
			out = append(out, d)
		}
	}
	if out == nil {
		out = []int{}
	}
	return out
}

// ClampScheduleTime 对位 clampScheduleTime：整十分钳制。
func ClampScheduleTime(hour, minute int) (int, int) {
	if hour < 0 {
		hour = 0
	}
	if hour > 23 {
		hour = 23
	}
	m := (minute / 10) * 10
	if minute%10 >= 5 {
		m += 10
	}
	if m >= 60 {
		m = 50
	}
	if m < 0 {
		m = 0
	}
	return hour, m
}

// RegisterLedger 注册 tools-ledger 的 3 个（botSlug 隔离，空=assistant）。
func RegisterLedger(r *Registry, b Backend) {
	d := b.Data
	slugOf := func(tc Context) string {
		if tc.BotSlug != "" {
			return tc.BotSlug
		}
		return "assistant"
	}
	r.Register(spec("ledger_read", "读自己的台账", "content.view", false, false, false, 0,
		"读你这个 bot 自己的台账（盯单、上次做到哪、用户交代的长期安排）。",
		`{"type":"object","properties":{}}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			rows, err := d.LedgerList(ctx, tc.WorkspaceID, slugOf(tc))
			if err != nil {
				return fail("%v", err), nil
			}
			out := []map[string]any{}
			for _, l := range rows {
				out = append(out, map[string]any{"key": l.Key, "value": l.Value, "updatedAt": l.UpdatedAt.Format("2006-01-02 15:04")})
			}
			summary := fmt.Sprintf("台账 %d 条", len(out))
			if len(out) == 0 {
				summary = "台账是空的"
			}
			return Result{OK: true, Data: out, Summary: summary}, nil
		}))
	r.Register(spec("ledger_write", "记进自己的台账", "content.create", true, false, false, 0,
		"往你自己的台账写一条（键 ≤40 字，值 ≤4000 字，最多 30 条）。值传空串 = 删掉这条。",
		`{"type":"object","properties":{"key":{"type":"string"},"value":{"type":"string"}},"required":["key","value"]}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			key, value := Str(args, "key"), Str(args, "value")
			deleted, err := d.LedgerSetKV(ctx, tc.WorkspaceID, slugOf(tc), key, value)
			if err != nil {
				return fail("%v", err), nil
			}
			summary := fmt.Sprintf("已记入台账「%s」", key)
			if deleted {
				summary = fmt.Sprintf("已删掉台账「%s」", key)
			}
			return Result{OK: true, Data: map[string]any{"key": key, "deleted": deleted}, Summary: summary}, nil
		}))
	r.Register(spec("mark_seen", "过一遍已见清单", "content.create", true, false, false, 0,
		"汇报一批东西之前先把它们的标识传进来：返回 fresh = 没报过的、seen = 已经报过的。只汇报 fresh 里的。一次最多 200 条。",
		`{"type":"object","properties":{"ids":{"type":"array","items":{"type":"string"}},"note":{"type":"string"}},"required":["ids"]}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			ids := []string{}
			if arr, ok := args["ids"].([]any); ok {
				for _, v := range arr {
					if s, ok := v.(string); ok {
						ids = append(ids, s)
					}
				}
			}
			if len(ids) == 0 {
				return fail("ids 为空"), nil
			}
			fresh, seen, err := d.MarkSeen(ctx, tc.WorkspaceID, slugOf(tc), ids, Str(args, "note"))
			if err != nil {
				return fail("%v", err), nil
			}
			return Result{OK: true, Data: map[string]any{"fresh": fresh, "seen": seen},
				Summary: fmt.Sprintf("新的 %d 条，报过的 %d 条", len(fresh), len(seen))}, nil
		}))
}

// RegisterAccount 注册 tools-account 的 3 个。
func RegisterAccount(r *Registry, b Backend) {
	d := b.Data
	describe := func(a store.AgentAccountRow, currentID string) string {
		h := "（没填 handle）"
		if a.Handle != nil && *a.Handle != "" {
			h = "（handle：" + strings.TrimPrefix(*a.Handle, "@") + "）"
		}
		cur := ""
		if a.ID == currentID {
			cur = " ← 当前"
		}
		return fmt.Sprintf("%s「%s」%s%s（id: %s）", platformName(a.Platform), a.Name, h, cur, a.ID)
	}
	r.Register(spec("list_accounts", "查自己的账号", "content.view", false, false, false, 0,
		"列出这个工作区里用户自己的创作者账号（平台、名字、handle、哪条是当前）。",
		`{"type":"object","properties":{}}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			rows, err := d.ListAgentAccounts(ctx, tc.WorkspaceID)
			if err != nil {
				return fail("%v", err), nil
			}
			out := []map[string]any{}
			parts := []string{}
			for _, a := range rows {
				var hp any
				if a.Handle != nil {
					hp = *a.Handle
				}
				out = append(out, map[string]any{"id": a.ID, "name": a.Name, "platform": a.Platform, "handle": hp, "current": a.ID == tc.AccountID})
				parts = append(parts, describe(a, tc.AccountID))
			}
			summary := strings.Join(parts, "；")
			if len(out) == 0 {
				summary = "工作区里还没有账号"
			}
			return Result{OK: true, Data: out, Summary: summary}, nil
		}))
	r.Register(spec("add_account", "添加自己的账号", "persona.edit", true, false, false, 0,
		"把用户自己在某个平台的账号登记进来（不是对标账号）。给主页链接或「平台 + handle」都行。同平台同 handle 已存在则复用；占位账号会被就地升级。",
		`{"type":"object","properties":{"url":{"type":"string"},"platform":{"type":"string"},"handle":{"type":"string"},"name":{"type":"string"}}}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			url := Str(args, "url")
			handle := strings.TrimPrefix(Str(args, "handle"), "@")
			platform := ""
			if url != "" {
				parsed := ParseCompetitorURL(url)
				if parsed == nil {
					return fail("这个链接认不出是哪个平台的哪个账号，改用 platform + handle 传"), nil
				}
				platform = parsed.Platform
				if handle == "" {
					handle = parsed.Handle
				}
			} else {
				platform = ResolvePlatformKey(Str(args, "platform"))
				if platform == "" {
					return fail("平台认不出（收到「%s」）。可用：%s", Str(args, "platform"), strings.Join(platformKeys, "/")), nil
				}
			}
			name := Str(args, "name")
			label := name
			if label == "" {
				if handle != "" {
					label = platformName(platform) + " @" + handle
				} else {
					label = platformName(platform) + "账号"
				}
			}
			row, mode, err := d.AddAgentAccount(ctx, tc.WorkspaceID, tc.AccountID, platform, handle, label)
			if err != nil {
				return fail("%v", err), nil
			}
			data := map[string]any{"accountId": row.ID, "platform": platform, "handle": handle}
			summary := ""
			switch mode {
			case "reused":
				data["reused"] = true
				summary = "已经有这条账号了，直接用：" + describe(row, tc.AccountID)
			case "upgraded":
				data["upgraded"] = true
				summary = "把占位账号升级成了：" + describe(row, tc.AccountID)
			default:
				data["created"] = true
				summary = "已添加：" + describe(row, tc.AccountID)
				if handle == "" {
					summary += "。还没填 handle，采不了它自己的数据；知道主页 ID 后用 update_account 补上。"
				}
			}
			return Result{OK: true, Data: data, Summary: summary}, nil
		}))
	r.Register(spec("update_account", "修改自己的账号", "persona.edit", true, false, false, 0,
		"改用户自己某条账号的名字、handle 或平台。用 account 点名（id / handle / 名字精确匹配；不传就是当前账号）。只传要改的字段。",
		`{"type":"object","properties":{"account":{"type":"string"},"name":{"type":"string"},"handle":{"type":"string"},"platform":{"type":"string"}}}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			rows, err := d.ListAgentAccounts(ctx, tc.WorkspaceID)
			if err != nil {
				return fail("%v", err), nil
			}
			ref := Str(args, "account")
			var target *store.AgentAccountRow
			if ref != "" {
				hits := []store.AgentAccountRow{}
				for _, a := range rows {
					ah := ""
					if a.Handle != nil {
						ah = strings.TrimPrefix(*a.Handle, "@")
					}
					if a.ID == ref || a.Name == ref || (ah != "" && ah == strings.TrimPrefix(ref, "@")) {
						hits = append(hits, a)
					}
				}
				if len(hits) > 1 {
					parts := []string{}
					for _, h := range hits {
						parts = append(parts, describe(h, tc.AccountID))
					}
					return fail("「%s」对上了 %d 个账号，用 id 点名：%s", ref, len(hits), strings.Join(parts, "；")), nil
				}
				if len(hits) == 0 {
					if len(rows) == 0 {
						return fail("工作区里还没有账号"), nil
					}
					parts := []string{}
					for _, a := range rows {
						parts = append(parts, describe(a, tc.AccountID))
					}
					return fail("没有叫「%s」的账号（按 id / handle / 名字精确匹配）。现有：%s", ref, strings.Join(parts, "；")), nil
				}
				target = &hits[0]
			} else {
				for i, a := range rows {
					if a.ID == tc.AccountID {
						target = &rows[i]
						break
					}
				}
				if target == nil {
					return fail("当前账号不存在，用 account 点名一条"), nil
				}
			}
			var nameP, handleP, platformP *string
			if v, ok := args["name"].(string); ok && strings.TrimSpace(v) != "" {
				s := strings.TrimSpace(v)
				nameP = &s
			}
			if v, ok := args["handle"].(string); ok {
				s := strings.TrimPrefix(strings.TrimSpace(v), "@")
				handleP = &s
			}
			if v := Str(args, "platform"); v != "" {
				p := ResolvePlatformKey(v)
				if p == "" {
					return fail("平台认不出（收到「%s」）。可用：%s", v, strings.Join(platformKeys, "/")), nil
				}
				platformP = &p
			}
			if nameP == nil && handleP == nil && platformP == nil {
				return fail("没说要改什么：name / handle / platform 至少传一个"), nil
			}
			row, err := d.UpdateAgentAccount(ctx, tc.WorkspaceID, target.ID, nameP, handleP, platformP)
			if err != nil {
				return fail("%v", err), nil
			}
			if row == nil {
				return fail("没有这个账号"), nil
			}
			return Result{OK: true, Data: map[string]any{"id": row.ID, "name": row.Name, "platform": row.Platform}, Summary: "已修改：" + describe(*row, tc.AccountID)}, nil
		}))
}

var gapNeedRe = regexp.MustCompile(`^\s*$`)

// RegisterGapAuthor 注册 report_capability_gap 与 tools-author 的 2 个。
func RegisterGapAuthor(r *Registry, b Backend) {
	d := b.Data
	r.Register(spec("report_capability_gap", "报告能力缺口", "content.view", false, false, false, 0,
		"做不到一件事时用它把缺口记下来：need=用户想要什么，missing=缺哪个能力。不落表，靠执行流水留痕。",
		`{"type":"object","properties":{"need":{"type":"string"},"missing":{"type":"string"}},"required":["need","missing"]}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			need, missing := Str(args, "need"), Str(args, "missing")
			if gapNeedRe.MatchString(need) || missing == "" {
				return fail("need 与 missing 都要填：用户想要什么、缺哪个能力"), nil
			}
			return Result{OK: true, Data: map[string]any{"need": need, "missing": missing},
				Summary: fmt.Sprintf("已记下这个缺口：想要「%s」，缺「%s」。请如实告诉用户现在做不到、已经记下来了。", need, missing)}, nil
		}))
	r.Register(spec("author_tool", "给自己起草一个新工具", "content.create", true, false, false, 0,
		"用现有内置工具拼一个新工具（一段 JS：async function main(args, sdk)，sdk.tools.call(name, args) 只能调 uses 里声明的工具）。起草后只是草稿，用户启用后下次才能用。",
		`{"type":"object","properties":{"name":{"type":"string"},"label":{"type":"string"},"description":{"type":"string"},"params":{"type":"object"},"uses":{"type":"array","items":{"type":"string"}},"code":{"type":"string"}},"required":["name","label","description","uses","code"]}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			name, label := Str(args, "name"), Str(args, "label")
			if !regexp.MustCompile(`^[a-z][a-z0-9_]{1,40}$`).MatchString(name) {
				return fail("工具名要是 snake_case（小写字母开头，只用小写/数字/下划线）"), nil
			}
			if label == "" || len([]rune(label)) > 30 {
				return fail("给人看的名字要有，且不超过 30 字"), nil
			}
			code := ""
			if v, ok := args["code"].(string); ok {
				code = v
			}
			if !strings.Contains(code, "main") {
				return fail("代码里必须定义 async function main(args, sdk)"), nil
			}
			uses := []string{}
			write, costly, contract := false, false, false
			if arr, ok := args["uses"].([]any); ok {
				for _, v := range arr {
					s, _ := v.(string)
					if s == "" {
						continue
					}
					uses = append(uses, s)
					if sp, ok := r.Get(s); ok {
						write = write || sp.Write
						costly = costly || sp.Costly
						contract = contract || sp.Contract
					}
				}
			}
			params := `{"type":"object","properties":{}}`
			if pv, ok := args["params"]; ok {
				if bts, err := json.Marshal(pv); err == nil {
					params = string(bts)
				}
			}
			usesJSON, _ := json.Marshal(uses)
			id, err := d.CreateAgentAiTool(ctx, store.AgentAiToolDraft{
				TenantID: tc.TenantID, WorkspaceID: tc.WorkspaceID, Name: name, Label: label,
				Description: trunc(Str(args, "description"), 300), Params: params, Uses: string(usesJSON), Code: code,
				Write: write, Costly: costly, Contract: contract, CreatedBy: tc.MemberID, AuthoredByRunID: tc.RunID,
			})
			if err != nil {
				return fail("起草失败：%v", err), nil
			}
			return Result{OK: true, Data: map[string]any{"id": id, "name": name, "status": "draft"},
				Summary: fmt.Sprintf("已起草工具「%s」（%s），状态是草稿。这一次还用不上它：请告诉用户到「技能 · 连接器 → AI 自写的工具」看一眼代码并启用，之后再派同类任务就能直接调。", label, name)}, nil
		}))
	r.Register(spec("list_ai_tools", "查自写的工具", "content.view", false, false, false, 0,
		"列出这个工作区 AI 自写的工具（草稿/已启用/已停用）。",
		`{"type":"object","properties":{}}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			rows, err := d.ListAgentAiTools(ctx, tc.WorkspaceID)
			if err != nil {
				return fail("%v", err), nil
			}
			out := []map[string]any{}
			for _, t := range rows {
				var uses any
				_ = json.Unmarshal([]byte(t.Uses), &uses)
				out = append(out, map[string]any{"id": t.ID, "name": t.Name, "label": t.Label, "status": t.Status, "uses": uses, "usedCount": t.UsedCount, "lastError": t.LastError})
			}
			return Result{OK: true, Data: out, Summary: fmt.Sprintf("%d 个自写工具", len(out))}, nil
		}))
}

// RegisterInsight 注册 tools-insight 的 6 个（search_past_runs 已迁，其余依赖未迁分析引擎明确不可用）。
func RegisterInsight(r *Registry, b Backend) {
	r.Register(hooked(b, "account_performance", "查我的作品表现", "content.view", false, false, false, 0,
		"当前账号最近发布作品的数据表现（播放/点赞/评论等）。",
		"作品指标的权威口径（authoritativeMetrics：发布记录与快照的来源优先级合并）尚未迁入 Go"))
	r.Register(hooked(b, "work_metrics", "查单条作品的详细数据", "content.view", false, false, false, 0,
		"查一条作品的完整指标与逐日变化。先用 account_performance 拿 publishId。",
		"作品指标的权威口径（authoritativeMetrics）尚未迁入 Go"))
	r.Register(hooked(b, "list_comments", "看读者原声", "content.view", false, false, false, 0,
		"读者在评论区说了什么：总条数、分类占比、反复被提到的话题（带例句）。",
		"读者原声聚合（readerVoice：评论分类与话题提取）尚未迁入 Go"))
	r.Register(hooked(b, "genes_summary", "看爆款基因", "content.view", false, false, false, 0,
		"这个账号什么形状的内容跑得动：近 180 天已发布内容按来源/平台/时段/切入角算胜率。",
		"爆款基因画像（loadGeneProfile）尚未迁入 Go"))
	r.Register(hooked(b, "algorithm_hint", "看平台算法诊断", "content.view", false, false, false, 0,
		"按某个平台的第一权重信号，对照这个账号的真实基线给出 good/warn/bad 诊断与改法。",
		"平台算法诊断（buildBaseline/diagnose 规则集）尚未迁入 Go"))
	r.Register(spec("search_past_runs", "翻过去的执行记录", "content.view", false, false, false, 0,
		"在这个工作区过去的 AI 执行记录里按关键词找：以前做过没有、当时的结果是什么、踩过什么坑。返回原文片段，不是摘要。",
		`{"type":"object","properties":{"query":{"type":"string"},"limit":{"type":"number"}},"required":["query"]}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			q := Str(args, "query")
			if len([]rune(q)) < 2 || len([]rune(q)) > 40 {
				return fail("关键词要 2~40 字"), nil
			}
			if b.Runs == nil {
				return Result{OK: false, Error: "tool_unavailable: 执行记录 store 未注入", Summary: "查不了"}, nil
			}
			limit := IntArg(args, "limit", 8, 1, 8)
			runs, err := b.Runs.ListAgentRuns(ctx, tc.WorkspaceID, 200)
			if err != nil {
				return fail("%v", err), nil
			}
			lq := strings.ToLower(q)
			out := []map[string]any{}
			for _, run := range runs {
				if run.ID == tc.RunID {
					continue
				}
				steps, _ := b.Runs.ListAgentSteps(ctx, run.ID)
				for _, s := range steps {
					text := s.Result
					if text == "" {
						text = s.Args
					}
					if !strings.Contains(strings.ToLower(text), lq) && !strings.Contains(strings.ToLower(run.Goal), lq) {
						continue
					}
					out = append(out, map[string]any{"runId": run.ID, "goal": run.Goal, "status": run.Status, "tool": s.Tool, "片段": snippetAround(text, q)})
					break
				}
				if len(out) >= limit {
					break
				}
			}
			summary := fmt.Sprintf("过去的执行记录里找到 %d 条相关的", len(out))
			if len(out) == 0 {
				summary = "过去的执行记录里没找到相关的（没做过，或关键词对不上）"
			}
			return Result{OK: true, Data: out, Summary: summary}, nil
		}))
}

// snippetAround 对位 snippetAround：命中词前后各 120 字。
func snippetAround(text, q string) string {
	const radius = 120
	r := []rune(text)
	lq := strings.ToLower(text)
	i := strings.Index(lq, strings.ToLower(q))
	if i < 0 {
		if len(r) > radius*2 {
			return string(r[:radius*2])
		}
		return text
	}
	// i 是字节下标，转 rune 下标近似（中文场景字节/字符比例固定偏移可接受，片段用途）
	byteIdx := i
	runeIdx := len([]rune(text[:byteIdx]))
	from := runeIdx - radius
	if from < 0 {
		from = 0
	}
	to := runeIdx + len([]rune(q)) + radius
	if to > len(r) {
		to = len(r)
	}
	prefix, suffix := "", ""
	if from > 0 {
		prefix = "…"
	}
	if to < len(r) {
		suffix = "…"
	}
	return prefix + string(r[from:to]) + suffix
}

// RegisterLocal 注册 tools-local 的 9 个 + operate_browser（本机/浏览器执行器依赖，明确不可用；list_recipes 已迁）。
func RegisterLocal(r *Registry, b Backend) {
	d := b.Data
	r.Register(hooked(b, "run_shell", "在本机跑命令", "content.create", true, false, false, 0,
		"在用户本机的工作目录里跑一条 shell 命令。",
		"本机 shell 执行器（桌面客户端通道）尚未迁入 Go"))
	r.Register(hooked(b, "read_file", "读本机文件", "content.view", false, false, false, 0,
		"读用户本机工作目录里的一个文件。",
		"本机文件执行器（桌面客户端通道）尚未迁入 Go"))
	r.Register(hooked(b, "write_file", "写本机文件", "content.create", true, false, false, 0,
		"往用户本机工作目录写一个文件。",
		"本机文件执行器（桌面客户端通道）尚未迁入 Go"))
	r.Register(hooked(b, "list_dir", "看本机目录", "content.view", false, false, false, 0,
		"列用户本机工作目录里的文件。",
		"本机文件执行器（桌面客户端通道）尚未迁入 Go"))
	r.Register(hooked(b, "create_recipe", "新建采集配方", "content.create", true, false, false, 0,
		"为一个网站建立采集配方：给网址和想抓的字段，之后由浏览器插件学会怎么取。",
		"建配方前的站点合规核查（vetOrigin：黑名单+robots 真读）涉及真实外呼，尚未迁入 Go"))
	r.Register(spec("list_recipes", "看采集配方", "content.view", false, false, false, 0,
		"列出这个工作区已有的任意站点采集配方，以及它们现在能不能用。",
		`{"type":"object","properties":{}}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			rows, err := d.ListAgentRecipes(ctx, tc.WorkspaceID)
			if err != nil {
				return fail("%v", err), nil
			}
			label := map[string]string{"learning": "还没学会", "active": "能用", "broken": "抓不到了，等重学"}
			out := []map[string]any{}
			parts := []string{}
			for _, x := range rows {
				st := label[x.Status]
				if st == "" {
					st = x.Status
				}
				out = append(out, map[string]any{"id": x.ID, "name": x.Name, "origin": x.Origin, "status": x.Status})
				parts = append(parts, fmt.Sprintf("%s（%s）· %s", x.Name, x.Origin, st))
			}
			summary := strings.Join(parts, "\n")
			if len(out) == 0 {
				summary = "还没有任意站点配方"
			}
			return Result{OK: true, Data: out, Summary: summary}, nil
		}))
	r.Register(hooked(b, "browse_local", "用本机浏览器打开", "content.view", false, false, false, 0,
		"用这台电脑上已经开着的 Chrome 打开一个网址并读取内容。",
		"本机浏览器驱动（CDP 通道）尚未迁入 Go"))
	r.Register(hooked(b, "record_ai_citation", "记一次 AI 引用回执", "content.create", true, false, false, 0,
		"读一页 AI 的回答，看它引用了哪些内容，其中有没有用户自己发过的。",
		"本机浏览器驱动（CDP 通道）尚未迁入 Go"))
	r.Register(hooked(b, "export_scrape_script", "导出采集脚本", "content.create", true, false, false, 0,
		"把一个已学会的采集配方导出成一份能独立运行的脚本，写到本机工作目录里。",
		"本机文件执行器（桌面客户端通道）尚未迁入 Go"))
	r.Register(hooked(b, "operate_browser", "在你的浏览器里操作页面", "content.create", true, false, false, 0,
		"在用户已登录的浏览器里点、填、翻页完成一个操作。",
		"浏览器操作执行器（插件/CDP 通道）尚未迁入 Go"))
}

// BuildRegistry 组装全量 53 个工具的注册表（顺序按 TS 文件组：core→content→produce→planning→ledger→account→gap/author→insight→local/operate）。
func BuildRegistry(b Backend) *Registry {
	r := NewRegistry()
	RegisterCore(r, b)
	RegisterContent(r, b)
	RegisterProduce(r, b)
	RegisterPlanning(r, b)
	RegisterLedger(r, b)
	RegisterAccount(r, b)
	RegisterGapAuthor(r, b)
	RegisterInsight(r, b)
	RegisterLocal(r, b)
	return r
}
