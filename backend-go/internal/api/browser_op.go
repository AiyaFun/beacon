package api

// /api/browser-op/relay（纯 Go 收尾轮3-2）：对位 TS 同名路由（页面中继）。
// 鉴权=登录态；POST 需 content.create；只准操作自己发起的会话；confirm 只解一次。

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

var opActionLabel = map[string]string{"read": "读这一页", "navigate": "打开网址", "click": "点一下", "type": "填写", "scroll": "滚动", "wait": "等一会儿", "done": "完成"}

func (a *App) opStore() (store.OpSessionStore, bool) {
	os_, ok := a.Store.(store.OpSessionStore)
	return os_, ok
}

func opView(s *store.OpSessionRec) map[string]any {
	var logArr any = []any{}
	_ = json.Unmarshal([]byte(s.Log), &logArr)
	var await any
	if s.HasAwait {
		var m map[string]any
		if json.Unmarshal([]byte(s.AwaitConfirm), &m) == nil {
			await = m
		}
	}
	return map[string]any{"id": s.ID, "origin": s.Origin, "status": s.Status, "steps": s.Steps, "log": logArr, "awaitConfirm": await}
}

func (a *App) browserOpRelayGet(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	ops, ok2 := a.opStore()
	if !ok2 {
		notMigrated(w, "browser-op store")
		return
	}
	sess, err := ops.ActiveOpSession(r.Context(), s.WorkspaceID, s.MemberID)
	if err != nil || sess == nil {
		httpx.JSON(w, 200, map[string]any{"ok": true, "session": nil, "step": nil})
		return
	}
	raw, _ := ops.TakeOpStep(r.Context(), sess.ID)
	var step any
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &step)
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "session": opView(sess), "step": step})
}

func (a *App) browserOpRelayPost(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !canRole(s.Role, "content.create") {
		httpx.JSON(w, 403, map[string]any{"ok": false, "error": "当前角色不能操作浏览器"})
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 300_000))
	if len(raw) > 200_000 {
		httpx.JSON(w, 413, map[string]any{"ok": false, "error": "页面内容太大"})
		return
	}
	var body map[string]any
	if json.Unmarshal(raw, &body) != nil {
		body = map[string]any{}
	}
	sessionID, _ := body["sessionId"].(string)
	if sessionID == "" {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "缺少 sessionId"})
		return
	}
	ops, ok2 := a.opStore()
	if !ok2 {
		notMigrated(w, "browser-op store")
		return
	}
	sess, err := ops.GetOpSession(r.Context(), sessionID)
	if err != nil || sess == nil || sess.WorkspaceID != s.WorkspaceID || sess.CreatedBy != s.MemberID {
		httpx.JSON(w, 404, map[string]any{"ok": false, "error": "这条操作会话不存在，或不是你发起的"})
		return
	}
	action, _ := body["action"].(string)
	if action == "" {
		action = "result"
	}
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	logEntry := func(what string, okFlag bool, note string) string {
		m := map[string]any{"at": now, "what": what, "ok": okFlag}
		if note != "" {
			m["note"] = note
		}
		b, _ := json.Marshal(m)
		return string(b)
	}
	if action == "abort" {
		reason, _ := body["reason"].(string)
		if len([]rune(reason)) > 200 {
			reason = string([]rune(reason)[:200])
		}
		entry := logEntry("操作已中止", false, reason)
		_ = ops.EndOpSession(r.Context(), sessionID, "aborted", entry)
		httpx.JSON(w, 200, map[string]any{"ok": true, "stopped": true})
		return
	}
	if action == "confirm" {
		if !sess.HasAwait {
			httpx.JSON(w, 409, map[string]any{"ok": false, "error": "现在没有等确认的动作"})
			return
		}
		var info struct {
			Label string `json:"label"`
		}
		_ = json.Unmarshal([]byte(sess.AwaitConfirm), &info)
		result, _ := json.Marshal(map[string]any{"ok": true, "confirmedByUser": true, "label": info.Label})
		_ = ops.PutOpResult(r.Context(), sessionID, string(result), "", logEntry("你确认了「"+info.Label+"」", true, ""))
		httpx.JSON(w, 200, map[string]any{"ok": true})
		return
	}
	if !store.OpIsAlive(sess, time.Now()) {
		httpx.JSON(w, 409, map[string]any{"ok": false, "error": "这条操作会话已经不在活动状态"})
		return
	}
	resultMap, _ := body["result"].(map[string]any)
	if resultMap == nil {
		resultMap = map[string]any{}
	}
	stepAction, _ := body["stepAction"].(string)
	if stepAction == "" {
		stepAction = "read"
	}
	label := opActionLabel[stepAction]
	if label == "" {
		label = stepAction
	}
	what, _ := body["what"].(string)
	if what == "" {
		what = label
	}
	if len([]rune(what)) > 160 {
		what = string([]rune(what)[:160])
	}
	okFlag := resultMap["ok"] == true
	note, _ := resultMap["error"].(string)
	if len([]rune(note)) > 200 {
		note = string([]rune(note)[:200])
	}
	resultBytes, _ := json.Marshal(resultMap)
	await := ""
	if resultMap["needConfirm"] == true {
		ab, _ := json.Marshal(map[string]any{"label": anyStr(resultMap["label"]), "why": anyStr(resultMap["why"])})
		await = string(ab)
	}
	_ = ops.PutOpResult(r.Context(), sessionID, string(resultBytes), await, logEntry(what, okFlag, note))
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func anyStr(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}
