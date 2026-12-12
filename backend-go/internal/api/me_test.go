package api

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

func TestMeAndSpaShell(t *testing.T) {
	a, mem := testApp(t)
	mem.Sessions = map[string]store.Session{"tok1": {MemberID: "m1", TenantID: "t1", WorkspaceID: "ws1", AccountID: "acc1", MemberName: "测试员", Role: "owner", Plan: "standard"}}
	// 未登录 /api/app/me → 401
	rec := do(a, "GET", "/api/app/me", nil, "")
	if rec.Code != 401 || !strings.Contains(rec.Body.String(), `"未登录"`) {
		t.Fatalf("me unauth: %d %s", rec.Code, rec.Body.String())
	}
	// 带会话 → 身份摘要
	rec = do(a, "GET", "/api/app/me", map[string]string{"Cookie": "beacon_session=tok1"}, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"memberName":"测试员"`) || !strings.Contains(rec.Body.String(), `"role":"owner"`) {
		t.Fatalf("me auth: %d %s", rec.Code, rec.Body.String())
	}
	// SPA 壳直出：带守卫调用与 noindex
	rec = do(a, "GET", "/app-spa/settings", nil, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "/api/app/me") || !strings.Contains(rec.Body.String(), "noindex") {
		t.Fatalf("spa shell: %d", rec.Code)
	}
	// 四读面在未登录时均 401（守卫送登录的依据）
	for _, u := range []string{"/api/app/settings/api-tokens", "/api/app/members", "/api/app/notifications", "/api/app/billing"} {
		rec = do(a, "GET", u, nil, "")
		if rec.Code != 401 {
			t.Fatalf("%s unauth 应 401 得 %d", u, rec.Code)
		}
	}
}
