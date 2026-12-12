package api

// GET /api/account/export（纯 Go 收尾轮3-1）：对位 TS 同名路由。
// 权限 data.export（owner/admin）、同源闸 sec-fetch-site、按租户限流 10/小时、
// JSON 附件下载（双文件名）、no-store。导出包组装与脱敏口径在 store.BuildAccountExport。

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

var exportHits = struct {
	sync.Mutex
	m map[string][]time.Time
}{m: map[string][]time.Time{}}

func exportAllow(tenantID string, now time.Time) bool {
	exportHits.Lock()
	defer exportHits.Unlock()
	cut := now.Add(-time.Hour)
	keep := exportHits.m[tenantID][:0]
	for _, t := range exportHits.m[tenantID] {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	if len(keep) >= 10 {
		exportHits.m[tenantID] = keep
		return false
	}
	exportHits.m[tenantID] = append(keep, now)
	return true
}

func (a *App) accountExport(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "data.export") {
		return
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		httpx.JSON(w, 403, map[string]any{"ok": false, "error": "仅支持从站内发起导出"})
		return
	}
	if !exportAllow(s.TenantID, time.Now()) {
		httpx.JSON(w, 429, map[string]any{"ok": false, "error": "导出过于频繁，请稍后再试"})
		return
	}
	es, ok2 := a.Store.(store.ExportStore)
	if !ok2 {
		notMigrated(w, "export store")
		return
	}
	bundle, err := es.BuildAccountExport(r.Context(), s.TenantID, s.MemberID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	day := time.Now().In(beijingLoc).Format("2006-01-02")
	body, merr := json.MarshalIndent(bundle, "", "  ")
	if merr != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	cnName := fmt.Sprintf("烽火台数据导出_%s.json", day)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"beacon-export-%s.json\"; filename*=UTF-8''%s", day, cnName))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}
