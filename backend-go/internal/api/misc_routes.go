package api

// 残留 API 前缀承接（纯 Go 收尾 B）：/api/track、/api/runs/active、/api/media/{id}。
// 逐条对位 TS 路由口径；未迁的（/account/export、/auth/* 回调、/browser-op/relay）仍走 Next，见承接记录。

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/secrets"
	"iyunci.cn/beacon/internal/store"
)

var funnelEvents = map[string]bool{
	"landing_view": true, "demo_click": true, "code_sent": true, "register_ok": true,
	"persona_created": true, "first_recommendation": true, "download_click": true,
	"first_ingest": true, "pricing_view": true, "onboarding_done": true, "invite_accept": true,
}

var visitorIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// trackLimiter 每 IP 每分钟 60 次（与 TS 同口径，进程内计数）。
var trackHits = struct {
	sync.Mutex
	m map[string][]time.Time
}{m: map[string][]time.Time{}}

func trackAllow(ip string, now time.Time) bool {
	trackHits.Lock()
	defer trackHits.Unlock()
	cut := now.Add(-time.Minute)
	keep := trackHits.m[ip][:0]
	for _, t := range trackHits.m[ip] {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	if len(keep) >= 60 {
		trackHits.m[ip] = keep
		return false
	}
	trackHits.m[ip] = append(keep, now)
	return true
}

func (a *App) trackPost(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	ip := r.RemoteAddr
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		ip = strings.TrimSpace(strings.Split(xff, ",")[0])
	}
	if !trackAllow(ip, time.Now()) {
		w.WriteHeader(429)
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
	if len(raw) == 0 || len(raw) > 2048 {
		w.WriteHeader(400)
		return
	}
	var b struct {
		Name      string `json:"name"`
		Path      string `json:"path"`
		Meta      string `json:"meta"`
		VisitorID string `json:"visitorId"`
	}
	if json.Unmarshal(raw, &b) != nil || !funnelEvents[b.Name] {
		w.WriteHeader(400)
		return
	}
	path := strings.Split(strings.Split(b.Path, "?")[0], "#")[0]
	if len(path) > 1 {
		path = strings.TrimRight(path, "/")
	}
	if len(path) > 200 {
		path = path[:200]
	}
	meta := b.Meta
	if len(meta) > 60 {
		meta = meta[:60]
	}
	visitor := b.VisitorID
	if visitor != "" && !visitorIDRe.MatchString(visitor) {
		visitor = ""
	}
	if ms, ok := a.Store.(store.MiscRoutes); ok {
		day := time.Now().In(beijingLoc).Format("2006-01-02")
		_ = ms.FunnelInsert(r.Context(), b.Name, path, meta, visitor, day)
	}
	w.WriteHeader(204)
}

func normalizeRunStatus(kind, raw string) string {
	switch kind {
	case "agent":
		switch raw {
		case "awaiting_confirm", "waiting_browser":
			return "waiting"
		case "waiting_quota", "queued":
			return "running"
		case "running", "done", "failed", "cancelled":
			return raw
		}
		return "running"
	case "publish":
		switch raw {
		case "published":
			return "done"
		case "failed":
			return "failed"
		case "skipped":
			return "cancelled"
		}
		return "waiting"
	case "browser":
		switch raw {
		case "done":
			return "done"
		case "failed":
			return "failed"
		case "expired", "cancelled":
			return "cancelled"
		case "claimed":
			return "running"
		}
		return "waiting"
	default: // workflow
		switch raw {
		case "running", "done", "failed", "cancelled":
			return raw
		}
		return "running"
	}
}

var runKindLabel = map[string]string{"agent": "AI 执行", "workflow": "工作流", "collect": "采集", "publish": "发布", "browser": "浏览器任务"}

func (a *App) runsActive(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	ms, ok2 := a.Store.(store.MiscRoutes)
	if !ok2 {
		notMigrated(w, "runs store")
		return
	}
	rows, err := ms.RunsActive(r.Context(), s.WorkspaceID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	type outRow struct {
		ID        string `json:"id"`
		Kind      string `json:"kind"`
		KindLabel string `json:"kindLabel"`
		Title     string `json:"title"`
		Status    string `json:"status"`
		Detail    string `json:"detail,omitempty"`
		Href      string `json:"href"`
		Mine      bool   `json:"mine"`
		WaitingOn string `json:"waitingOn,omitempty"`
	}
	var out []outRow
	for _, row := range rows {
		st := normalizeRunStatus(row.Kind, row.RawStatus)
		if st != "waiting" && st != "running" {
			continue
		}
		o := outRow{ID: row.ID, Kind: row.Kind, KindLabel: runKindLabel[row.Kind], Title: row.Title, Status: st, Detail: row.Detail, Href: row.Href, Mine: true}
		if row.MemberID != "" && row.MemberID != s.MemberID {
			o.Mine = false
			o.WaitingOn = row.MemberName
		}
		out = append(out, o)
	}
	rank := map[string]int{"waiting": 0, "running": 1}
	sort.SliceStable(out, func(i, j int) bool { return rank[out[i].Status] < rank[out[j].Status] })
	if len(out) > 8 {
		out = out[:8]
	}
	if out == nil {
		out = []outRow{}
	}
	httpx.JSON(w, 200, map[string]any{"rows": out})
}

func (a *App) mediaGet(w http.ResponseWriter, r *http.Request, params map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	ms, ok2 := a.Store.(store.MiscRoutes)
	if !ok2 {
		notMigrated(w, "media store")
		return
	}
	data, mime, encrypted, found, err := ms.MediaRead(r.Context(), s.WorkspaceID, params["id"])
	if err != nil || !found {
		http.Error(w, "图片不存在", 404)
		return
	}
	if encrypted {
		plain, derr := secrets.DecryptBytes(data, a.Cfg.MasterKey, a.Cfg.IsProd())
		if derr != nil {
			http.Error(w, "图片无法读取", 500)
			return
		}
		data = plain
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, no-store")
	_, _ = w.Write(data)
}
