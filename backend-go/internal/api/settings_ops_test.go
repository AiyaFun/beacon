package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/bot"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
)

type fakeSMS struct{ phone, code string }

func (f *fakeSMS) SendCode(_ context.Context, phone, code string) error {
	f.phone, f.code = phone, code
	return nil
}

type fakeSender struct{ sent int }

func (f *fakeSender) Send(context.Context, bot.ChatKey, string) error { f.sent++; return nil }

// 批4：provider ping / 短信 / bots 诊断与测试闸 / 市场 / 注销闸 / chatgpt device fake。
func TestSettingsOpsGatesAndFakes(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	// provider ping fake
	mem.KeysProviders = []store.KeysProvider{{ID: "p1", TenantID: "t1", Label: "渠道", Vendor: "deepseek", BaseURL: "https://example.invalid/v1", Model: "m1", Status: "active", IsDefault: true, APIKeyEnc: "x"}}
	llmPingOverride = func(context.Context, store.KeysProvider, string) (string, error) { return "m1", nil }
	defer func() { llmPingOverride = nil }()
	rec := do(a, "POST", "/api/app/settings/keys/providers/test", h, `{"providerId":"p1"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("provider test: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/settings/keys/check-all", h, `{}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"passed":1`) {
		t.Fatalf("check-all: %d %s", rec.Code, rec.Body.String())
	}
	// 短信无配置 -> 501 带配置名；fake -> 200 且落码
	rec = do(a, "POST", "/api/app/settings/account/request-bind-code", h, `{"phone":"13800000000"}`)
	if rec.Code != 501 || !strings.Contains(rec.Body.String(), "BEACON_VOLC_SMS") {
		t.Fatalf("sms gate: %d %s", rec.Code, rec.Body.String())
	}
	fs := &fakeSMS{}
	smsSenderOverride = fs
	defer func() { smsSenderOverride = nil }()
	rec = do(a, "POST", "/api/app/settings/account/request-bind-code", h, `{"phone":"13800000000"}`)
	if rec.Code != 200 || fs.phone != "13800000000" || fs.code == "" {
		t.Fatalf("sms fake: %d %s %+v", rec.Code, rec.Body.String(), fs)
	}
	// 注销默认闸
	rec = do(a, "POST", "/api/app/settings/account/delete", h, `{"confirm":"DELETE"}`)
	if rec.Code != 501 || !strings.Contains(rec.Body.String(), "BEACON_GO_DELETION_ENABLED") {
		t.Fatalf("deletion gate: %d %s", rec.Code, rec.Body.String())
	}
	// bots/test 默认闸（防误发正式群）
	t.Setenv("BEACON_BOT_TEST_SEND", "")
	rec = do(a, "POST", "/api/app/settings/bots/test", h, `{"id":"b1","chatId":"c1"}`)
	if rec.Code != 501 {
		t.Fatalf("bot test gate: %d %s", rec.Code, rec.Body.String())
	}
	// 市场 fake
	marketFetchOverride = func() ([]marketItem, error) {
		return []marketItem{{Slug: "xhs", Name: "小红书技能", Version: "1"}}, nil
	}
	defer func() { marketFetchOverride = nil }()
	rec = do(a, "POST", "/api/app/skills/market/fetch", h, `{}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "小红书技能") {
		t.Fatalf("market fetch: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/skills/market/install", h, `{"slug":"xhs"}`)
	if rec.Code != 200 {
		t.Fatalf("market install: %d %s", rec.Code, rec.Body.String())
	}
	// chatgpt device fake
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"device_auth_id":"d1","user_code":"ABCD","interval":5}`))
	}))
	defer srv.Close()
	chatgptAuthBaseOverride = srv.URL
	defer func() { chatgptAuthBaseOverride = "" }()
	rec = do(a, "POST", "/api/app/settings/chatgpt/start-login", h, `{}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "ABCD") {
		t.Fatalf("chatgpt start: %d %s", rec.Code, rec.Body.String())
	}
	_ = llm.ErrNotMigrated
	_ = http.StatusOK
}
