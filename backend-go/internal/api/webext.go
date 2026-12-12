package api

import (
	"encoding/json"
	"net/http"

	"iyunci.cn/beacon/internal/agenttools"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── 网页 extension 域（(app)/extension/actions.ts 三动作）+ desktop 域闸门 ──
// 已迁：actToggleAgentTool、actCancelBrowserTask、actSetBrowserRead。
// 闸门：desktop 的 actCheckUpdate/actStartUpdate 涉及整机升级（下载/校验/重启本机服务），
//       Go 版不硬切，明确 501，继续走 TS（lib/appliance/update 的形态/来源/降级闸未迁）。

// agentToolNames 对位 TS AGENT_TOOLS 全集：以 Go 注册表为准（53 项），开关不再只认旧 16 个。
var agentToolNames = func() map[string]bool {
	m := map[string]bool{}
	for _, n := range agenttools.BuildRegistry(agenttools.Backend{}).Names() {
		m[n] = true
	}
	return m
}()

func (a *App) webAppStore(w http.ResponseWriter) (store.WebAppStore, bool) {
	ss, ok := a.Store.(store.WebAppStore)
	if !ok {
		notMigrated(w, "webapp store")
		return nil, false
	}
	return ss, true
}

// writeToolConfig 与 TS 一致：启用=删键（缺省全开），关闭=写 false；损坏/非对象 JSON 当空。
func writeToolConfig(current, name string, enabled bool) string {
	parsed := map[string]any{}
	if current != "" {
		var v any
		if err := json.Unmarshal([]byte(current), &v); err == nil {
			if m, ok := v.(map[string]any); ok {
				parsed = m
			}
		}
	}
	if enabled {
		delete(parsed, name)
	} else {
		parsed[name] = false
	}
	b, _ := json.Marshal(parsed)
	return string(b)
}

func (a *App) extToggleTool(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	if !demoGuard(w, s) {
		return
	}
	var body struct {
		Name    string `json:"name"`
		Enabled bool   `json:"enabled"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if !agentToolNames[body.Name] {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "没有名为 " + body.Name + " 的能力"})
		return
	}
	ss, ok := a.webAppStore(w)
	if !ok {
		return
	}
	cur, _, err := ss.GetWorkspaceConfig(r.Context(), s.WorkspaceID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if err := ss.SetAgentToolConfig(r.Context(), s.WorkspaceID, writeToolConfig(cur, body.Name, body.Enabled)); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) extCancelTask(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	if !demoGuard(w, s) {
		return
	}
	var body struct {
		TaskID string `json:"taskId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.webAppStore(w)
	if !ok {
		return
	}
	// 注：TS 取消成功后还有 wake() 叫醒等待者，Go 版未迁该旁路（任务状态本身已落 cancelled）。
	done, err := ss.CancelPendingBrowserTask(r.Context(), s.WorkspaceID, body.TaskID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if !done {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "这个任务已经在跑或已结束，取消不了"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) extSetBrowserRead(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	if !demoGuard(w, s) {
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.webAppStore(w)
	if !ok {
		return
	}
	if err := ss.SetBrowserReadEnabled(r.Context(), s.WorkspaceID, body.Enabled); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) desktopUpdateStub(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if _, ok := a.requireSession(w, r); !ok {
		return
	}
	httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_migrated", "error": "整机更新（下载/校验/重启）未迁到 Go，继续走 TS"})
}
