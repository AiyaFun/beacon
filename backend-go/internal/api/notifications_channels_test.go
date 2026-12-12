package api

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/secrets"
	"iyunci.cn/beacon/internal/store"
)

func TestNotificationsChannelsAndMembersMeta(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	enc, err := secrets.Encrypt(`{"appId":"cli_x","appSecret":"supersecretvalue"}`, "", false)
	if err != nil {
		t.Fatal(err)
	}
	mem.BotIntegrations = []store.BotRec{
		{ID: "b1", WorkspaceID: "ws1", Provider: "feishu", Label: "飞书自建", Enabled: true, SecretsEnc: enc, PushSchedule: "09:30"},
		{ID: "b2", WorkspaceID: "ws1", Provider: "feishu", Label: "停用号", Enabled: false},
	}
	mem.BotChatsSeed = []store.BotChatRow{{IntegrationID: "b1", ChatID: "oc_1", ChatType: "group", MsgCount: 7, Senders: `[{"name":"小明"}]`}}
	mem.WfTemplates = []store.WfTemplateRec{{ID: "wf1", Name: "选题助手", Emoji: "🎯", IsBuiltin: true, Enabled: true}}
	rec := do(a, "GET", "/api/app/notifications/channels", h, "")
	if rec.Code != 200 {
		t.Fatalf("channels: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{`"configured":2`, `"active":1`, "飞书自建", `"hasAppSecret":true`, "选题助手", `"msgCount":7`, "小明"} {
		if !strings.Contains(body, want) {
			t.Fatalf("channels 缺 %s: %s", want, body)
		}
	}
	if strings.Contains(body, "supersecretvalue") {
		t.Fatal("密钥明文不得下发")
	}
	// SPA 壳
	for _, p := range []string{"/app-spa/notifications", "/app-spa/members"} {
		rec = do(a, "GET", p, nil, "")
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "样板页") {
			t.Fatalf("spa %s: %d", p, rec.Code)
		}
	}
	// members meta
	rec = do(a, "GET", "/api/app/members", h, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"canManage":true`) || !strings.Contains(rec.Body.String(), `"billedSeats"`) {
		t.Fatalf("members meta: %d %s", rec.Code, rec.Body.String())
	}
}
