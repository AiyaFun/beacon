package agenttools

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
)

// Backend 是注册表的依赖面：已迁 store + 可选的引擎注入（nil 即对应工具明确不可用）。
type Backend struct {
	Data      store.AgentData
	Runs      store.AgentRunStore
	Workflows store.WorkflowsStore // draft_workflow 落库；nil 不可用
	// ChildRunner 派自主型智能体（起子运行并同步跑到终态/挂起）；nil 时 run_agent 对自主型也不可用。
	ChildRunner func(ctx context.Context, tc Context, tpl store.AgentTemplateRow, goal, draftID string) (Result, error)
	// SkillRunner 跑一次技能改写；nil 时 run_skill 不可用（LLM 技能引擎未迁完）。
	SkillRunner func(ctx context.Context, tc Context, skillID, draftID string) (Result, error)
	// SchedulerEnabled 对位 backgroundSchedulerRuns：后台定时没在跑时 draft_schedule 如实拒绝。
	SchedulerEnabled bool
	// 批3 通道（nil = 对应工具回带具体卡点的 tool_unavailable，绝不笼统糊弄）：
	LLMComplete     func(ctx context.Context, tc Context, system, user string) (string, error)
	Crawler         func(ctx context.Context, tc Context, competitorID string) (Result, error)
	ClipURL         func(ctx context.Context, tc Context, url string) (Result, error)
	ImageGen        func(ctx context.Context, tc Context, prompt string) (Result, error)
	BrowserDispatch func(ctx context.Context, tc Context, args map[string]any) (Result, error)
	Metrics         func(ctx context.Context, tc Context) ([]PublishMetric, error)
	RecipeVet       func(ctx context.Context, tc Context, args map[string]any) (Result, error)
	Local           *LocalExecutor
	// OpSessions 浏览器操作中继（页面 relay）；组装后 operate_browser 优先走本路（与 TS 一致），未组装走本机执行器旧路。
	OpSessions   store.OpSessionStore
	HasCollector func(ctx context.Context, workspaceID string) (bool, error)
}

func spec(name, label, action string, write, costly, contract bool, timeoutMs int, desc, params string, run func(context.Context, Context, map[string]any) (Result, error)) Spec {
	return Spec{Name: name, Label: label, Action: action, Write: write, Costly: costly, Contract: contract, TimeoutMs: timeoutMs,
		Def: Def(name, desc, params), Run: run}
}

var platformNames = map[string]string{
	"douyin": "抖音", "xiaohongshu": "小红书", "wechat": "公众号", "bilibili": "B站", "shipinhao": "视频号",
	"x": "X", "youtube": "YouTube", "tiktok": "TikTok", "weibo": "微博", "zhihu": "知乎", "toutiao": "头条号",
	"baijiahao": "百家号", "kuaishou": "快手", "multi": "多平台",
}

var platformKeys = []string{"douyin", "xiaohongshu", "wechat", "bilibili", "shipinhao", "x", "youtube", "tiktok", "weibo", "zhihu", "toutiao", "baijiahao", "kuaishou"}

// ResolvePlatformKey 认平台：key 或中文名，认不出返回空（绝不猜）。
func ResolvePlatformKey(input string) string {
	s := strings.ToLower(strings.TrimSpace(input))
	if s == "" {
		return ""
	}
	for _, k := range platformKeys {
		if k == s {
			return k
		}
	}
	for k, name := range platformNames {
		if strings.ToLower(name) == s {
			return k
		}
	}
	return ""
}

func platformName(k string) string {
	if n, ok := platformNames[k]; ok {
		return n
	}
	return k
}

// RegisterCore 注册 tools.ts 的 16 个（可迁的迁、依赖外部/引擎的明确不可用）。
func RegisterCore(r *Registry, b Backend) {
	d := b.Data
	r.Register(spec("list_topics", "查选题", "content.view", false, false, false, 0,
		"列出当前账号的选题（按总分从高到低）。用于回答「我今天写什么」「有哪些推荐选题」。",
		`{"type":"object","properties":{"state":{"type":"string"},"limit":{"type":"number"}}}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			rows, err := d.ListAgentTopics(ctx, tc.AccountID, Str(args, "state"), IntArg(args, "limit", 10, 1, 30))
			if err != nil {
				return fail("%v", err), nil
			}
			out := []map[string]any{}
			for _, t := range rows {
				out = append(out, map[string]any{"id": t.ID, "title": t.Title, "angle": t.Angle, "totalScore": t.TotalScore, "state": t.State, "mocked": t.Mocked})
			}
			summary := fmt.Sprintf("%d 条选题", len(out))
			if len(out) == 0 {
				summary = "这个账号还没有选题"
			}
			return Result{OK: true, Data: out, Summary: summary}, nil
		}))
	r.Register(spec("list_drafts", "查草稿", "content.view", false, false, false, 0,
		"列出当前账号的草稿。返回 id / 标题 / 平台 / 状态，id 可用于 read_draft。",
		`{"type":"object","properties":{"status":{"type":"string"},"limit":{"type":"number"}}}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			rows, err := d.ListAgentDrafts(ctx, tc.WorkspaceID, IntArg(args, "limit", 10, 1, 30))
			if err != nil {
				return fail("%v", err), nil
			}
			status := Str(args, "status")
			out := []map[string]any{}
			for _, x := range rows {
				if x.AccountID != tc.AccountID || (status != "" && x.Status != status) {
					continue
				}
				out = append(out, map[string]any{"id": x.ID, "title": x.Title, "platform": x.Platform, "status": x.Status, "updatedAt": x.UpdatedAt.Format(time.RFC3339)})
			}
			summary := fmt.Sprintf("%d 篇草稿", len(out))
			if len(out) == 0 {
				summary = "还没有草稿"
			}
			return Result{OK: true, Data: out, Summary: summary}, nil
		}))
	r.Register(spec("read_draft", "读草稿正文", "content.view", false, false, false, 0,
		"读取一篇草稿的最新版本正文。先用 list_drafts 拿 id。",
		`{"type":"object","properties":{"draftId":{"type":"string"}},"required":["draftId"]}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			id := Str(args, "draftId")
			draft, err := d.GetAgentDraft(ctx, tc.WorkspaceID, id)
			if err != nil {
				return fail("%v", err), nil
			}
			if draft == nil {
				return fail("草稿不存在或不属于当前工作区"), nil
			}
			content := trunc(draft.Content, 4000)
			summary := fmt.Sprintf("《%s》还没有正文", draft.Title)
			if draft.Content != "" {
				summary = fmt.Sprintf("《%s》正文 %d 字", draft.Title, len([]rune(draft.Content)))
			}
			return Result{OK: true, Data: map[string]any{"id": draft.ID, "title": draft.Title, "platform": draft.Platform, "status": draft.Status, "content": content, "hasContent": draft.Content != ""}, Summary: summary}, nil
		}))
	r.Register(spec("list_hot", "查热榜", "content.view", false, false, false, 0,
		"查看各平台实时热榜条目。用于「现在有什么热点」。返回条目会标出是否为示例数据。",
		`{"type":"object","properties":{"source":{"type":"string"},"limit":{"type":"number"}}}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			rows, err := d.ListAgentHot(ctx, IntArg(args, "limit", 10, 1, 30))
			if err != nil {
				return fail("%v", err), nil
			}
			source := Str(args, "source")
			out := []map[string]any{}
			hasMock := false
			for _, h := range rows {
				if source != "" && h.Source != source {
					continue
				}
				if h.IsMock {
					hasMock = true
				}
				out = append(out, map[string]any{"title": h.Title, "source": h.Source, "rank": h.Rank, "isMock": h.IsMock})
			}
			summary := "当前没有热榜数据"
			if len(out) > 0 {
				summary = fmt.Sprintf("%d 条热榜", len(out))
				if hasMock {
					summary += "（含示例数据）"
				}
			}
			return Result{OK: true, Data: out, Summary: summary}, nil
		}))
	r.Register(spec("list_competitors", "查对标账号", "content.view", false, false, false, 0,
		"列出本工作区正在监控的对标（竞对）账号。",
		`{"type":"object","properties":{"limit":{"type":"number"}}}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			rows, err := d.ListAgentCompetitors(ctx, tc.WorkspaceID)
			if err != nil {
				return fail("%v", err), nil
			}
			limit := IntArg(args, "limit", 20, 1, 50)
			out := []map[string]any{}
			for i, c := range rows {
				if i >= limit {
					break
				}
				out = append(out, map[string]any{"id": c.CompetitorID, "name": c.Name, "platform": c.Platform, "handle": c.Handle, "platformName": platformName(c.Platform)})
			}
			summary := fmt.Sprintf("%d 个对标账号", len(out))
			if len(out) == 0 {
				summary = "还没有添加对标账号"
			}
			return Result{OK: true, Data: out, Summary: summary}, nil
		}))
	r.Register(spec("create_draft", "新建草稿", "content.create", true, false, false, 0,
		"创建一篇草稿。如果提供 content 就一并写入第一版正文（会标记为 AI 生成）。",
		`{"type":"object","properties":{"title":{"type":"string"},"platform":{"type":"string"},"content":{"type":"string"}},"required":["title","platform"]}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			title := trunc(Str(args, "title"), 60)
			if title == "" {
				return fail("标题是空的"), nil
			}
			platform := Str(args, "platform")
			if platform == "" {
				platform = "douyin"
			}
			id, err := d.CreateAgentDraft(ctx, tc.WorkspaceID, tc.AccountID, title, platform, Str(args, "content"))
			if err != nil {
				return fail("%v", err), nil
			}
			return Result{OK: true, Data: map[string]any{"draftId": id}, Summary: fmt.Sprintf("已创建草稿《%s》", title),
				Artifacts: []Artifact{{Kind: "draft", RefID: id, Label: "新建草稿《" + title + "》"}}}, nil
		}))
	r.Register(spec("add_competitor", "添加对标账号", "competitor.manage", true, false, false, 0,
		"把一个对标账号加入监控列表。需要该账号的主页链接。",
		`{"type":"object","properties":{"url":{"type":"string"},"label":{"type":"string"}},"required":["url"]}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			parsed := ParseCompetitorURL(Str(args, "url"))
			if parsed == nil {
				return fail("这个链接认不出是哪个平台的哪个账号"), nil
			}
			_, err := d.AddAgentCompetitor(ctx, tc.WorkspaceID, parsed.Platform, parsed.Handle, parsed.Handle, Str(args, "label"))
			if err != nil {
				return fail("%v", err), nil
			}
			return Result{OK: true, Data: map[string]any{"platform": parsed.Platform, "handle": parsed.Handle},
				Summary: fmt.Sprintf("已监控 %s 的 %s", platformName(parsed.Platform), parsed.Handle)}, nil
		}))
	r.Register(hooked(b, "collect_competitor", "采集对标账号", "competitor.manage", true, true, false, 5*60_000,
		"立即抓取一个对标账号的最新公开作品数据。先用 list_competitors 拿 id。",
		"真实采集依赖平台抓取引擎（crawlOneCompetitor）尚未迁入 Go"))
	r.Register(hooked(b, "generate_topics", "生成选题推荐", "topic.manage", true, true, false, 5*60_000,
		"按账号人设与当前热点，跑一轮选题推荐（会调用 AI，消耗额度）。",
		"选题推荐管线（采集+打分+LLM 精排）尚未迁入 Go"))
	r.Register(spec("list_agents", "看有哪些智能体", "content.view", false, false, false, 0,
		"列出本团队已安装的智能体（工作流模板）：id、名字、职责说明、共几步、以及跑之前需要先有什么（needsFirst）。",
		`{"type":"object","properties":{}}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			rows, err := d.ListAgentTemplates(ctx, tc.TenantID)
			if err != nil {
				return fail("%v", err), nil
			}
			out := []map[string]any{}
			for _, t := range rows {
				if !t.Installed {
					continue
				}
				duty := t.Persona
				if duty == "" {
					duty = "（未填写职责说明）"
				}
				row := map[string]any{"id": t.ID, "name": t.Emoji + " " + t.Name, "duty": duty, "needsFirst": nil}
				if t.Requires != "" {
					row["needsFirst"] = t.Requires
				}
				if isAutonomous(t.Mode) {
					row["形态"] = "自主（给它目标，自己安排怎么做）"
				} else {
					row["形态"] = "流水线（步骤定死）"
					row["steps"] = t.Steps
				}
				out = append(out, row)
			}
			summary := fmt.Sprintf("已装 %d 个智能体", len(out))
			if len(out) == 0 {
				summary = "这个团队还没装任何智能体，去「智能体」页安装"
			}
			return Result{OK: true, Data: out, Summary: summary}, nil
		}))
	r.Register(spec("run_agent", "派智能体干活", "content.create", true, true, false, 20*60_000,
		"派一个智能体（工作流模板）从头跑到尾。要先用 list_agents 拿到 id。发布只建计划不会真的发出去。",
		`{"type":"object","properties":{"agent_id":{"type":"string"},"draft_id":{"type":"string"},"goal":{"type":"string"}},"required":["agent_id"]}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			id := Str(args, "agent_id")
			if id == "" {
				return fail("要先说清楚派哪个智能体（先调 list_agents）"), nil
			}
			tpl, err := d.GetAgentTemplate(ctx, tc.TenantID, id)
			if err != nil {
				return fail("%v", err), nil
			}
			if tpl == nil {
				return fail("这个智能体不存在或已停用"), nil
			}
			if !isAutonomous(tpl.Mode) {
				return fail("流水线型智能体引擎（WorkflowRun 执行与叫醒）尚未迁入 Go，这条派不出去"), nil
			}
			if tc.ParentRunID != "" {
				return fail("嵌套只许一层：子运行里不能再派自主智能体"), nil
			}
			if b.ChildRunner == nil {
				return Result{OK: false, Error: "tool_unavailable: 子运行执行环未注入", Summary: "派不出去"}, nil
			}
			goal := Str(args, "goal")
			if goal == "" {
				goal = "按你的职责做这件事：" + firstNonEmpty(tpl.Persona, tpl.Name)
			}
			return b.ChildRunner(ctx, tc, *tpl, goal, Str(args, "draft_id"))
		}))
	r.Register(spec("list_skills", "看有哪些技能", "content.view", false, false, false, 0,
		"列出本团队已安装的技能：id、名字、目标平台、说明。",
		`{"type":"object","properties":{}}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			rows, err := d.ListAgentSkills(ctx, tc.TenantID)
			if err != nil {
				return fail("%v", err), nil
			}
			out := []map[string]any{}
			for _, k := range rows {
				out = append(out, map[string]any{"id": k.ID, "slug": k.Slug, "name": k.Emoji + " " + k.Name, "platform": k.Platform, "what": k.Description, "outputKind": k.OutputKind})
			}
			summary := fmt.Sprintf("已装 %d 个技能", len(out))
			if len(out) == 0 {
				summary = "这个团队还没装任何技能，去「技能」页装上再用"
			}
			return Result{OK: true, Data: out, Summary: summary}, nil
		}))
	r.Register(spec("run_skill", "跑一个技能", "content.create", true, true, false, 5*60_000,
		"拿一个技能去改写某篇草稿的正文，结果存成这篇草稿的新版本。要先用 list_skills 拿 skill_id、用 list_drafts 拿 draft_id。",
		`{"type":"object","properties":{"skill_id":{"type":"string"},"draft_id":{"type":"string"}},"required":["skill_id","draft_id"]}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			if b.SkillRunner == nil {
				return Result{OK: false, Error: "tool_unavailable: 技能改写引擎（runSkill 的 LLM 生成与版本落库）尚未迁入 Go", Summary: "技能没跑成"}, nil
			}
			skillID, draftID := Str(args, "skill_id"), Str(args, "draft_id")
			if skillID == "" || draftID == "" {
				return fail("要先说清楚用哪个技能、改哪篇草稿（先调 list_skills 与 list_drafts）"), nil
			}
			return b.SkillRunner(ctx, tc, skillID, draftID)
		}))
	r.Register(spec("list_schedules", "看定时计划", "content.view", false, false, false, 0,
		"列出这个工作区已配的定时计划：几点几分、周几、跑哪个智能体、上次跑得怎么样、是否已被自动停用。",
		`{"type":"object","properties":{}}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			rows, err := d.ListAgentSchedules(ctx, tc.WorkspaceID)
			if err != nil {
				return fail("%v", err), nil
			}
			out := []map[string]any{}
			for _, s := range rows {
				agent := s.TemplateName
				if agent == "" && s.TargetKind == "task" {
					agent = "一键任务"
				}
				note := any(nil)
				if !s.Enabled && s.FailStreak > 0 {
					note = fmt.Sprintf("连续失败 %d 次已被自动停用", s.FailStreak)
				} else if s.LastError != nil {
					note = *s.LastError
				} else if s.LastStatus != nil {
					note = *s.LastStatus
				}
				out = append(out, map[string]any{"id": s.ID, "agent": agent, "when": ScheduleWhen(ParseWeekdays(s.Weekdays), s.AtHour, s.AtMinute) + "（北京时间）", "enabled": s.Enabled, "note": note})
			}
			summary := fmt.Sprintf("%d 条定时计划", len(out))
			if len(out) == 0 {
				summary = "还没有定时计划（要配的话去「定时任务」页）"
			}
			return Result{OK: true, Data: out, Summary: summary}, nil
		}))
	r.Register(hooked(b, "dispatch_browser_task", "派活给浏览器插件", "competitor.manage", true, false, false, 8*60_000,
		"把服务端做不了的活排给浏览器插件（进创作后台读数、在竞对主页翻作品）。",
		"浏览器任务的派发后叫醒链（BrowserTask 回执→wake）尚未在 Go 侧闭环，派出去会醒不来"))
	r.Register(spec("list_browser_tasks", "看派给浏览器的活", "content.view", false, false, false, 0,
		"看最近派给插件的活跑到哪了：pending=还没被领走、claimed=插件正在做、done=做完了、failed=失败、expired=超过有效期。",
		`{"type":"object","properties":{}}`,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			rows, err := d.ListAgentBrowserTasks(ctx, tc.WorkspaceID, 10)
			if err != nil {
				return fail("%v", err), nil
			}
			out := []map[string]any{}
			for _, t := range rows {
				note := any(nil)
				if t.Result != nil {
					note = *t.Result
				} else if t.Error != nil {
					note = *t.Error
				}
				out = append(out, map[string]any{"id": t.ID, "what": t.Kind, "status": t.Status, "note": note, "at": t.CreatedAt.Format("2006-01-02 15:04")})
			}
			summary := fmt.Sprintf("最近 %d 个浏览器任务", len(out))
			if len(out) == 0 {
				summary = "还没派过浏览器任务"
			}
			return Result{OK: true, Data: out, Summary: summary}, nil
		}))
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// isAutonomous 对位 isAutonomous（mode 自主型判定）。
func isAutonomous(mode string) bool {
	return mode == "autonomous" || mode == "agent"
}

// ParseWeekdays 解析 JSON 数字数组（坏数据当每天）。
func ParseWeekdays(s string) []int {
	var out []int
	_ = json.Unmarshal([]byte(s), &out)
	return out
}

var weekdayNames = []string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}

// ScheduleWhen 对位 scheduleWhen 的人话（空=每天）。
func ScheduleWhen(weekdays []int, hour, minute int) string {
	at := fmt.Sprintf("%02d:%02d", hour, minute)
	if len(weekdays) == 0 {
		return "每天 " + at
	}
	parts := []string{}
	for _, d := range weekdays {
		if d >= 0 && d <= 6 {
			parts = append(parts, weekdayNames[d])
		}
	}
	return strings.Join(parts, "、") + " " + at
}

// ── 竞对主页 URL 解析（对位 lib/competitor-url.ts，认不出返回 nil 绝不猜）──

type ParsedCompetitor struct {
	Platform string
	Handle   string
}

var xReserved = map[string]bool{"home": true, "search": true, "explore": true, "notifications": true, "messages": true, "i": true, "settings": true, "compose": true, "hashtag": true, "about": true, "tos": true, "privacy": true}

func safeDecode(s string) string {
	if v, err := decodeURIComponent(s); err == nil {
		return v
	}
	return s
}

var pctRe = regexp.MustCompile(`%[0-9A-Fa-f]{2}`)

func decodeURIComponent(s string) (string, error) {
	// 与 decodeURIComponent 口径近似：非法百分号序列报错由调用方原样回退。
	out := pctRe.ReplaceAllStringFunc(s, func(m string) string {
		var b int
		_, err := fmt.Sscanf(m[1:], "%02x", &b)
		if err != nil {
			return m
		}
		return string([]byte{byte(b)})
	})
	// 多字节 UTF-8 的 %XX 序列需整段解码，上面的逐字节替换对 ASCII 正确、对中文 handle 靠 rune 重组：
	raw, err := percentDecodeBytes(s)
	if err != nil {
		return out, err
	}
	return string(raw), nil
}

func percentDecodeBytes(s string) ([]byte, error) {
	out := []byte{}
	for i := 0; i < len(s); i++ {
		if s[i] == '%' {
			if i+2 >= len(s) {
				return nil, fmt.Errorf("bad percent")
			}
			var b int
			if _, err := fmt.Sscanf(s[i+1:i+3], "%02x", &b); err != nil {
				return nil, err
			}
			out = append(out, byte(b))
			i += 2
			continue
		}
		out = append(out, s[i])
	}
	return out, nil
}

// ParseCompetitorURL 从主页链接解析 (platform, handle)。
func ParseCompetitorURL(input string) *ParsedCompetitor {
	raw := strings.TrimSpace(input)
	if raw == "" {
		return nil
	}
	if !strings.HasPrefix(strings.ToLower(raw), "http://") && !strings.HasPrefix(strings.ToLower(raw), "https://") {
		raw = "https://" + raw
	}
	// 手工拆 host/path/query（避免 net/url 对中文 handle 的额外编码差异）。
	rest := raw
	if i := strings.Index(rest, "://"); i >= 0 {
		rest = rest[i+3:]
	}
	hostPath := rest
	query := ""
	if i := strings.Index(rest, "?"); i >= 0 {
		hostPath = rest[:i]
		query = rest[i+1:]
	}
	parts := strings.SplitN(hostPath, "/", 2)
	host := strings.ToLower(strings.TrimPrefix(parts[0], "www."))
	path := ""
	if len(parts) == 2 {
		path = parts[1]
	}
	segs := []string{}
	for _, s := range strings.Split(path, "/") {
		if s != "" {
			segs = append(segs, s)
		}
	}
	seg := func(i int) string {
		if i < len(segs) {
			return segs[i]
		}
		return ""
	}
	isDigits := func(s string) bool {
		if s == "" {
			return false
		}
		for _, c := range s {
			if c < '0' || c > '9' {
				return false
			}
		}
		return true
	}
	switch {
	case host == "bilibili.com" || strings.HasSuffix(host, ".bilibili.com"):
		if strings.HasPrefix(host, "space.") && isDigits(seg(0)) {
			return &ParsedCompetitor{"bilibili", seg(0)}
		}
		if seg(0) == "space" && isDigits(seg(1)) {
			return &ParsedCompetitor{"bilibili", seg(1)}
		}
		for _, s := range segs {
			if isDigits(s) {
				return &ParsedCompetitor{"bilibili", s}
			}
		}
		return nil
	case host == "douyin.com" || strings.HasSuffix(host, ".douyin.com"):
		for i, s := range segs {
			if s == "user" && seg(i+1) != "" {
				return &ParsedCompetitor{"douyin", safeDecode(seg(i + 1))}
			}
		}
		return nil
	case host == "xiaohongshu.com" || strings.HasSuffix(host, ".xiaohongshu.com"):
		for i, s := range segs {
			if s == "profile" && seg(i+1) != "" {
				return &ParsedCompetitor{"xiaohongshu", seg(i + 1)}
			}
		}
		return nil
	case host == "youtube.com" || strings.HasSuffix(host, ".youtube.com"):
		if strings.HasPrefix(seg(0), "@") {
			return &ParsedCompetitor{"youtube", safeDecode(seg(0))}
		}
		if (seg(0) == "channel" || seg(0) == "user" || seg(0) == "c") && seg(1) != "" {
			return &ParsedCompetitor{"youtube", safeDecode(seg(1))}
		}
		return nil
	case host == "tiktok.com" || strings.HasSuffix(host, ".tiktok.com"):
		first := seg(0)
		if !strings.HasPrefix(first, "@") {
			return nil
		}
		name := safeDecode(strings.TrimPrefix(first, "@"))
		if name == "" {
			return nil
		}
		return &ParsedCompetitor{"tiktok", name}
	case host == "x.com" || strings.HasSuffix(host, ".x.com") || host == "twitter.com" || strings.HasSuffix(host, ".twitter.com"):
		name := strings.TrimPrefix(seg(0), "@")
		if name == "" || xReserved[strings.ToLower(name)] {
			return nil
		}
		return &ParsedCompetitor{"x", name}
	case host == "weibo.com" || strings.HasSuffix(host, ".weibo.com") || host == "weibo.cn" || strings.HasSuffix(host, ".weibo.cn"):
		if (seg(0) == "u" || seg(0) == "profile") && len(seg(1)) >= 5 && isDigits(seg(1)) {
			return &ParsedCompetitor{"weibo", seg(1)}
		}
		if seg(0) == "n" && seg(1) != "" {
			return &ParsedCompetitor{"weibo", safeDecode(seg(1))}
		}
		if isDigits(seg(0)) && len(seg(0)) >= 5 && seg(1) == "" {
			return &ParsedCompetitor{"weibo", seg(0)}
		}
		return nil
	case host == "kuaishou.com" || strings.HasSuffix(host, ".kuaishou.com"):
		if seg(0) == "profile" && seg(1) != "" {
			return &ParsedCompetitor{"kuaishou", safeDecode(seg(1))}
		}
		return nil
	case host == "zhihu.com" || strings.HasSuffix(host, ".zhihu.com"):
		if (seg(0) == "people" || seg(0) == "org") && seg(1) != "" {
			return &ParsedCompetitor{"zhihu", safeDecode(seg(1))}
		}
		return nil
	case host == "toutiao.com" || strings.HasSuffix(host, ".toutiao.com"):
		for i, s := range segs {
			if s == "token" && seg(0) == "c" && seg(1) == "user" && seg(i+1) != "" {
				return &ParsedCompetitor{"toutiao", seg(i + 1)}
			}
		}
		return nil
	case host == "author.baidu.com":
		if seg(0) == "home" && seg(1) != "" {
			return &ParsedCompetitor{"baijiahao", seg(1)}
		}
		return nil
	case host == "baijiahao.baidu.com":
		if seg(0) == "u" {
			for _, kv := range strings.Split(query, "&") {
				if strings.HasPrefix(kv, "app_id=") && len(kv) > 7 {
					return &ParsedCompetitor{"baijiahao", kv[7:]}
				}
			}
		}
		return nil
	}
	return nil
}

var _ = llm.ToolDef{}
