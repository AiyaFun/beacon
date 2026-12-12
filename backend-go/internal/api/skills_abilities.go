package api

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/agenttools"
	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── skills?view=abilities 数据面（对位 TS page AbilitiesView + lib/capabilities/registry）──

var browserReadAllowlistLabels = []string{
	"www.douyin.com", "www.bilibili.com", "www.kuaishou.com", "www.tiktok.com",
	"www.xiaohongshu.com", "www.zhihu.com", "zhuanlan.zhihu.com", "weibo.com", "www.weibo.com",
	"mp.weixin.qq.com", "www.toutiao.com", "baijiahao.baidu.com",
	"x.com", "twitter.com", "www.youtube.com",
}

type toolDep struct {
	edition       string
	needsExecutor bool
	needsImageKey bool
}

var abilityToolDeps = map[string]toolDep{
	"run_shell":            {edition: "localShell"},
	"read_file":            {edition: "localShell"},
	"write_file":           {edition: "localShell"},
	"list_dir":             {edition: "localShell"},
	"browse_local":         {edition: "localBrowser"},
	"collect_competitor":   {needsExecutor: true},
	"collect_self_profile": {needsExecutor: true},
	"operate_browser":      {needsExecutor: true},
	"make_cover":           {needsImageKey: true},
	"make_illustrations":   {needsImageKey: true},
}

func (a *App) editionCan(cap string) bool {
	switch cap {
	case "localShell", "localBrowser", "aiAuthoredTools":
		return a.Cfg.Edition == "appliance" || a.Cfg.Edition == "private"
	}
	return false
}

type capRow struct {
	ID               string          `json:"id"`
	Type             string          `json:"type"`
	Name             string          `json:"name"`
	Label            string          `json:"label"`
	Description      string          `json:"description"`
	Installed        bool            `json:"installed"`
	Authorized       bool            `json:"authorized"`
	Usable           bool            `json:"usable"`
	DepsMissing      []string        `json:"depsMissing"`
	FixHref          string          `json:"fixHref"`
	Risk             map[string]bool `json:"risk"`
	Calls30d         int             `json:"calls30d"`
	SuccessRate30d   *int            `json:"successRate30d"`
	LastCalledAt     *string         `json:"lastCalledAt"`
	AssignableAgents []string        `json:"assignableAgents"`
}

func (a *App) skillsAbilities(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	ws, ok := a.Store.(store.WebAppStore)
	if !ok {
		notMigrated(w, "webapp store")
		return
	}
	cfgRaw, browserRead, _ := ws.GetWorkspaceConfig(ctx, s.WorkspaceID)
	cfg := map[string]bool{}
	{
		parsed := map[string]any{}
		if cfgRaw != "" {
			_ = json.Unmarshal([]byte(cfgRaw), &parsed)
		}
		reg0 := agenttools.BuildRegistry(agenttools.Backend{})
		for _, name := range reg0.Names() {
			v, has := parsed[name]
			cfg[name] = !(has && v == false)
		}
	}
	reg := agenttools.BuildRegistry(agenttools.Backend{})

	// 工具目录（对位 toolCatalog）
	tools := []map[string]any{}
	for _, name := range reg.Names() {
		spec, _ := reg.Get(name)
		tools = append(tools, map[string]any{
			"name": name, "label": spec.Label, "description": spec.Def.Description,
			"write": spec.Write, "costly": spec.Costly, "action": spec.Action,
			"enabled": cfg[name], "allowedByRole": canRole(s.Role, spec.Action),
		})
	}

	// 注册表取数
	var templates []store.AbilityTemplate
	var channels []store.AbilityChannel
	var providers [][2]string
	platformProviders := 0
	var lastClaim *time.Time
	var stepStats []store.AbilityStepStat
	if rs, yes := a.Store.(store.AbilitiesReadStore); yes {
		templates, _ = rs.AbilityTemplates(ctx, s.TenantID)
		channels, _ = rs.AbilityChannels(ctx, s.WorkspaceID)
		providers, _ = rs.AbilityModelProviders(ctx, s.TenantID)
		platformProviders, _ = rs.AbilityPlatformProviderCount(ctx)
		lastClaim, _ = rs.AbilityLastClaim(ctx, s.WorkspaceID)
		stepStats, _ = rs.AbilityStepStats(ctx, s.WorkspaceID, time.Now().Add(-30*24*time.Hour))
	}
	var skills []store.SkillFull
	var procs []store.ProcedureFull
	var aiTools []store.AiToolFull
	if ss, yes := a.Store.(store.SkillsPageStore); yes {
		skills, _ = ss.SkillsAll(ctx, s.TenantID)
		procs, _ = ss.ProceduresFull(ctx, s.WorkspaceID)
		aiTools, _ = ss.AiToolsFull(ctx, s.WorkspaceID)
	}
	modelOk := platformProviders > 0 || os.Getenv("BEACON_DEFAULT_LLM_API_KEY") != ""
	failedProviders := 0
	for _, p := range providers {
		if p[1] != "failed" {
			modelOk = true
		} else {
			failedProviders++
		}
	}
	now := time.Now()
	executorOnline := lastClaim != nil && now.Sub(*lastClaim) < 25*time.Minute

	type stat struct {
		calls, ok int
		last      *time.Time
	}
	stats := map[string]*stat{}
	bump := func(key string, ok bool, at time.Time) {
		cur := stats[key]
		if cur == nil {
			cur = &stat{}
			stats[key] = cur
		}
		cur.calls++
		if ok {
			cur.ok++
		}
		if cur.last == nil || at.After(*cur.last) {
			t := at
			cur.last = &t
		}
	}
	for _, st := range stepStats {
		if st.Tool == "" {
			continue
		}
		bump(st.Tool, st.OK, st.CreatedAt)
		if st.Tool == "run_skill" {
			var args map[string]any
			if json.Unmarshal([]byte(st.Args), &args) == nil {
				if sid, _ := args["skill_id"].(string); sid != "" {
					bump("skill:"+sid, st.OK, st.CreatedAt)
				}
			}
		}
	}
	statOf := func(key string) (int, *int, *string) {
		st := stats[key]
		if st == nil {
			return 0, nil, nil
		}
		var rate *int
		if st.calls > 0 {
			v := st.ok * 100 / st.calls
			rate = &v
		}
		var last *string
		if st.last != nil {
			v := st.last.Format(time.RFC3339)
			last = &v
		}
		return st.calls, rate, last
	}
	agentsWith := func(toolName string) []string {
		out := []string{}
		for _, t := range templates {
			var ac struct {
				Tools []string `json:"tools"`
			}
			_ = json.Unmarshal([]byte(t.AgentConfig), &ac)
			if len(ac.Tools) == 0 || containsStr(ac.Tools, toolName) {
				out = append(out, strings.TrimSpace(t.Emoji+" "+t.Name))
			}
		}
		return out
	}
	specByName := func(name string) (agenttools.Spec, bool) { return reg.Get(name) }

	rows := []capRow{}
	// ① 静态动作工具
	for _, name := range reg.Names() {
		spec, _ := reg.Get(name)
		dep := abilityToolDeps[name]
		missing := []string{}
		fixHref := "/skills?view=abilities"
		if dep.edition != "" && !a.editionCan(dep.edition) {
			missing = append(missing, "这个部署形态不提供（整机版/桌面版专属）")
		}
		if dep.needsExecutor && !executorOnline {
			missing = append(missing, "没有在线的采集执行器（桌面客户端或浏览器插件 25 分钟内没领过活）")
			fixHref = "/extension"
		}
		if dep.needsImageKey && !modelOk {
			missing = append(missing, "没有可用的生图/模型渠道")
			fixHref = "/settings/keys"
		}
		if dep.edition == "" && !dep.needsExecutor && !modelOk && spec.Costly {
			missing = append(missing, "没有配置模型渠道，会落到 Mock")
			fixHref = "/settings/keys"
		}
		authorized := canRole(s.Role, spec.Action) && cfg[name]
		calls, rate, last := statOf(name)
		rows = append(rows, capRow{
			ID: "tool:" + name, Type: "tool", Name: name, Label: spec.Label,
			Description: truncRunes(spec.Def.Description, 160),
			Installed:   true, Authorized: authorized, Usable: authorized && len(missing) == 0,
			DepsMissing: missing, FixHref: fixHref,
			Risk:     map[string]bool{"write": spec.Write, "costly": spec.Costly, "contract": spec.Contract},
			Calls30d: calls, SuccessRate30d: rate, LastCalledAt: last,
			AssignableAgents: agentsWith(name),
		})
	}
	// ② AI 自写工具
	for _, t := range aiTools {
		missing := []string{}
		if t.LastError != nil && *t.LastError != "" {
			missing = append(missing, "上次报错："+truncRunes(*t.LastError, 80))
		}
		deps := missing
		if t.Status == "draft" {
			deps = append([]string{"还是草稿：要人看过代码点「启用」"}, missing...)
		}
		enabled := t.Status == "enabled" || t.Status == "approved"
		calls, rate, last := statOf(t.Name)
		rows = append(rows, capRow{
			ID: "ai_tool:" + t.ID, Type: "ai_tool", Name: t.Name, Label: t.Label,
			Description: truncRunes(t.Description, 160),
			Installed:   enabled, Authorized: a.editionCan("aiAuthoredTools"), Usable: enabled && a.editionCan("aiAuthoredTools") && len(missing) == 0,
			DepsMissing: deps, FixHref: "/skills",
			Risk:     map[string]bool{"write": t.Write, "costly": t.Costly, "contract": t.Contract},
			Calls30d: calls, SuccessRate30d: rate, LastCalledAt: last,
			AssignableAgents: agentsWith(t.Name),
		})
	}
	// ③ 生成技能
	for _, sk := range skills {
		missing := []string{}
		fixHref := "/skills"
		if sk.Installed {
			if !modelOk {
				missing = []string{"没有配置模型渠道，会落到 Mock"}
				fixHref = "/settings/keys"
			}
		} else {
			missing = []string{"没装：到技能中心装上"}
		}
		calls, rate, last := statOf("skill:" + sk.ID)
		rows = append(rows, capRow{
			ID: "skill:" + sk.ID, Type: "skill", Name: sk.Slug, Label: strings.TrimSpace(sk.Emoji + " " + sk.Name),
			Description: truncRunes(sk.Description, 160),
			Installed:   sk.Installed, Authorized: sk.Enabled, Usable: sk.Installed && sk.Enabled && (modelOk || !sk.Installed),
			DepsMissing: missing, FixHref: fixHref,
			Risk:     map[string]bool{"write": true, "costly": true, "contract": false},
			Calls30d: calls, SuccessRate30d: rate, LastCalledAt: last,
			AssignableAgents: agentsWith("run_skill"),
		})
	}
	// fix skill usable: TS: installed && enabled && missing==0
	for i := range rows {
		if rows[i].Type == "skill" {
			rows[i].Usable = rows[i].Installed && rows[i].Authorized && len(rows[i].DepsMissing) == 0
		}
	}
	// ④ 做法技能
	for _, p := range procs {
		missing := []string{}
		risk := map[string]bool{"write": false, "costly": false, "contract": false}
		for _, n := range p.ToolAllowlist {
			if !cfg[n] {
				missing = append(missing, "依赖的工具「"+n+"」已被工作区关闭")
			}
			if spec, ok2 := specByName(n); ok2 {
				if spec.Write {
					risk["write"] = true
				}
				if spec.Costly {
					risk["costly"] = true
				}
				if spec.Contract {
					risk["contract"] = true
				}
			}
		}
		var last *string
		if !p.UpdatedAt.IsZero() {
			v := p.UpdatedAt.Format(time.RFC3339)
			last = &v
		}
		rows = append(rows, capRow{
			ID: "procedure:" + p.ID, Type: "procedure", Name: p.Name, Label: "📋 " + p.Name,
			Description: truncRunes(p.Description, 160),
			Installed:   true, Authorized: true, Usable: len(missing) == 0,
			DepsMissing: missing, FixHref: "/skills?view=abilities",
			Risk:     risk,
			Calls30d: p.UsedCount, SuccessRate30d: nil, LastCalledAt: last,
			AssignableAgents: []string{},
		})
	}
	// ⑤ 执行器
	{
		missing := []string{}
		if !executorOnline {
			if lastClaim != nil {
				missing = []string{"上次领活 " + lastClaim.Format(time.RFC3339) + "，已离线"}
			} else {
				missing = []string{"从没有执行器领过活"}
			}
		}
		var last *string
		if lastClaim != nil {
			v := lastClaim.Format(time.RFC3339)
			last = &v
		}
		rows = append(rows, capRow{
			ID: "executor:browser", Type: "executor", Name: "executor", Label: "🖥️ 采集执行器",
			Description: "桌面客户端或浏览器插件替 AI 去平台页面采集。判在线 = 25 分钟内领过活。",
			Installed:   lastClaim != nil, Authorized: true, Usable: executorOnline,
			DepsMissing: missing, FixHref: "/extension",
			Risk:     map[string]bool{"write": false, "costly": false, "contract": false},
			Calls30d: 0, SuccessRate30d: nil, LastCalledAt: last,
			AssignableAgents: []string{},
		})
	}
	// ⑥ 消息渠道
	for _, c := range channels {
		missing := []string{}
		if c.LastError != nil && *c.LastError != "" {
			missing = append(missing, "上次报错："+truncRunes(*c.LastError, 80))
		}
		label := c.Provider
		if c.Label != "" {
			label += " · " + c.Label
		}
		agents := []string{}
		if c.AgentTemplateID != nil {
			for _, t := range templates {
				if t.ID == *c.AgentTemplateID {
					agents = []string{strings.TrimSpace(t.Emoji + " " + t.Name)}
				}
			}
		}
		var last *string
		if c.LastOutboundAt != nil {
			v := c.LastOutboundAt.Format(time.RFC3339)
			last = &v
		}
		usable := c.Enabled && len(missing) == 0
		rows = append(rows, capRow{
			ID: "channel:" + c.ID, Type: "channel", Name: c.Provider, Label: label,
			Description: "群机器人：推送与派活",
			Installed:   true, Authorized: c.Enabled, Usable: usable,
			DepsMissing: missing, FixHref: "/notifications",
			Risk:     map[string]bool{"write": true, "costly": false, "contract": false},
			Calls30d: 0, SuccessRate30d: nil, LastCalledAt: last,
			AssignableAgents: agents,
		})
	}
	// ⑦ 模型渠道
	{
		desc := "没有任何渠道"
		if len(providers) > 0 {
			desc = truncRunes("自带渠道", 160)
			desc = "自带 " + itoa(len(providers)) + " 条（" + itoa(failedProviders) + " 条失效）"
		} else if platformProviders > 0 {
			desc = "走平台渠道"
		}
		missing := []string{}
		if !modelOk {
			missing = []string{"没有可用模型渠道：所有生成都会落到 Mock（产物是编的）"}
		}
		rows = append(rows, capRow{
			ID: "model:route", Type: "model", Name: "model", Label: "🧠 模型渠道",
			Description: desc,
			Installed:   len(providers) > 0 || platformProviders > 0, Authorized: true, Usable: modelOk,
			DepsMissing: missing, FixHref: "/settings/keys",
			Risk:     map[string]bool{"write": false, "costly": true, "contract": false},
			Calls30d: 0, SuccessRate30d: nil, LastCalledAt: nil,
			AssignableAgents: []string{},
		})
	}

	usable, unusable := 0, 0
	for _, row := range rows {
		if row.Usable {
			usable++
		}
		if row.Installed && !row.Usable {
			unusable++
		}
	}
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "tools": tools,
		"canManage":   canRole(s.Role, "byok.manage"),
		"browserRead": map[string]any{"enabled": browserRead, "allowlist": browserReadAllowlistLabels},
		"registry":    rows,
		"summary":     map[string]any{"total": len(rows), "usable": usable, "installedButUnusable": unusable},
		"edition":     map[string]any{"aiAuthoredTools": a.editionCan("aiAuthoredTools"), "localBrowser": a.editionCan("localBrowser"), "localShell": a.editionCan("localShell")},
	})
}

func containsStr(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}
