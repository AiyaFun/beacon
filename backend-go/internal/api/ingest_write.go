package api

import (
	"encoding/json"
	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
	"net/http"
	"strings"
)

var platforms = map[string]bool{"douyin": true, "xiaohongshu": true, "wechat": true, "bilibili": true, "x": true, "youtube": true, "tiktok": true, "multi": true, "shipinhao": true, "kuaishou": true, "weibo": true, "zhihu": true, "toutiao": true, "baijiahao": true}

func (a *App) ingestStore() (store.IngestStore, bool) {
	s, ok := a.Store.(store.IngestStore)
	return s, ok
}

// POST /api/ingest/competitor —— 竞对入库（订阅闸+作品 upsert+快照，见 store.IngestCompetitor 的未迁闸注释）
func (a *App) ingestCompetitorPost(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	au, ok := a.requireIngest(w, r)
	if !ok {
		return
	}
	var p store.IngestPayload
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		httpx.CORS(w)
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	if !platforms[p.Platform] || p.Handle == "" || len(p.Handle) > 128 || len(p.Posts) > 50 {
		httpx.CORS(w)
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "数据格式不合法：平台/账号/作品数校验失败"})
		return
	}
	for _, post := range p.Posts {
		if post.PlatformItemID == "" || len(post.PlatformItemID) > 128 {
			httpx.CORS(w)
			httpx.JSON(w, 400, map[string]any{"ok": false, "error": "数据格式不合法：platformItemId"})
			return
		}
	}
	s, ok2 := a.ingestStore()
	if !ok2 {
		notMigrated(w, "ingest store")
		return
	}
	res, err := s.IngestCompetitor(r.Context(), au.Workspace.ID, p)
	if err != nil {
		a.Log.Error("ingest competitor", "err", err)
		httpx.CORS(w)
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if !res.OK {
		code := 403
		if res.Code == "not_found" {
			code = 404
		}
		httpx.CORS(w)
		httpx.JSON(w, code, res)
		return
	}
	httpx.CORS(w)
	httpx.JSON(w, 200, res)
}

// POST /api/ingest/tasks —— 交活（含 need_login 旁路的显式未迁分支）
func (a *App) ingestTasksPost(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	au, ok := a.requireIngest(w, r)
	if !ok {
		return
	}
	var body map[string]any
	raw := json.NewDecoder(r.Body)
	if err := raw.Decode(&body); err != nil {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	taskID, _ := body["taskId"].(string)
	if taskID == "" {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "缺少 taskId"})
		return
	}
	if body["action"] == "need_login" {
		httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_migrated", "error": "need_login 旁路通知尚未迁到 Go"})
		return
	}
	s, ok2 := a.ingestStore()
	if !ok2 {
		notMigrated(w, "ingest store")
		return
	}
	// 先验状态（与 TS 2026-09-04 审计一致：作废任务的结果不入库）
	cur, err := s.GetBrowserTaskRaw(r.Context(), au.Workspace.ID, taskID)
	if err != nil || cur == nil {
		httpx.JSON(w, 404, map[string]any{"ok": false, "error": "任务不存在"})
		return
	}
	if cur.Status != "claimed" {
		httpx.JSON(w, 409, map[string]any{"ok": false, "error": "任务当前状态是 " + cur.Status + "，不能交付（结果未入库）"})
		return
	}
	claimer := "legacy"
	if au.TokenID != nil {
		claimer = *au.TokenID
	}
	var result, errText, retried *string
	if v, ok := body["result"].(string); ok {
		result = &v
	}
	if v, ok := body["error"].(string); ok {
		errText = &v
	}
	if v, ok := body["retriedAfter"].(string); ok && v != "" {
		retried = &v
	}
	okFlag := body["ok"] == true // 只认显式 true，与 TS 一致
	res, err := s.CompleteBrowserTask(r.Context(), au.Workspace.ID, taskID, claimer, store.CompleteOutcome{OK: okFlag, Result: result, Error: errText, RetriedAfter: retried, Data: body["data"], Parsed: body["parsed"]})
	if err != nil {
		a.Log.Error("complete task", "err", err)
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if !res.OK {
		httpx.JSON(w, 409, res)
		return
	}
	httpx.JSON(w, 200, res)
}

// POST /api/ingest/self/accounts —— 建空账号（去重+30 上限，与 TS 一致）
func (a *App) ingestSelfAccountsPost(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	au, ok := a.requireIngest(w, r)
	if !ok {
		return
	}
	var body struct {
		Name     string  `json:"name"`
		Platform string  `json:"platform"`
		Handle   *string `json:"handle"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Name) == "" || !platforms[body.Platform] {
		httpx.CORS(w)
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "账号名称不能为空/未知平台"})
		return
	}
	s, ok2 := a.ingestStore()
	if !ok2 {
		notMigrated(w, "ingest store")
		return
	}
	acc, created, err := s.CreateAccount(r.Context(), au.Workspace.ID, strings.TrimSpace(body.Name), body.Platform, body.Handle)
	if err != nil {
		httpx.CORS(w)
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	httpx.CORS(w)
	httpx.JSON(w, 200, map[string]any{"ok": true, "account": acc, "created": created})
}
