package api

import (
	"fmt"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/bot"
)

// 企微纯回复经被动回复（加密 XML）当场回；引擎类仍 501。
func TestWecomPassiveReplyHelp(t *testing.T) {
	a, mem := testApp(t)
	mem.Bots = map[string]bot.Integration{"corp1_42/wecom": {ID: "b2", WorkspaceID: "ws1", Provider: "wecom", Enabled: true, VerificationToken: "vtok", EncryptKey: testEncodingAESKey, AppSecret: "s3"}}
	a.SetBotStore(mem)
	botSeen.Reset()
	inner := `<xml><ToUserName><![CDATA[corp1]]></ToUserName><FromUserName><![CDATA[user9]]></FromUserName><MsgType><![CDATA[text]]></MsgType><Content><![CDATA[/帮助]]></Content><MsgId>777</MsgId></xml>`
	enc, err := bot.WecomEncrypt(testEncodingAESKey, inner, "corp1", []byte("0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	sig := bot.WecomSignature("vtok", "333", "nn3", enc)
	rec := do(a, "POST", fmt.Sprintf("/api/bot/wecom/events/corp1_42?msg_signature=%s&timestamp=333&nonce=nn3", sig), nil, `<xml><Encrypt><![CDATA[`+enc+`]]></Encrypt></xml>`)
	if rec.Code != 200 {
		t.Fatalf("被动回复应 200: %d %s", rec.Code, rec.Body.String())
	}
	encReply := bot.WecomExtractXML(rec.Body.String(), "Encrypt")
	if encReply == "" {
		t.Fatalf("响应应含 Encrypt: %s", rec.Body.String())
	}
	plain, err := bot.WecomDecrypt(testEncodingAESKey, encReply)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plain, "<MsgType><![CDATA[text]]></MsgType>") || !strings.Contains(plain, "/热点") {
		t.Fatalf("被动回复内容应为帮助文本: %s", plain)
	}
	if !strings.Contains(plain, "<ToUserName><![CDATA[user9]]></ToUserName>") {
		t.Fatalf("收发对调: %s", plain)
	}
}
