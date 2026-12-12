package api

// 工作台待办写面（轮15 组3）：对位 app/(app)/actions.ts actAddTask / actToggleTask。
// TS 只有加与勾两动作（无删/改），逐项对位不自创；task.manage + demoGuard；
// 正式 / 的 cookie 分流不动（本组不碰）。

import (
	"encoding/json"
	"net/http"
	"strings"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

func (a *App) homeTasksStore(w http.ResponseWriter) (store.HomeStore, bool) {
	hs, ok := a.Store.(store.HomeStore)
	if !ok {
		notMigrated(w, "home store")
		return nil, false
	}
	return hs, true
}

func (a *App) homeTaskAdd(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "task.manage") {
		return
	}
	if !demoGuard(w, s) {
		return
	}
	hs, ok := a.homeTasksStore(w)
	if !ok {
		return
	}
	var body struct {
		Title string `json:"title"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	title := strings.TrimSpace(body.Title)
	if title == "" {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "先写一句要做的事"})
		return
	}
	id, err := hs.TaskCreate(r.Context(), s.WorkspaceID, title)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "id": id})
}

func (a *App) homeTaskToggle(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "task.manage") {
		return
	}
	if !demoGuard(w, s) {
		return
	}
	hs, ok := a.homeTasksStore(w)
	if !ok {
		return
	}
	var body struct {
		ID   string `json:"id"`
		Done bool   `json:"done"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	done, err := hs.TaskToggle(r.Context(), s.WorkspaceID, body.ID, body.Done)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if !done {
		httpx.JSON(w, 404, map[string]any{"ok": false, "error": "待办不存在"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}
