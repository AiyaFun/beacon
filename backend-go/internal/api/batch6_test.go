package api

import (
	"strings"
	"testing"
)

func TestInternalRefundGates(t *testing.T) {
	app, _ := testApp(t)
	app.Cfg.Edition = "saas" // PaymentEnabled 仅 saas
	rec := do(app, "POST", "/api/internal/pay/refund", nil, `{"outTradeNo":"X1"}`)
	if rec.Code != 503 {
		t.Fatalf("未配 token 应 503, got %d %s", rec.Code, rec.Body.String())
	}
	app.Cfg.AdminToken = "test-admin-token-value"
	rec = do(app, "POST", "/api/internal/pay/refund", map[string]string{"x-beacon-admin-token": "wrong"}, `{"outTradeNo":"X1"}`)
	if rec.Code != 401 {
		t.Fatalf("错 token 应 401, got %d %s", rec.Code, rec.Body.String())
	}
	rec = do(app, "POST", "/api/internal/pay/refund", map[string]string{"x-beacon-admin-token": "test-admin-token-value"}, `{"outTradeNo":"NOPE"}`)
	if !strings.Contains(rec.Body.String(), "订单不存在") {
		t.Fatalf("对 token 后应查订单, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestV1BrowserTasksCreateAndList(t *testing.T) {
	app, _ := testApp(t)
	h := map[string]string{"Authorization": "Bearer bck_testtoken123"}
	rec := do(app, "POST", "/api/v1/browser-tasks", h, `{"kind":"evil_kind"}`)
	if rec.Code != 400 {
		t.Fatalf("非法 kind 应 400, got %d %s", rec.Code, rec.Body.String())
	}
	rec = do(app, "POST", "/api/v1/browser-tasks", h, `{"kind":"collect_competitor","competitor":"竞对甲"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"status":"pending"`) {
		t.Fatalf("合法排队应 pending, got %d %s", rec.Code, rec.Body.String())
	}
	rec = do(app, "POST", "/api/v1/browser-tasks", h, `{"kind":"collect_competitor","competitor":"不存在的人"}`)
	if rec.Code != 400 {
		t.Fatalf("竞对不在列表应 400, got %d", rec.Code)
	}
	rec = do(app, "GET", "/api/v1/browser-tasks", h, "")
	if rec.Code != 200 {
		t.Fatalf("列表应 200, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestExportSupportNeedsSession(t *testing.T) {
	app, _ := testApp(t)
	rec := do(app, "POST", "/api/app/workflows/health/export-support", nil, "")
	if rec.Code == 200 && strings.Contains(rec.Body.String(), `"json"`) {
		t.Fatalf("无会话不应导出: %s", rec.Body.String())
	}
}
