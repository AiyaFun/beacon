package api

import (
	"net/http/httptest"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/config"
	"iyunci.cn/beacon/internal/store"
	"log/slog"
)

func TestTrackAndRunsActive(t *testing.T) {
	app := New(config.Config{}, store.NewMemory(), slog.Default())
	// track 白名单外 400、白名单内 204
	rec := httptest.NewRecorder()
	app.trackPost(rec, httptest.NewRequest("POST", "/api/track", strings.NewReader(`{"name":"nope"}`)), nil)
	if rec.Code != 400 {
		t.Fatalf("白名单外应 400 得 %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/track", strings.NewReader(`{"name":"landing_view","path":"/pricing?x=1","visitorId":"abc-1"}`))
	app.trackPost(rec, req, nil)
	if rec.Code != 204 {
		t.Fatalf("合法事件应 204 得 %d", rec.Code)
	}
	// runs/active 未登录 401
	rec = httptest.NewRecorder()
	app.runsActive(rec, httptest.NewRequest("GET", "/api/runs/active", nil), nil)
	if rec.Code != 401 {
		t.Fatalf("未登录应 401 得 %d", rec.Code)
	}
	if normalizeRunStatus("agent", "awaiting_confirm") != "waiting" || normalizeRunStatus("publish", "ready") != "waiting" || normalizeRunStatus("browser", "claimed") != "running" {
		t.Fatal("状态归一错")
	}
}
