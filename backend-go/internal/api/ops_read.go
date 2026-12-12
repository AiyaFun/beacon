package api

// ops 域读面（轮9）：对位 TS app/(ops)/ops 七页 + lib/ops/admin.ts。
// 超管闸逐项同口径：成员须 active、演示租户永不放行、库位 platformAdmin 或
// env BEACON_PLATFORM_ADMINS 引导白名单（命中顺手补写回库，失败不挡放行）；
// 非超管一律 404（对位 TS notFound，不暴露后台存在），未登录同样 404。
// 写面（改套餐/封禁/渠道 CRUD/平台配置/规则发布回滚）都是带审计的 TS server action，
// Go 侧未迁，SPA 只读；敏感字段只回有无（HasKey），绝不回密钥内容。

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

const demoTenantID = "demo-tenant-fixed-0001"

var adminActionLabels = map[string]string{
	"tenant.plan": "调整租户套餐", "tenant.suspend": "封禁租户", "tenant.resume": "解封租户",
	"member.platform_admin": "变更平台管理员", "provider.create": "新增平台渠道",
	"provider.update": "修改平台渠道", "provider.delete": "删除平台渠道",
	"setting.update": "修改平台配置", "parser.publish": "发布解析规则", "parser.rollback": "回滚解析规则",
}

func normalizeIdentity(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "@") {
		return strings.ToLower(s)
	}
	s = strings.NewReplacer(" ", "", "-", "").Replace(s)
	s = strings.TrimPrefix(s, "+86")
	s = strings.TrimPrefix(s, "86")
	return s
}

func bootstrapAdmins() []string {
	raw := os.Getenv("BEACON_PLATFORM_ADMINS")
	var out []string
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '，' || r == ';' || r == '；' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
	}) {
		if v := normalizeIdentity(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// requireOpsAdmin 返回 (member, via, ok)；不通过时已写 404。
func (a *App) requireOpsAdmin(w http.ResponseWriter, r *http.Request) (*store.OpsMemberRow, string, bool) {
	notFound := func() (*store.OpsMemberRow, string, bool) {
		httpx.JSON(w, 404, map[string]any{"ok": false, "error": "not found"})
		return nil, "", false
	}
	s, ok := a.requireSessionQuiet(r)
	if !ok {
		return notFound()
	}
	os_, ok := a.Store.(store.OpsReadStore)
	if !ok {
		notMigrated(w, "ops read store")
		return nil, "", false
	}
	m, err := os_.OpsMember(r.Context(), s.MemberID)
	if err != nil || m == nil {
		return notFound()
	}
	if m.Status != "active" {
		return notFound()
	}
	if m.TenantID == demoTenantID {
		return notFound()
	}
	if m.PlatformAdmin {
		return m, "db", true
	}
	list := bootstrapAdmins()
	if len(list) > 0 {
		phone, email := "", ""
		if m.Phone != nil {
			phone = normalizeIdentity(*m.Phone)
		}
		if m.Email != nil {
			email = normalizeIdentity(*m.Email)
		}
		for _, want := range list {
			if (phone != "" && want == phone) || (email != "" && want == email) {
				_ = os_.OpsSetPlatformAdmin(r.Context(), m.ID) // 补写失败不挡放行（同 TS）
				return m, "bootstrap", true
			}
		}
	}
	return notFound()
}

func (a *App) opsStore(w http.ResponseWriter) (store.OpsReadStore, bool) {
	ss, ok := a.Store.(store.OpsReadStore)
	if !ok {
		notMigrated(w, "ops read store")
		return nil, false
	}
	return ss, true
}

func beijingDayStart(t time.Time) time.Time {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	lt := t.In(loc)
	return time.Date(lt.Year(), lt.Month(), lt.Day(), 0, 0, 0, 0, loc)
}

func (a *App) opsOverview(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	m, via, ok := a.requireOpsAdmin(w, r)
	if !ok {
		return
	}
	os_, _ := a.opsStore(w)
	ctx := r.Context()
	now := time.Now()
	dayStart := beijingDayStart(now)
	tenants, _, _ := os_.OpsTenants(ctx, "", 100000)
	suspended := 0
	paid := 0
	for _, t := range tenants {
		if t.Status != "active" {
			suspended++
		}
		if ep, _ := effectivePlan(t.Plan, t.PlanExpiresAt, now); ep != "free" && ep != "trial" {
			paid++
		}
	}
	calls, cost, _, _ := os_.OpsLLMStats(ctx, dayStart)
	failed, _ := os_.OpsFailedJobCount(ctx, dayStart)
	audit, _ := os_.OpsAudit(ctx, "", 8)
	auditList := []any{}
	for _, row := range audit {
		auditList = append(auditList, auditView(row))
	}
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "admin": map[string]any{"memberName": m.Name, "via": via},
		"tenantsTotal": len(tenants), "suspended": suspended, "paidTenants": paid,
		"todayCalls": calls, "todayCostUsd": cost, "todayFailedJobs": failed, "recentAudit": auditList,
	})
}

func auditView(row store.OpsAuditRow) map[string]any {
	label := adminActionLabels[row.Action]
	if label == "" {
		label = row.Action
	}
	var detail any = map[string]any{}
	var dv map[string]any
	if json.Unmarshal([]byte(row.Detail), &dv) == nil && dv != nil {
		detail = dv
	}
	return map[string]any{
		"id": row.ID, "actorName": row.ActorName, "action": row.Action, "actionLabel": label,
		"targetType": row.TargetType, "targetId": row.TargetID, "targetLabel": row.TargetLabel,
		"detail": detail, "createdAt": row.CreatedAt,
	}
}

func (a *App) opsAuditPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if _, _, ok := a.requireOpsAdmin(w, r); !ok {
		return
	}
	os_, _ := a.opsStore(w)
	rows, _ := os_.OpsAudit(r.Context(), strings.TrimSpace(r.URL.Query().Get("action")), 200)
	list := []any{}
	for _, row := range rows {
		list = append(list, auditView(row))
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "logs": list, "actionLabels": adminActionLabels})
}

func (a *App) opsTenantsPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if _, _, ok := a.requireOpsAdmin(w, r); !ok {
		return
	}
	os_, _ := a.opsStore(w)
	ctx := r.Context()
	keyword := strings.TrimSpace(r.URL.Query().Get("q"))
	tenants, total, _ := os_.OpsTenants(ctx, keyword, 50)
	now := time.Now()
	list := []any{}
	for _, t := range tenants {
		members, _ := os_.OpsTenantMembers(ctx, t.ID)
		memList := []any{}
		for _, mb := range members {
			memList = append(memList, map[string]any{
				"id": mb.ID, "name": mb.Name, "phone": mb.Phone, "email": mb.Email, "role": mb.Role,
				"status": mb.Status, "platformAdmin": mb.PlatformAdmin,
			})
		}
		list = append(list, map[string]any{
			"id": t.ID, "name": t.Name, "plan": t.Plan, "effectivePlan": func() string { ep, _ := effectivePlan(t.Plan, t.PlanExpiresAt, now); return ep }(),
			"planExpiresAt": t.PlanExpiresAt, "status": t.Status, "createdAt": t.CreatedAt, "members": memList,
		})
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "tenants": list, "total": total, "keyword": keyword})
}

func (a *App) opsAIPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if _, _, ok := a.requireOpsAdmin(w, r); !ok {
		return
	}
	os_, _ := a.opsStore(w)
	ctx := r.Context()
	now := time.Now()
	dayStart := beijingDayStart(now)
	monthStart := time.Date(now.In(dayStart.Location()).Year(), now.In(dayStart.Location()).Month(), 1, 0, 0, 0, 0, dayStart.Location())
	providers, _ := os_.OpsProviders(ctx)
	provList := []any{}
	for _, p := range providers {
		var routing any = map[string]any{}
		var rv map[string]any
		if json.Unmarshal([]byte(p.Routing), &rv) == nil && rv != nil {
			routing = rv
		}
		provList = append(provList, map[string]any{
			"id": p.ID, "label": p.Label, "vendor": p.Vendor, "baseUrl": p.BaseURL, "model": p.Model,
			"region": p.Region, "routing": routing, "isDefault": p.IsDefault, "enabled": p.Enabled,
			"hasKey": p.HasKey, // 只回有无，绝不回密钥内容
		})
	}
	cfgRaw, _ := os_.OpsPlatformSetting(ctx, "ai.config")
	var cfg map[string]any
	_ = json.Unmarshal([]byte(cfgRaw), &cfg)
	if cfg == nil {
		cfg = map[string]any{"functions": map[string]any{}, "budget": map[string]any{"dailyUsdCap": nil, "monthlyUsdCap": nil}}
	}
	dayCalls, dayCost, dayMocked, _ := os_.OpsLLMStats(ctx, dayStart)
	monthCalls, monthCost, _, _ := os_.OpsLLMStats(ctx, monthStart)
	byFn, _ := os_.OpsLLMGroup(ctx, "fn", monthStart)
	bySource, _ := os_.OpsLLMGroup(ctx, "source", monthStart)
	groupView := func(rows []struct {
		Key   string
		Count int
		Cost  float64
	}) []any {
		out := []any{}
		for _, g := range rows {
			out = append(out, map[string]any{"key": g.Key, "count": g.Count, "costUsd": g.Cost})
		}
		return out
	}
	gaps, _ := os_.OpsGapSteps(ctx, 100)
	gapByTool := map[string]int{}
	gapList := []any{}
	for _, g := range gaps {
		var args map[string]any
		_ = json.Unmarshal([]byte(g.Args), &args)
		tool := ""
		if args != nil {
			if tv, ok := args["tool"].(string); ok {
				tool = tv
			} else if tv, ok := args["suggestedTool"].(string); ok {
				tool = tv
			}
		}
		if tool == "" {
			tool = "（未建议工具名）"
		}
		gapByTool[tool]++
		gapList = append(gapList, map[string]any{"id": g.ID, "goal": g.Goal, "workspaceId": g.WorkspaceID, "tool": tool, "at": g.CreatedAt})
	}
	type kv struct {
		k string
		n int
	}
	var kvs []kv
	for k, n := range gapByTool {
		kvs = append(kvs, kv{k, n})
	}
	sort.Slice(kvs, func(i, j int) bool { return kvs[i].n > kvs[j].n })
	gapSummary := []any{}
	for _, e := range kvs {
		gapSummary = append(gapSummary, map[string]any{"tool": e.k, "count": e.n})
	}
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "providers": provList, "config": cfg,
		"day":   map[string]any{"calls": dayCalls, "costUsd": dayCost, "mocked": dayMocked},
		"month": map[string]any{"calls": monthCalls, "costUsd": monthCost},
		"byFn":  groupView(byFn), "bySource": groupView(bySource),
		"gaps": gapList, "gapByTool": gapSummary,
	})
}

var funnelOrder = []string{"landing_view", "demo_click", "code_sent", "register_ok", "persona_created", "first_recommendation", "download_click", "first_ingest"}

var funnelLabels = map[string]string{
	"landing_view": "看到首页", "demo_click": "点免注册体验", "code_sent": "发验证码", "register_ok": "注册成功",
	"persona_created": "建好人设", "first_recommendation": "首次出推荐", "download_click": "下载点击", "first_ingest": "首次数据回流",
	"pricing_view": "看定价页", "onboarding_done": "完成新手引导", "invite_accept": "接受邀请",
}

func (a *App) opsGrowthPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if _, _, ok := a.requireOpsAdmin(w, r); !ok {
		return
	}
	os_, _ := a.opsStore(w)
	days := 7
	switch r.URL.Query().Get("days") {
	case "30":
		days = 30
	case "1":
		days = 1
	}
	since := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	events, _ := os_.OpsFunnelEvents(r.Context(), since)
	type bucket struct {
		count int
		ids   map[string]bool
	}
	byName := map[string]*bucket{}
	dl := map[string]int{}
	for _, e := range events {
		b, ok := byName[e.Name]
		if !ok {
			b = &bucket{ids: map[string]bool{}}
			byName[e.Name] = b
		}
		b.count++
		id := ""
		if e.VisitorID != nil && *e.VisitorID != "" {
			id = *e.VisitorID
		} else if e.TenantID != nil && *e.TenantID != "" {
			id = "t:" + *e.TenantID
		} else {
			id = "n:" + fmt.Sprintf("%d", b.count)
		}
		b.ids[id] = true
		if e.Name == "download_click" {
			meta := e.Meta
			if meta == "" {
				meta = "(未标)"
			}
			dl[meta]++
		}
	}
	steps := []any{}
	var prev *int
	for _, name := range funnelOrder {
		b := byName[name]
		visitors, count := 0, 0
		if b != nil {
			visitors = len(b.ids)
			count = b.count
		}
		var pct *float64
		if prev != nil && *prev != 0 {
			v := float64(int(float64(visitors)/float64(*prev)*1000+0.5)) / 10
			pct = &v
		}
		steps = append(steps, map[string]any{"name": name, "label": funnelLabels[name], "count": count, "visitors": visitors, "fromPrevPct": pct})
		pv := visitors
		prev = &pv
	}
	downloads := []any{}
	for meta, n := range dl {
		downloads = append(downloads, map[string]any{"meta": meta, "count": n})
	}
	sort.Slice(downloads, func(i, j int) bool {
		return downloads[i].(map[string]any)["count"].(int) > downloads[j].(map[string]any)["count"].(int)
	})
	extras := []any{}
	for _, name := range []string{"pricing_view", "onboarding_done", "invite_accept"} {
		n := 0
		if b := byName[name]; b != nil {
			n = b.count
		}
		extras = append(extras, map[string]any{"name": name, "label": funnelLabels[name], "count": n})
	}
	referrals, _ := os_.OpsReferralCount(r.Context(), since)
	httpx.JSON(w, 200, map[string]any{"ok": true, "days": days, "steps": steps, "downloads": downloads, "extras": extras, "referralSignups": referrals})
}

func (a *App) opsHealthPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if _, _, ok := a.requireOpsAdmin(w, r); !ok {
		return
	}
	os_, _ := a.opsStore(w)
	ctx := r.Context()
	since := time.Now().Add(-7 * 24 * time.Hour)
	failed, _ := os_.OpsJobs(ctx, "failed", since, 30)
	jobList := []any{}
	for _, job := range failed {
		jobList = append(jobList, map[string]any{"id": job.ID, "name": job.Name, "track": job.Track, "detail": job.Detail, "startedAt": job.StartedAt, "finishedAt": job.FinishedAt, "durationMs": job.DurationMs})
	}
	noted, _ := os_.OpsNotedRuns(ctx, since, 50)
	notedList := []any{}
	byPlatform := map[string]int{}
	for _, run := range noted {
		byPlatform[run.Platform]++
		notedList = append(notedList, map[string]any{
			"platform": run.Platform, "targetName": run.TargetName, "channel": run.Channel, "ranAt": run.RanAt,
			"items": run.Items, "note": run.Note, "scope": run.Scope,
		})
	}
	runCount, _ := os_.OpsRunCount(ctx, since)
	hotList, rssOne := a.hotHealthBoard(ctx)
	hotArr := make([]map[string]any, 0, len(hotList))
	for _, h := range hotList {
		hotArr = append(hotArr, map[string]any{"name": h.Name, "kind": h.Kind, "ok": h.OK, "configured": h.Configured, "detail": h.Detail})
	}
	sourceBoard := map[string]any{
		"hot":        hotArr,
		"rsshub":     map[string]any{"name": rssOne.Name, "ok": rssOne.OK, "configured": rssOne.Configured, "detail": rssOne.Detail},
		"competitor": competitorSourceBoard(a.Cfg.RssHubBaseURL),
	}
	cut := beijingDayKey(time.Now().AddDate(0, 0, -30))
	crawlers := map[string]any{"rows": []map[string]any{}, "note": "爬虫命中行暂不可读"}
	if rows, e := os_.OpsCrawlerHits(ctx, cut); e == nil {
		crawlers = crawlerSummaryFromRows(rows)
	}
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "failedJobs": jobList, "notedRuns": notedList, "notedByPlatform": byPlatform, "runCount7d": runCount,
		"sourceBoard": sourceBoard, "crawlers": crawlers,
		"note": "sourceHealthBoard 竞对板为纯计算零探测；热榜/RSSHub 为真探测（60 秒缓存）；爬虫汇总为近 30 天 AiCrawlerHit 聚合（空列表=真没来，不是报错）",
	})
}

func (a *App) opsParserPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if _, _, ok := a.requireOpsAdmin(w, r); !ok {
		return
	}
	os_, _ := a.opsStore(w)
	ctx := r.Context()
	rules, _ := os_.OpsRules(ctx, 100)
	ruleList := []any{}
	for _, rule := range rules {
		var selectors, anchors any = []any{}, []any{}
		var sv, av []string
		if json.Unmarshal([]byte(rule.Selectors), &sv) == nil && sv != nil {
			selectors = sv
		}
		if json.Unmarshal([]byte(rule.Anchors), &av) == nil && av != nil {
			anchors = av
		}
		ruleList = append(ruleList, map[string]any{
			"id": rule.ID, "platform": rule.Platform, "field": rule.Field, "selectors": selectors, "anchors": anchors,
			"status": rule.Status, "version": rule.Version, "hitRate": rule.HitRate, "source": rule.Source,
			"note": rule.Note, "incidentId": rule.IncidentID, "reviewedBy": rule.ReviewedBy,
		})
	}
	incidents, _ := os_.OpsIncidents(ctx, 50)
	incList := []any{}
	for _, inc := range incidents {
		incList = append(incList, map[string]any{
			"id": inc.ID, "workspaceId": inc.WorkspaceID, "platform": inc.Platform, "scope": inc.Scope,
			"field": inc.Field, "status": inc.Status, "createdAt": inc.CreatedAt,
		})
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "rules": ruleList, "incidents": incList})
}
