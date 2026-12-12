package api

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

// 轮16组4：notifications 完整编辑表单的合成验证 —— 表单同构 body 保存、掩码口径、
// replyOnly 清空推送、测试发送闸门（不真发）。
func TestNotificationsFormSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	// 完整表单 body（与 spa_notifications 表单字段同名同构）
	body := `{"provider":"feishu","botMode":"app","label":"运营群","appId":"cli_test123","appSecret":"appsec","signSecret":"signsec","verificationToken":"vtok","encryptKey":"ekey","pushEvents":["daily_recommend","hot_ready","bogus"],"pushSchedule":"08:30","allowCommands":["chat","hot","bogus"],"agentTemplateId":""}`
	code, b := postJSON(a, h, "/api/app/settings/bots/save", body)
	if code != 200 || !strings.Contains(b, `"ok":true`) {
		t.Fatalf("save: %d %s", code, b)
	}
	if len(mem.BotIntegrations) != 1 {
		t.Fatalf("bots=%d", len(mem.BotIntegrations))
	}
	bot := mem.BotIntegrations[0]
	// channels 读面：只回有无+掩码，绝不回明文
	ch := do(a, "GET", "/api/app/notifications/channels", h, "").Body.String()
	for _, plain := range []string{"appsec", "signsec", "vtok", "ekey"} {
		if strings.Contains(ch, plain) {
			t.Fatalf("明文泄漏 %s: %s", plain, ch)
		}
	}
	if !strings.Contains(ch, `"hasAppSecret":true`) || !strings.Contains(ch, `"pushSchedule":"08:30"`) {
		t.Fatalf("channels: %s", ch)
	}
	if strings.Contains(ch, "bogus") {
		t.Fatalf("非法事件/命令应被清洗: %s", ch)
	}
	// 留空=保持原值（表单编辑时密码框留空）
	_, b2 := postJSON(a, h, "/api/app/settings/bots/save", `{"id":"`+bot.ID+`","provider":"feishu","botMode":"app","label":"运营群改名","appId":"cli_test123","pushEvents":["daily_recommend"],"pushSchedule":"09:00","allowCommands":["hot"]}`)
	if !strings.Contains(b2, `"ok":true`) {
		t.Fatalf("update: %s", b2)
	}
	dec := a.readBotSecretsMap(mem.BotIntegrations[0].SecretsEnc)
	if dec["appSecret"] != "appsec" || dec["signSecret"] != "signsec" {
		t.Fatalf("留空应保旧: %v", dec)
	}
	if mem.BotIntegrations[0].Label != "运营群改名" {
		t.Fatalf("label: %+v", mem.BotIntegrations[0])
	}
	// 测试发送：无 env 闸 → 501 如实，绝不真发
	t.Setenv("BEACON_BOT_TEST_SEND", "")
	code3, b3 := postJSON(a, h, "/api/app/settings/bots/test", `{"id":"`+bot.ID+`","chatId":"oc_fake","text":"hi"}`)
	if code3 != 501 || !strings.Contains(b3, "闸未开") {
		t.Fatalf("test gate: %d %s", code3, b3)
	}
	// wechat_kf（replyOnly/对外）：pushEvents 被清空（TS 同口径，不假推）
	_, b4 := postJSON(a, h, "/api/app/settings/bots/save", `{"provider":"wechat_kf","label":"客服","appId":"wwcorp1","appSecret":"kfsec","pushEvents":["daily_recommend"],"allowCommands":["topic"]}`)
	if !strings.Contains(b4, `"ok":true`) {
		t.Fatalf("kf save: %s", b4)
	}
	var kf *struct{ PushEvents string }
	_ = kf
	found := false
	for i := range mem.BotIntegrations {
		if mem.BotIntegrations[i].Provider == "wechat_kf" {
			found = true
			if mem.BotIntegrations[i].PushEvents != "[]" {
				t.Fatalf("replyOnly 应清空推送: %s", mem.BotIntegrations[i].PushEvents)
			}
		}
	}
	if !found {
		t.Fatalf("kf 未落库")
	}
	// viewer 只读角色不能保存（byok.manage）
	mem.Sessions["tokV"] = store.Session{MemberID: "m-viewer", TenantID: "t1", WorkspaceID: "ws1", AccountID: "acc1", Role: "viewer"}
	code5, _ := postJSON(a, map[string]string{"Cookie": "beacon_session=tokV"}, "/api/app/settings/bots/save", `{"provider":"slack","botMode":"webhook","webhookUrl":"https://hooks.slack.com/x"}`)
	if code5 == 200 {
		t.Fatalf("viewer 不应能保存: %d", code5)
	}
}
