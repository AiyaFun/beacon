package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/secrets"
	"iyunci.cn/beacon/internal/store"
)

func TestCheckAllRowsParity(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	llmPingOverride = func(context.Context, store.KeysProvider, string) (string, error) { return "m1", nil }
	defer func() { llmPingOverride = nil }()
	checkBotTokenOverride = func(_ context.Context, provider, _, _ string) (bool, string) { return true, "" }
	defer func() { checkBotTokenOverride = nil }()
	mem.KeysProviders = []store.KeysProvider{{ID: "p1", TenantID: "t1", Label: "渠道", Vendor: "deepseek", BaseURL: "https://example.invalid/v1", Model: "m1", Status: "active", IsDefault: true, APIKeyEnc: "x"}}
	wh := "https://example.invalid/hook"
	mem.BotIntegrations = []store.BotRec{
		{ID: "b1", WorkspaceID: "ws1", Provider: "feishu", Label: "飞书自建", Enabled: true, SecretsEnc: "{}"},
		{ID: "b2", WorkspaceID: "ws1", Provider: "other", Label: "纯Webhook", Enabled: true, WebhookURL: &wh},
		{ID: "b3", WorkspaceID: "ws1", Provider: "feishu", Label: "停用号", Enabled: false},
	}
	// 给 b1 塞自建凭据：走 readBotSecretsMap 的明文 JSON 降级口径
	enc, err := secrets.Encrypt(`{"appId":"cli_x","appSecret":"s"}`, "", false)
	if err != nil {
		t.Fatal(err)
	}
	mem.BotIntegrations[0].SecretsEnc = enc
	rec := do(a, "POST", "/api/app/settings/keys/check-all", h, `{}`)
	if rec.Code != 200 {
		t.Fatalf("check-all: %d %s", rec.Code, rec.Body.String())
	}
	var v struct {
		Report struct {
			Rows []checkRow `json:"rows"`
		} `json:"report"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	byName := map[string]checkRow{}
	for _, r := range v.Report.Rows {
		byName[r.Name] = r
	}
	must := func(name, state string) {
		r, ok := byName[name]
		if !ok || r.State != state {
			t.Fatalf("row %s 期望 %s，得 %+v", name, state, r)
		}
	}
	must("模型渠道 · 渠道", "ok")
	must("生图渠道", "idle")
	must("公众号发布通道", "idle")
	must("机器人 · 飞书自建", "ok")
	must("机器人 · 纯Webhook", "warn")
	must("机器人 · 停用号", "idle")
	must("语义向量", "warn")
	if _, ok := byName["插件采集令牌"]; !ok {
		t.Fatal("缺采集令牌行")
	}
	if strings.Contains(rec.Body.String(), "s\"") && strings.Contains(rec.Body.String(), "appSecret") {
		t.Fatal("响应不应回显密钥")
	}
}
