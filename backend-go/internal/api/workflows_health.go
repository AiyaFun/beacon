package api

import (
	"encoding/json"
	"net/http"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// POST /api/app/workflows/health/export-support（批6，对位 TS actExportSupportBundle）：
// 只读脱敏诊断包：健康聚合的 Go 可得面（计划/近 20 次运行/浏览器任务近况 + 形态/版本）。
// 不含任何密钥字段（构造上就不取 secrets），session + content.view 闸。
func (a *App) wfExportSupport(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.view") {
		return
	}
	bundle := map[string]any{
		"generatedAt": time.Now().UTC().Format(time.RFC3339),
		"edition":     a.Cfg.Edition,
		"queue":       "go-scheduler",
	}
	if data, dok := a.Store.(store.AgentData); dok {
		if rows, err := data.ListAgentSchedules(r.Context(), s.WorkspaceID); err == nil {
			bundle["schedules"] = rows
		}
		if tasks, err := data.ListAgentBrowserTasks(r.Context(), s.WorkspaceID, 20); err == nil {
			bundle["recentBrowserTasks"] = tasks
		}
	}
	if runs, err := a.Store.ListRuns(r.Context(), s.WorkspaceID, 20); err == nil {
		bundle["recentRuns"] = runs
	}
	raw, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "json": string(raw)})
}
