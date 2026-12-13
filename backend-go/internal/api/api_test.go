package api

import (
	"encoding/json"
	"iyunci.cn/beacon/internal/config"
	"iyunci.cn/beacon/internal/store"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testApp(t *testing.T) (*App, *store.Memory) {
	t.Helper()
	mem := store.NewMemory()
	tok := "bcn_testtoken123"
	mem.Ingest[tok] = store.IngestAuth{Workspace: store.Workspace{ID: "ws1", TenantID: "t1", Name: "测试工作区"}}
	mem.API["bck_testtoken123"] = store.APIPrincipal{TokenID: "at1", MemberID: "m1", MemberName: "甲", Role: "owner", Status: "active", TenantID: "t1", WorkspaceID: "ws1", AccountID: "acc1"}
	now := time.Now()
	mem.Competitors["ws1"] = []store.Competitor{{ID: "c1", Platform: "douyin", Handle: "h1", Name: "竞对甲"}}
	mem.Accounts["ws1"] = []store.Account{{ID: "acc1", Name: "主号", Platform: "douyin", Handle: "me", Status: "active"}}
	long := strings.Repeat("答", 250)
	mem.Runs["ws1"] = []store.Run{{ID: "r1", Goal: "写一篇", Status: "running", Answer: &long, CreatedAt: now}}
	mem.Publish = []store.PublishTask{{ID: "p1", Platform: "douyin", Status: "ready", Title: "标题", Content: "正文", Extra: `{"tags":["a"],"topics":[],"firstComment":"首评"}`}}
	mem.Tasks["bt1"] = store.BrowserTask{ID: "bt1", Kind: "open_and_read", Status: "pending", Origin: "api", CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(48 * time.Hour)}
	cfg := config.Config{Edition: "appliance", DownloadsDir: t.TempDir()}
	return New(cfg, mem, slog.Default()), mem
}
func do(a *App, method, path string, headers map[string]string, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	a.Router().ServeHTTP(rec, req)
	return rec
}

const ingestH = "x-beacon-ingest-token"

func TestHealthPublicShape(t *testing.T) {
	a, _ := testApp(t)
	rec := do(a, "GET", "/api/health", nil, "")
	if rec.Code != 200 {
		t.Fatalf("code=%d", rec.Code)
	}
	var b map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	if b["status"] != "ok" {
		t.Fatalf("%v", b)
	}
	if _, ok := b["checks"]; ok {
		t.Fatal("无 token 不应给 checks 详情（与 TS 一致）")
	}
}
func TestIngestAuthFail(t *testing.T) {
	a, _ := testApp(t)
	rec := do(a, "GET", "/api/ingest/competitor", nil, "")
	if rec.Code != 401 {
		t.Fatalf("%d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "采集令牌无效") {
		t.Fatalf("%s", rec.Body.String())
	}
}
func TestIngestHandshakeAndLists(t *testing.T) {
	a, _ := testApp(t)
	h := map[string]string{ingestH: "bcn_testtoken123"}
	rec := do(a, "GET", "/api/ingest/competitor", h, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "测试工作区") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "GET", "/api/ingest/competitor/list", h, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"collectable":true`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "GET", "/api/ingest/self/accounts", h, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "主号") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "GET", "/api/ingest/tasks", h, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"supports":[]`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}
func TestIngestVersionPublic(t *testing.T) {
	a, _ := testApp(t)
	rec := do(a, "GET", "/api/ingest/version", nil, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatal("缺 CORS")
	}
}
func TestPublishFlow(t *testing.T) {
	a, _ := testApp(t)
	h := map[string]string{ingestH: "bcn_testtoken123"}
	rec := do(a, "GET", "/api/publish/tasks?platform=douyin", h, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "首评") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", "/api/publish/receipt", h, `{"taskId":"p1","status":"filled"}`)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", "/api/publish/receipt", h, `{"taskId":"p1","status":"published_x"}`)
	if rec.Code != 400 {
		t.Fatalf("非法状态应400, 得%d", rec.Code)
	}
}
func TestV1BearerAndEditionGate(t *testing.T) {
	a, _ := testApp(t)
	h := map[string]string{"Authorization": "Bearer bck_testtoken123"}
	rec := do(a, "GET", "/api/v1/runs", h, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "runId") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	// 答案截断 200 字 + …
	if !strings.Contains(rec.Body.String(), "…") {
		t.Fatal("列表答案应截断")
	}
	rec = do(a, "GET", "/api/v1/runs/r1", h, "")
	if rec.Code != 200 {
		t.Fatalf("%d", rec.Code)
	}
	rec = do(a, "GET", "/api/v1/browser-tasks/bt1", h, "")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", "/api/v1/runs", h, `{"goal":"x"}`)
	if rec.Code != 501 {
		t.Fatalf("agent 未迁应501, 得%d", rec.Code)
	}
	// saas 形态现已开放对外 MCP/v1；仅显式设置 BEACON_PUBLIC_API_DISABLED=1 时返回 404
	a.Cfg.Edition = "saas"
	rec = do(a, "GET", "/api/v1/runs", h, "")
	if rec.Code != 200 {
		t.Fatalf("saas 应开放 MCP 200 得%d", rec.Code)
	}
	t.Setenv("BEACON_PUBLIC_API_DISABLED", "1")
	rec = do(a, "GET", "/api/v1/runs", h, "")
	if rec.Code != 404 {
		t.Fatalf("显式关闭对外 API 应404 得%d", rec.Code)
	}
}
func TestPayAndBotStubFailClosed(t *testing.T) {
	a, _ := testApp(t)
	a.Cfg.Edition = "saas"
	rec := do(a, "POST", "/api/pay/notify", nil, `{}`)
	if rec.Code != 503 {
		t.Fatalf("支付未迁应503 fail-closed, 得%d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", "/api/bot/feishu/events/k1", nil, `{}`)
	if rec.Code != 501 {
		t.Fatalf("%d", rec.Code)
	}
	// chat/stream 已落网关骨架：未登录 401（真上游未接时登录后 501，见 sse_test.go）
	rec = do(a, "POST", "/api/chat/stream", nil, `{}`)
	if rec.Code != 401 {
		t.Fatalf("%d", rec.Code)
	}
}
