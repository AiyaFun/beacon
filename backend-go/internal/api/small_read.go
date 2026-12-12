package api

// battle/runs/workflows 三小域读面（轮8）。
// battle 对位 lib/battle/report.ts buildBattleReport（口径：缺席不当 0，拿不到给 null）；
// runs 对位 runs/page.tsx 的 listRuns/countByStatus（复用 AgentRunStore）；
// workflows 对位 workflows/page.tsx 的模板/预设/定时/运行/知识列表与健康诊断。
// 写面只接既有会话端点（install/toggle 类，不触发外部渠道）；runs 的 note/decide/cancel
// 在 TS 侧是 server action、Go 会话侧尚无对应端点，如实列未迁，不借 v1 Bearer 端点冒充。

import (
	"encoding/json"
	"net/http"
	"sort"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

func (a *App) smallStore(w http.ResponseWriter) (store.SmallReadStore, bool) {
	ss, ok := a.Store.(store.SmallReadStore)
	if !ok {
		notMigrated(w, "small read store")
		return nil, false
	}
	return ss, true
}

// ── battle ──

func bMetricNum(m map[string]any, key string) (float64, bool) {
	v, ok := m[key].(float64)
	return v, ok
}

func bParseMetrics(raw string) map[string]any {
	var m map[string]any
	if raw == "" || json.Unmarshal([]byte(raw), &m) != nil || m == nil {
		return map[string]any{}
	}
	return m
}

func bViews(m map[string]any) (float64, bool) { return bMetricNum(m, "views") }

func bEngagementRate(m map[string]any) *float64 {
	views, ok := bViews(m)
	if !ok || views <= 0 {
		return nil
	}
	var inter float64
	for _, k := range []string{"likes", "comments", "shares", "collects"} {
		if v, ok := bMetricNum(m, k); ok {
			inter += v
		}
	}
	r := inter / views
	return &r
}

func f64p(v float64) *float64 { return &v }

func (a *App) battleOverview(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	ss, ok := a.smallStore(w)
	if !ok {
		return
	}
	ws, ok := a.webAppStore(w)
	if !ok {
		return
	}
	ctx := r.Context()
	now := time.Now()
	since7 := now.Add(-7 * 24 * time.Hour)
	since14 := now.Add(-14 * 24 * time.Hour)

	records, err := ws.DataListRecords(ctx, s.AccountID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "读取发布记录失败"})
		return
	}
	var recs7, recsPrev []store.PublishRec
	for _, rec := range records {
		if rec.PublishedAt == nil {
			continue
		}
		if !rec.PublishedAt.Before(since7) {
			recs7 = append(recs7, rec)
		} else if !rec.PublishedAt.Before(since14) {
			recsPrev = append(recsPrev, rec)
		}
	}
	sort.Slice(recs7, func(i, j int) bool { return recs7[i].PublishedAt.After(*recs7[j].PublishedAt) })

	sumViews := func(list []store.PublishRec) *float64 {
		var total float64
		any := false
		for _, rec := range list {
			if v, ok := bViews(bParseMetrics(rec.Metrics)); ok {
				total += v
				any = true
			}
		}
		if !any {
			return nil
		}
		return f64p(total)
	}
	avgCompletion := func(list []store.PublishRec) *float64 {
		var vals []float64
		for _, rec := range list {
			if v, ok := bMetricNum(bParseMetrics(rec.Metrics), "completion"); ok {
				vals = append(vals, v)
			}
		}
		if len(vals) == 0 {
			return nil
		}
		var t float64
		for _, v := range vals {
			t += v
		}
		return f64p(t / float64(len(vals)))
	}
	aggEng := func(list []store.PublishRec) *float64 {
		var inter, views float64
		any := false
		for _, rec := range list {
			m := bParseMetrics(rec.Metrics)
			if v, ok := bViews(m); ok {
				views += v
				any = true
				for _, k := range []string{"likes", "comments", "shares", "collects"} {
					if x, ok := bMetricNum(m, k); ok {
						inter += x
					}
				}
			}
		}
		if !any || views <= 0 {
			return nil
		}
		return f64p(inter / views)
	}
	pctDelta := func(cur, prev *float64) *float64 {
		if cur == nil || prev == nil || *prev <= 0 {
			return nil
		}
		return f64p((*cur - *prev) / *prev * 100)
	}

	views7, viewsPrev := sumViews(recs7), sumViews(recsPrev)
	comp7 := avgCompletion(recs7)
	eng7 := aggEng(recs7)
	var compPct, compDelta, engPct *float64
	if comp7 != nil {
		compPct = f64p(*comp7 * 100)
		compDelta = f64p(*comp7*100 - 40)
	}
	if eng7 != nil {
		engPct = f64p(*eng7 * 100)
	}
	metrics := []any{
		map[string]any{"label": "近7天播放", "value": views7, "kind": "wan", "delta": pctDelta(views7, viewsPrev), "deltaUnit": "pct", "sub": "仅统计能拿到播放量的作品"},
		map[string]any{"label": "更新条数", "value": len(recs7), "kind": "count", "delta": nil, "deltaUnit": "pct", "sub": "近 7 天已发布"},
		map[string]any{"label": "平均完播率", "value": compPct, "kind": "pct", "delta": compDelta, "deltaUnit": "pt", "sub": "健康线约 40%"},
		map[string]any{"label": "互动率", "value": engPct, "kind": "pct", "delta": nil, "deltaUnit": "pt", "sub": "赞藏评转/播放"},
	}

	// 高潜选题（recommended 前 3）
	var ideas []any
	if ts, ok := a.Store.(store.TopicsReadStore); ok {
		if fulls, err := ts.TopicsFullByAccount(ctx, s.AccountID); err == nil {
			sort.Slice(fulls, func(i, j int) bool { return fulls[i].TotalScore > fulls[j].TotalScore })
			n := 0
			for _, tf := range fulls {
				if tf.State != "recommended" || n >= 3 {
					continue
				}
				n++
				var sc map[string]any
				_ = json.Unmarshal([]byte(tf.Scores), &sc)
				var personaFit *float64
				if v, ok := sc["personaFit"].(float64); ok {
					personaFit = f64p(v)
				}
				var blueSeaPct *float64
				if tf.BlueSea != nil {
					blueSeaPct = f64p(float64(int(*tf.BlueSea*100 + 0.5)))
				}
				reason := ""
				if tf.Evidence != nil && *tf.Evidence != "" {
					reason = *tf.Evidence
				} else if tf.Rationale != nil {
					reason = *tf.Rationale
				}
				ideas = append(ideas, map[string]any{
					"id": tf.ID, "title": tf.Title, "angle": tf.Angle, "personaFit": personaFit,
					"blueSeaPct": blueSeaPct, "windowHint": tf.WindowHint, "reason": reason, "queue": tf.Queue,
				})
			}
		}
	}
	if ideas == nil {
		ideas = []any{}
	}

	// 低表现作品（完播 <40%，或缺完播且互动 <2%），最多 2 条
	var fixes []any
	for _, rec := range recs7 {
		if len(fixes) >= 2 {
			break
		}
		m := bParseMetrics(rec.Metrics)
		comp, hasComp := bMetricNum(m, "completion")
		eng := bEngagementRate(m)
		low := (hasComp && comp < 0.4) || (!hasComp && eng != nil && *eng < 0.02)
		if !low {
			continue
		}
		title := "（未命名作品）"
		if rec.Title != nil && *rec.Title != "" {
			title = *rec.Title
		}
		diag := "互动率偏低——标题/封面没勾住人。改标题或重做封面，成本最低、见效最快。"
		var compP *float64
		if hasComp {
			compP = f64p(comp)
			diag = "完播率偏低（低于健康线）——多半卡在开头。换个「先给结论」的前 3 秒钩子。"
		}
		fixes = append(fixes, map[string]any{"id": rec.ID, "title": title, "platform": rec.Platform, "completion": compP, "engagement": eng, "diagnosis": diag})
	}
	if fixes == nil {
		fixes = []any{}
	}

	// 对标本周动向 Top5（近 14 天、按播放降序；无播放垫底）
	watch, _ := ss.BattleWatch(ctx, s.WorkspaceID)
	nameOf := map[string]string{}
	var compIDs []string
	for _, wr := range watch {
		nameOf[wr.CompetitorID] = wr.Name
		compIDs = append(compIDs, wr.CompetitorID)
	}
	rivals := []any{}
	if posts, err := ss.BattleRivalPosts(ctx, compIDs, since14, 60); err == nil {
		type rp struct {
			row   store.BattlePostRow
			views float64
			has   bool
		}
		var list []rp
		for _, p := range posts {
			v, has := bViews(bParseMetrics(p.Metrics))
			list = append(list, rp{p, v, has})
		}
		sort.SliceStable(list, func(i, j int) bool {
			vi, vj := -1.0, -1.0
			if list[i].has {
				vi = list[i].views
			}
			if list[j].has {
				vj = list[j].views
			}
			return vi > vj
		})
		for i, it := range list {
			if i >= 5 {
				break
			}
			var vp *float64
			if it.has {
				vp = f64p(it.views)
			}
			name := nameOf[it.row.CompetitorID]
			if name == "" {
				name = "对标账号"
			}
			rivals = append(rivals, map[string]any{"name": name, "platform": it.row.Platform, "title": it.row.Title, "views": vp, "url": it.row.URL})
		}
	}

	recentWorks := []any{}
	for i, rec := range recs7 {
		if i >= 7 {
			break
		}
		m := bParseMetrics(rec.Metrics)
		var vp *float64
		if v, ok := bViews(m); ok {
			vp = f64p(v)
		}
		title := "（未命名）"
		if rec.Title != nil && *rec.Title != "" {
			title = *rec.Title
		}
		recentWorks = append(recentWorks, map[string]any{"title": title, "platform": rec.Platform, "views": vp, "at": rec.PublishedAt})
	}

	httpx.JSON(w, 200, map[string]any{
		"ok": true, "hasRecommendations": len(ideas) > 0, "metrics": metrics, "ideas": ideas,
		"fixes": fixes, "rivals": rivals, "recentWorks": recentWorks,
		"counts": map[string]any{"ownWorks7d": len(recs7), "watchedRivals": len(compIDs)},
	})
}

// ── runs ──

var runStatuses = []string{"queued", "running", "awaiting_confirm", "waiting_browser", "waiting_quota", "done", "failed", "cancelled"}

func (a *App) runsOverview(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	rs, ok := a.Store.(store.AgentRunStore)
	if !ok {
		notMigrated(w, "agent run store")
		return
	}
	ctx := r.Context()
	runs, err := rs.ListAgentRuns(ctx, s.WorkspaceID, 50)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "读取运行记录失败"})
		return
	}
	counts := map[string]any{}
	for _, st := range runStatuses {
		if n, err := rs.CountAgentRunsByStatus(ctx, s.WorkspaceID, st); err == nil {
			counts[st] = n
		}
	}
	list := []any{}
	for _, run := range runs {
		list = append(list, map[string]any{
			"id": run.ID, "goal": run.Goal, "status": run.Status, "accountId": run.AccountID,
			"steps": run.Steps, "rounds": run.Rounds, "origin": run.Origin, "error": run.Error,
			"createdAt": run.CreatedAt, "updatedAt": run.UpdatedAt,
		})
	}
	out := map[string]any{"ok": true, "runs": list, "counts": counts}
	if rid := r.URL.Query().Get("run"); rid != "" {
		if run, err := rs.GetAgentRun(ctx, s.WorkspaceID, rid); err == nil && run != nil {
			steps, _ := rs.ListAgentSteps(ctx, rid)
			stepList := []any{}
			for _, st := range steps {
				stepList = append(stepList, map[string]any{"seq": st.Seq, "kind": st.Kind, "tool": st.Tool, "ok": st.OK, "result": st.Result})
			}
			out["detail"] = map[string]any{
				"id": run.ID, "goal": run.Goal, "status": run.Status, "answer": run.Answer, "error": run.Error,
				"waitingOn": run.WaitingOn, "steps": stepList,
			}
		}
	}
	httpx.JSON(w, 200, out)
}

// ── workflows ──

func (a *App) workflowsOverview(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	ss, ok := a.smallStore(w)
	if !ok {
		return
	}
	ctx := r.Context()
	templates, _ := ss.WfListTemplates(ctx, s.TenantID)
	installed, _ := ss.WfInstalledIDs(ctx, s.TenantID)
	presets, _ := ss.WfListPresets(ctx, s.WorkspaceID)
	schedules, _ := ss.WfListSchedules(ctx, s.WorkspaceID)
	runs, _ := ss.WfListRuns(ctx, s.WorkspaceID, 20)
	knowledge, _ := ss.WfListKnowledge(ctx, s.WorkspaceID)

	tplList := []any{}
	for _, t := range templates {
		tplList = append(tplList, map[string]any{
			"id": t.ID, "slug": t.Slug, "name": t.Name, "description": t.Description, "emoji": t.Emoji,
			"category": t.Category, "requires": t.Requires, "mode": t.Mode, "isBuiltin": t.IsBuiltin,
			"enabled": t.Enabled, "installed": installed[t.ID], "persona": t.Persona,
		})
	}
	presetList := []any{}
	for _, p := range presets {
		presetList = append(presetList, map[string]any{
			"id": p.ID, "title": p.Title, "goal": p.Goal, "agentTemplateId": p.AgentTemplateID,
			"authMode": p.AuthMode, "enabled": p.Enabled,
		})
	}
	schedList := []any{}
	var health []any
	for _, sc := range schedules {
		schedList = append(schedList, map[string]any{
			"id": sc.ID, "targetKind": sc.TargetKind, "atHour": sc.AtHour, "atMinute": sc.AtMinute,
			"weekdays": sc.Weekdays, "enabled": sc.Enabled, "failStreak": sc.FailStreak,
			"lastRunDay": sc.LastRunDay, "lastStatus": sc.LastStatus, "lastError": sc.LastError,
		})
		if sc.FailStreak >= 2 && sc.LastError != nil && *sc.LastError != "" {
			health = append(health, map[string]any{"kind": "schedule_fail_streak", "refId": sc.ID, "detail": *sc.LastError, "failStreak": sc.FailStreak})
		}
	}
	runList := []any{}
	for _, run := range runs {
		runList = append(runList, map[string]any{
			"id": run.ID, "status": run.Status, "templateId": run.TemplateID, "accountId": run.AccountID,
			"stepIndex": run.StepIndex, "error": run.Error, "updatedAt": run.UpdatedAt,
		})
		if run.Status == "failed" && run.Error != nil && *run.Error != "" {
			health = append(health, map[string]any{"kind": "workflow_run_failed", "refId": run.ID, "detail": *run.Error})
		}
	}
	knowList := []any{}
	for _, k := range knowledge {
		knowList = append(knowList, map[string]any{
			"id": k.ID, "templateId": k.TemplateID, "sourceType": k.SourceType, "sourceId": k.SourceID,
			"purpose": k.Purpose, "priority": k.Priority, "enabled": k.Enabled,
		})
	}
	if health == nil {
		health = []any{}
	}
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "templates": tplList, "presets": presetList, "schedules": schedList,
		"runs": runList, "knowledge": knowList, "health": health,
	})
}
