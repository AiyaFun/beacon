package api

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/bot"
	"iyunci.cn/beacon/internal/llm"
)

// 飞书入站在已验签基础上接 Decide 与纯文本回复契约：FakeSender 验证回复文本；生产默认发送闸门 501。
func TestFeishuInboundReplyContract(t *testing.T) {
	a, mem := testApp(t)
	mem.Bots = map[string]bot.Integration{"fk1/feishu": {ID: "f1", WorkspaceID: "ws1", Provider: "feishu", Enabled: true, VerificationToken: "vtok"}}
	a.SetBotStore(mem)
	botSeen.Reset()
	fake := &bot.FakeSender{}
	botReplySender = fake
	defer func() { botReplySender = bot.NotMigratedSender{} }()

	body := `{"header":{"event_type":"im.message.receive_v1","token":"vtok"},"event":{"sender":{"sender_id":{"open_id":"ou1"}},"message":{"message_id":"m1","chat_id":"oc1","chat_type":"group","message_type":"text","content":"{\"text\":\"/帮助\"}"}}}`
	rec := do(a, "POST", "/api/bot/feishu/events/fk1", nil, body)
	if rec.Code != 200 {
		t.Fatalf("fake 发送成功应 200: %d %s", rec.Code, rec.Body.String())
	}
	if len(fake.Sent) != 1 || !strings.Contains(fake.Sent[0].Text, "烽火台机器人") {
		t.Fatalf("回复契约: %+v", fake.Sent)
	}
	// 自由对话走 llm 上游 fake
	llmUpstreamOverride = &llm.FakeUpstream{Text: "群里你好"}
	defer func() { llmUpstreamOverride = nil }()
	body2 := `{"header":{"event_type":"im.message.receive_v1","token":"vtok"},"event":{"sender":{"sender_id":{"open_id":"ou1"}},"message":{"message_id":"m2","chat_id":"oc1","chat_type":"group","message_type":"text","content":"{\"text\":\"/问 今天写什么\"}"}}}`
	rec = do(a, "POST", "/api/bot/feishu/events/fk1", nil, body2)
	if rec.Code != 200 || len(fake.Sent) != 2 || fake.Sent[1].Text != "群里你好" {
		t.Fatalf("自由对话 fake: %d %+v", rec.Code, fake.Sent)
	}
	// 默认发送闸门：回复算出了也不假装发出去
	botReplySender = bot.NotMigratedSender{}
	body3 := `{"header":{"event_type":"im.message.receive_v1","token":"vtok"},"event":{"sender":{"sender_id":{"open_id":"ou1"}},"message":{"message_id":"m3","chat_id":"oc1","chat_type":"group","message_type":"text","content":"{\"text\":\"/帮助\"}"}}}`
	rec = do(a, "POST", "/api/bot/feishu/events/fk1", nil, body3)
	if rec.Code != 501 {
		t.Fatalf("主动发送未迁应 501 得 %d %s", rec.Code, rec.Body.String())
	}
}

// 钉钉入站同样接 Decide+回复契约。
func TestDingtalkInboundReplyContract(t *testing.T) {
	a, mem := testApp(t)
	mem.Bots = map[string]bot.Integration{"dk1/dingtalk": {ID: "d1", WorkspaceID: "ws1", Provider: "dingtalk", Enabled: true}}
	a.SetBotStore(mem)
	botSeen.Reset()
	fake := &bot.FakeSender{}
	botReplySender = fake
	defer func() { botReplySender = bot.NotMigratedSender{} }()
	body := `{"msgtype":"text","msgId":"dm1","conversationId":"cv1","senderStaffId":"st1","text":{"content":"/帮助"}}`
	rec := do(a, "POST", "/api/bot/dingtalk/events/dk1", nil, body)
	if rec.Code != 200 || len(fake.Sent) != 1 || !strings.Contains(fake.Sent[0].Text, "烽火台机器人") {
		t.Fatalf("钉钉回复契约: %d %+v %s", rec.Code, fake.Sent, rec.Body.String())
	}
}
