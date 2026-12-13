package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"iyunci.cn/beacon/internal/executor"
	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// v1 浏览器任务对外面（批6，对位 TS app/api/v1/browser-tasks）：
// 白名单 kind + 角色闸 competitor.manage + open_and_read 域白名单 + 竞对须在监控列表。
// 冷却复用（30 分钟同活已 done）如实回 done，不假报已排队。

type browserTaskCreator interface {
	CreateBrowserTask(ctx context.Context, ws, kind string, payload map[string]any, origin string) (string, string, error)
}

func (a *App) v1BrowserTasksPost(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	p, ok := a.requireBearer(w, r)
	if !ok {
		return
	}
	if !canRole(p.Role, "competitor.manage") {
		httpx.JSON(w, 403, map[string]any{"ok": false, "error": "这个令牌所属成员的角色没有派发采集任务的权限"})
		return
	}
	var body struct {
		Kind       string `json:"kind"`
		Competitor string `json:"competitor"`
		Platform   string `json:"platform"`
		URL        string `json:"url"`
		Limit      int    `json:"limit"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if !BrowserKinds[body.Kind] {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "kind 不在白名单（collect_competitor/collect_self_*/open_and_read）"})
		return
	}
	kind := body.Kind
	payload := map[string]any{}
	recipePlatforms := map[string]bool{"weibo": true, "kuaishou": true, "zhihu": true, "toutiao": true, "baijiahao": true}
	backendSelfPlatforms := map[string]bool{"douyin": true, "xiaohongshu": true, "bilibili": true, "shipinhao": true, "wechat": true}
	switch kind {
	case "open_and_read":
		if !executor.IsReadAllowed(body.URL) {
			httpx.JSON(w, 400, map[string]any{"ok": false, "error": "这个网址不在允许打开的站点清单里"})
			return
		}
		payload["url"] = body.URL
	case "collect_competitor", "collect_competitor_recipe":
		rows, _ := a.Store.ListCompetitors(r.Context(), p.WorkspaceID)
		found := ""
		foundPlat := ""
		for _, c := range rows {
			if body.Competitor != "" && (c.ID == body.Competitor || c.Name == body.Competitor || c.Handle == body.Competitor) {
				found = c.ID
				foundPlat = c.Platform
				break
			}
		}
		if found == "" {
			httpx.JSON(w, 400, map[string]any{"ok": false, "error": "competitor 必须是在监控列表里的竞对（id/名字/handle 精确匹配）"})
			return
		}
		if kind == "collect_competitor" && recipePlatforms[foundPlat] {
			kind = "collect_competitor_recipe"
		}
		payload["competitorId"] = found
		if foundPlat != "" {
			payload["platform"] = foundPlat
		}
	case "collect_self_profile", "collect_self_backend", "collect_self_recipe":
		plat := body.Platform
		if kind == "collect_self_profile" {
			if backendSelfPlatforms[plat] {
				kind = "collect_self_backend"
			} else if recipePlatforms[plat] {
				kind = "collect_self_recipe"
			}
		}
		if plat != "" {
			payload["platform"] = plat
		}
		if accs, err := a.Store.ListAccounts(r.Context(), p.WorkspaceID); err == nil {
			for _, acc := range accs {
				if acc.Platform == plat || (plat == "" && acc.ID == p.AccountID) {
					payload["accountId"] = acc.ID
					if acc.Handle != "" {
						payload["handle"] = acc.Handle
					}
					break
				}
			}
		}
	default:
		if body.Platform != "" {
			payload["platform"] = body.Platform
		}
	}
	if body.Limit > 0 {
		payload["limit"] = body.Limit
	}
	creator, ok := a.Store.(browserTaskCreator)
	if !ok {
		httpx.JSON(w, 501, map[string]any{"ok": false, "error": "浏览器任务队列未组装"})
		return
	}
	id, reused, err := creator.CreateBrowserTask(r.Context(), p.WorkspaceID, kind, payload, "api")
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "排队失败"})
		return
	}
	if reused != "" {
		httpx.JSON(w, 200, map[string]any{"ok": true, "taskId": id, "status": "done", "reused": true, "note": "刚采过同一个活，直接复用上次结果：" + reused})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "taskId": id, "status": "pending", "note": "已排队，要有执行器在线才会被领走；48 小时无人执行自动作废。用 GET /api/v1/browser-tasks/" + id + " 查结果。"})
}

func (a *App) v1BrowserTasksGet(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	p, ok := a.requireBearer(w, r)
	if !ok {
		return
	}
	limit := 10
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			limit = n
		}
	}
	if limit < 1 {
		limit = 1
	}
	if limit > 30 {
		limit = 30
	}
	data, dok := a.Store.(store.AgentData)
	if !dok {
		httpx.JSON(w, 200, map[string]any{"ok": true, "tasks": []any{}})
		return
	}
	rows, err := data.ListAgentBrowserTasks(r.Context(), p.WorkspaceID, limit)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	out := []map[string]any{}
	for _, t := range rows {
		var res any
		if t.Result != nil {
			s := *t.Result
			if rr := []rune(s); len(rr) > 200 {
				s = string(rr[:200]) + "…"
			}
			res = s
		}
		out = append(out, map[string]any{"taskId": t.ID, "kind": t.Kind, "label": t.Kind, "status": t.Status, "result": res, "error": t.Error, "createdAt": t.CreatedAt.UTC().Format(time.RFC3339)})
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "tasks": out})
}
