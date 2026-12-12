package api

import (
	"encoding/json"
	"math"
	"net/http"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/agenttools"
	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── 登录态工作台读面：逐项对 app/(app)/page.tsx ──
// 派活框（可授权工具+可选模型）、进行中任务、一键任务卡、试用进度、人设空白、
// 本周作战（复用 /api/app/battle/overview，SPA 侧另取）、待办清单、竞对数。
// 本读面只做样板聚合；正式 / 的 cookie 分流不动（带 cookie 仍回 Next）。

const trialDaysTotal = 30

var trialMilestones = []struct {
	Day   int
	Label string
}{{1, "建人设 · 起第一篇稿"}, {7, "第一周复盘 · 看数据回流"}, {25, "看本月产出账本 · 决定续费"}}

// trialProgress 对位 lib/pay/trial.ts：仅 plan=trial 且未过期为试用中；天数从到期日反推。
func trialProgress(plan string, expiresAt *time.Time, now time.Time) map[string]any {
	ms := []map[string]any{}
	for _, m := range trialMilestones {
		ms = append(ms, map[string]any{"day": m.Day, "label": m.Label, "reached": false})
	}
	empty := map[string]any{"isTrial": false, "dayNumber": 0, "totalDays": trialDaysTotal, "remaining": 0, "pct": 0, "nearingEnd": false, "milestones": ms}
	if plan != "trial" || expiresAt == nil {
		return empty
	}
	remMs := expiresAt.Sub(now)
	if remMs <= 0 {
		return empty
	}
	remaining := int(math.Ceil(float64(remMs) / float64(24*time.Hour)))
	if remaining > trialDaysTotal {
		remaining = trialDaysTotal
	}
	if remaining < 0 {
		remaining = 0
	}
	elapsed := trialDaysTotal - remaining
	dayNumber := elapsed + 1
	if dayNumber < 1 {
		dayNumber = 1
	}
	if dayNumber > trialDaysTotal {
		dayNumber = trialDaysTotal
	}
	pct := int(math.Round(float64(elapsed) / float64(trialDaysTotal) * 100))
	ms2 := []map[string]any{}
	for _, m := range trialMilestones {
		ms2 = append(ms2, map[string]any{"day": m.Day, "label": m.Label, "reached": dayNumber >= m.Day})
	}
	return map[string]any{"isTrial": true, "dayNumber": dayNumber, "totalDays": trialDaysTotal, "remaining": remaining, "pct": pct, "nearingEnd": remaining <= 5, "milestones": ms2}
}

func (a *App) homeOverview(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	hs, ok := a.Store.(store.HomeStore)
	if !ok {
		notMigrated(w, "home store")
		return
	}
	ctx := r.Context()
	now := time.Now()

	// 进行中：listRuns 四类合并（轮12 组4，runs_merge.go 对位 lib/runs/index.ts）——
	// 五类各取 8 条归一合并，工作台只摆 waiting/running 前 8，全量计数另给 runsCounts。
	merged := a.mergedRuns(ctx, s, 8)
	active := []map[string]any{}
	for _, row := range merged {
		if row["status"] != "waiting" && row["status"] != "running" {
			continue
		}
		active = append(active, row)
		if len(active) >= 8 {
			break
		}
	}
	runsCounts := countRunsByStatus(merged)
	// 可授权工具：registry ∩ 角色 ∩ 工作区开关，只取 write/costly（与助手页同收口再收一层）
	disabled := map[string]bool{}
	if ws, yes := a.Store.(store.WebAppStore); yes {
		if cfgRaw, _, err := ws.GetWorkspaceConfig(ctx, s.WorkspaceID); err == nil && cfgRaw != "" {
			var cfg map[string]any
			if json.Unmarshal([]byte(cfgRaw), &cfg) == nil {
				for name, v := range cfg {
					if on, isBool := v.(bool); isBool && !on {
						disabled[name] = true
					}
				}
			}
		}
	}
	authTools := []map[string]any{}
	reg := agenttools.BuildRegistry(agenttools.Backend{})
	for _, name := range reg.Names() {
		spec, exists := reg.Get(name)
		if !exists || disabled[name] || !canRole(s.Role, spec.Action) {
			continue
		}
		if !spec.Write && !spec.Costly {
			continue
		}
		authTools = append(authTools, map[string]any{"name": spec.Name, "label": spec.Label, "costly": spec.Costly, "contract": spec.Contract})
	}

	// 可选模型：自动 + 本租户渠道（failed 不列）+ 平台默认（整机版无平台渠道则不列）
	models := []map[string]any{{"id": "auto", "label": "自动", "model": nil, "kind": "auto", "overseas": false, "note": "按你在「接入与密钥」里配的功能路由挑，没配就用默认渠道"}}
	providers, _ := hs.TenantProviders(ctx, s.TenantID)
	for _, pr := range providers {
		label := pr.Label
		if label == "" {
			label = pr.Vendor
		}
		note := "你自己接入的 · 烧你自己的额度"
		if pr.IsDefault {
			note = "你的默认渠道 · 烧你自己的额度"
		}
		models = append(models, map[string]any{"id": pr.ID, "label": label, "model": pr.Model, "kind": "byok", "overseas": pr.Region == "overseas", "note": note})
	}
	if a.Cfg.Edition == "saas" || a.Cfg.Edition == "" {
		models = append(models, map[string]any{"id": "platform", "label": "平台默认模型", "model": nil, "kind": "platform", "overseas": false, "note": "平台渠道 · 按套餐额度"})
	}

	// 一键任务卡
	presetCards := []map[string]any{}
	if ss, yes := a.Store.(store.SmallReadStore); yes {
		presets, _ := ss.WfListPresets(ctx, s.WorkspaceID)
		tpls, _ := ss.WfListTemplates(ctx, s.TenantID)
		nameOf := map[string]string{}
		for _, t := range tpls {
			nameOf[t.ID] = strings.TrimSpace(t.Emoji + " " + t.Name)
		}
		for _, pr := range presets {
			if !pr.Enabled {
				continue
			}
			auth := []string{}
			_ = json.Unmarshal([]byte(pr.PreauthorizedTools), &auth)
			var agentName any
			if pr.AgentTemplateID != nil {
				if n, exists := nameOf[*pr.AgentTemplateID]; exists {
					agentName = n
				} else {
					agentName = "（智能体已删除）"
				}
			}
			presetCards = append(presetCards, map[string]any{"id": pr.ID, "title": pr.Title, "goal": pr.Goal, "agentName": agentName, "authorizedCount": len(auth)})
			if len(presetCards) >= 8 {
				break
			}
		}
	}

	plan, expiresAt, _ := hs.TenantPlan(ctx, s.TenantID)
	tasks, _ := hs.TasksList(ctx, s.WorkspaceID, 200)
	openCount, _ := hs.TasksOpenCount(ctx, s.WorkspaceID)
	taskRows := []map[string]any{}
	for _, t := range tasks {
		taskRows = append(taskRows, map[string]any{"id": t.ID, "title": t.Title, "done": t.Done, "source": t.Source})
	}
	compCount := 0
	if cs, yes := a.Store.(store.CompetitorsReadStore); yes {
		if watch, err := cs.CompWatchFull(ctx, s.WorkspaceID); err == nil {
			compCount = len(watch)
		}
	}
	personaBlank := true
	if ps, yes := a.Store.(store.PersonaReadStore); yes && s.AccountID != "" {
		rawCard, _, _ := ps.AccountPersonaRaw(ctx, s.AccountID)
		card := parsePersonaCard(rawCard)
		personaBlank = strings.TrimSpace(card.Identity) == "" && strings.TrimSpace(card.Audience) == "" && strings.TrimSpace(card.ValueProp) == ""
	}

	httpx.JSON(w, 200, map[string]any{"ok": true, "memberName": s.MemberName,
		"activeRuns": active, "runsCounts": runsCounts, "authorizableTools": authTools, "models": models,
		"presetCards": presetCards, "trial": trialProgress(plan, expiresAt, now),
		"personaBlank": personaBlank, "competitors": compCount,
		"tasks": taskRows, "taskOpenCount": openCount,
		"battleNote": "本周战报由 SPA 另取 /api/app/battle/overview（与 /battle 同源）",
		"unmigrated": []string{"listRuns 合并已迁（五类归一，runs_merge.go；工作流 trigger/浏览器退避文案因 Go 行结构缺列暂缺）", "派活提交走助手既有 chat/agent 通道（样板不直发，从派活框跳 /app-spa/assistant）", "待办无删除/改名动作（TS 仅加与勾，逐项对位）", "正式 / 的 cookie 分流不动：带 cookie 仍回 Next；工作台切流排在 auth 批之后（见方案第十四节）"}})
}
