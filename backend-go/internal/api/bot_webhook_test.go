package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/bot"
)

const testEncodingAESKey = "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG"

func TestWecomWebhookVerify(t *testing.T) {
	a, mem := testApp(t)
	mem.Bots = map[string]bot.Integration{"corp1_42/wecom": {ID: "b2", WorkspaceID: "ws1", Provider: "wecom", Enabled: true, VerificationToken: "vtok", EncryptKey: testEncodingAESKey, AppSecret: "s3"}}
	a.SetBotStore(mem)
	botSeen.Reset()
	// GET 握手：签名对 → 回解密明文
	encEcho, err := bot.WecomEncrypt(testEncodingAESKey, "echo-plain-1", "corp1", []byte("0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	sig := bot.WecomSignature("vtok", "111", "nn", encEcho)
	path := fmt.Sprintf("/api/bot/wecom/events/corp1_42?msg_signature=%s&timestamp=111&nonce=nn&echostr=%s", sig, url.QueryEscape(encEcho))
	rec := do(a, "GET", path, nil, "")
	if rec.Code != 200 || rec.Body.String() != "echo-plain-1" {
		t.Fatalf("握手: %d %s", rec.Code, rec.Body.String())
	}
	// 签名错 → 401
	rec = do(a, "GET", "/api/bot/wecom/events/corp1_42?msg_signature=bad&timestamp=111&nonce=nn&echostr="+url.QueryEscape(encEcho), nil, "")
	if rec.Code != 401 {
		t.Fatalf("bad sig 应 401 得 %d", rec.Code)
	}
	// POST 文本：验签+解密+去重通过 → handleInbound 501；重投第二次 → success 去重
	inner := `<xml><ToUserName><![CDATA[corp1]]></ToUserName><FromUserName><![CDATA[user1]]></FromUserName><MsgType><![CDATA[text]]></MsgType><Content><![CDATA[/热点]]></Content><MsgId>12345</MsgId></xml>`
	enc, err := bot.WecomEncrypt(testEncodingAESKey, inner, "corp1", []byte("0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	sig2 := bot.WecomSignature("vtok", "222", "nn2", enc)
	pp := fmt.Sprintf("/api/bot/wecom/events/corp1_42?msg_signature=%s&timestamp=222&nonce=nn2", sig2)
	body := `<xml><Encrypt><![CDATA[` + enc + `]]></Encrypt></xml>`
	rec = do(a, "POST", pp, nil, body)
	if rec.Code != 501 || !strings.Contains(rec.Body.String(), "not_migrated") {
		t.Fatalf("验后应 501: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", pp, nil, body)
	if rec.Code != 200 || rec.Body.String() != "success" {
		t.Fatalf("重投应去重 success: %d %s", rec.Code, rec.Body.String())
	}
	// 非文本事件 → success 不处理
	inner2 := `<xml><MsgType><![CDATA[event]]></MsgType></xml>`
	enc2, _ := bot.WecomEncrypt(testEncodingAESKey, inner2, "corp1", []byte("0123456789abcdef"))
	sig3 := bot.WecomSignature("vtok", "222", "nn2", enc2)
	rec = do(a, "POST", fmt.Sprintf("/api/bot/wecom/events/corp1_42?msg_signature=%s&timestamp=222&nonce=nn2", sig3), nil, `<xml><Encrypt><![CDATA[`+enc2+`]]></Encrypt></xml>`)
	if rec.Code != 200 || rec.Body.String() != "success" {
		t.Fatalf("非文本: %d %s", rec.Code, rec.Body.String())
	}
}

func TestDingtalkWebhookVerify(t *testing.T) {
	a, mem := testApp(t)
	mem.Bots = map[string]bot.Integration{"dtkey/dingtalk": {ID: "b3", WorkspaceID: "ws1", Provider: "dingtalk", Enabled: true, AppSecret: "dtsecret"}}
	a.SetBotStore(mem)
	botSeen.Reset()
	ts := "1699999999999"
	mac := hmac.New(sha256.New, []byte("dtsecret"))
	mac.Write([]byte(ts + "\n" + "dtsecret"))
	sign := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	h := map[string]string{"timestamp": ts, "sign": sign}
	body := `{"msgtype":"text","msgId":"m1","conversationId":"c1","senderStaffId":"staff1","text":{"content":"@烽火台 /热点"}}`
	rec := do(a, "POST", "/api/bot/dingtalk/events/dtkey", h, body)
	if rec.Code != 501 || !strings.Contains(rec.Body.String(), "not_migrated") {
		t.Fatalf("验后应 501: %d %s", rec.Code, rec.Body.String())
	}
	// 重投去重 → 200 code 0
	rec = do(a, "POST", "/api/bot/dingtalk/events/dtkey", h, body)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"code":0`) {
		t.Fatalf("重投去重: %d %s", rec.Code, rec.Body.String())
	}
	// 坏签名 401
	rec = do(a, "POST", "/api/bot/dingtalk/events/dtkey", map[string]string{"timestamp": ts, "sign": "bad"}, body)
	if rec.Code != 401 {
		t.Fatalf("bad sign 应 401 得 %d", rec.Code)
	}
}
