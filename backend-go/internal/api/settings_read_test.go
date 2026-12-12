package api

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

func TestSettingsReadFaces(t *testing.T) {
	a, mem := testApp(t)
	mem.Sessions = map[string]store.Session{"tok1": {MemberID: "m1", TenantID: "t1", WorkspaceID: "ws1", AccountID: "acc1", Role: "owner", Plan: "standard"}}
	mem.KeysProviders = []store.KeysProvider{
		{ID: "p1", TenantID: "t1", Label: "测试渠道", Vendor: "deepseek", BaseURL: "https://api.example.com", Model: "deepseek-chat", Region: "domestic", Status: "ok", IsDefault: true, APIKeyEnc: "not-a-real-ciphertext"},
	}
	h := map[string]string{"Cookie": "beacon_session=tok1"}
	for _, u := range []string{"/api/app/settings", "/api/app/settings/keys", "/api/app/settings/account"} {
		rec := do(a, "GET", u, nil, "")
		if rec.Code != 401 {
			t.Fatalf("%s unauth 应 401 得 %d", u, rec.Code)
		}
		rec = do(a, "GET", u, h, "")
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) {
			t.Fatalf("%s auth: %d %s", u, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "not-a-real-ciphertext") || strings.Contains(rec.Body.String(), "apiKeyEnc") {
			t.Fatalf("%s 泄漏 enc: %s", u, rec.Body.String())
		}
	}
	rec := do(a, "GET", "/api/app/settings/keys", h, "")
	if !strings.Contains(rec.Body.String(), `"maskedKey":"****"`) {
		t.Fatalf("掩码口径: %s", rec.Body.String())
	}
	rec = do(a, "GET", "/api/app/settings", h, "")
	for _, want := range []string{`"automation"`, `"competitorBoard"`, `"enabledJobs"`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("settings 缺 %s: %s", want, rec.Body.String())
		}
	}
	if got := maskKey("sk-1234567890abcd"); got != "sk-1····abcd" {
		t.Fatalf("maskKey: %s", got)
	}
	if maskKey("short") != "****" {
		t.Fatal("短 key 应全遮")
	}
}
