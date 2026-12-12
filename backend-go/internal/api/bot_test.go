package api

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"iyunci.cn/beacon/internal/bot"
	"strings"
	"testing"
)

func TestFeishuWebhook(t *testing.T) {
	a, mem := testApp(t)
	mem.Bots = map[string]bot.Integration{"k1/feishu": {ID: "b1", WorkspaceID: "ws1", Provider: "feishu", Enabled: true, VerificationToken: "vtok", EncryptKey: "ekey"}}
	a.SetBotStore(mem)
	// url_verification 握手
	rec := do(a, "POST", "/api/bot/feishu/events/k1", nil, `{"type":"url_verification","token":"vtok","challenge":"abc123"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "abc123") {
		t.Fatalf("握手 %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", "/api/bot/feishu/events/k1", nil, `{"type":"url_verification","token":"wrong","challenge":"abc123"}`)
	if rec.Code != 401 {
		t.Fatalf("token错应401 得%d", rec.Code)
	}
	// 未知 key 404
	rec = do(a, "POST", "/api/bot/feishu/events/nope", nil, `{}`)
	if rec.Code != 404 {
		t.Fatalf("%d", rec.Code)
	}
	// 验签通过的文本事件 -> handleInbound 未迁 501（不假装处理）
	body := `{"header":{"token":"vtok","event_type":"im.message.receive_v1"},"event":{"message":{"chat_id":"c1","message_type":"text","content":"{\"text\":\"hi\"}"}}}`
	h := sha256.Sum256([]byte("1" + "n" + "ekey" + body))
	sig := hex.EncodeToString(h[:])
	reqH := map[string]string{"X-Lark-Signature": sig, "X-Lark-Request-Timestamp": "1", "X-Lark-Request-Nonce": "n"}
	rec = do(a, "POST", "/api/bot/feishu/events/k1", reqH, body)
	if rec.Code != 501 {
		t.Fatalf("验签后应501 得%d %s", rec.Code, rec.Body.String())
	}
	// 验签失败 401 code
	rec = do(a, "POST", "/api/bot/feishu/events/k1", map[string]string{"X-Lark-Signature": "00", "X-Lark-Request-Timestamp": "1", "X-Lark-Request-Nonce": "n"}, body)
	if !strings.Contains(rec.Body.String(), `"code":401`) {
		t.Fatalf("验签失败 %s", rec.Body.String())
	}
	fmt.Println("feishu ok")
}
func TestWecomEchoAndSSEStub(t *testing.T) {
	// 企微握手已改为真 WXBizMsgCrypt（签名+解密回明文），见 bot_webhook_test.go；
	// 此处保留：未签名 echostr 不再原样回（防伪造握手），应回 config missing/bad signature。
	a, mem := testApp(t)
	mem.Bots = map[string]bot.Integration{"k2/wecom": {ID: "b2", Provider: "wecom", Enabled: true}}
	a.SetBotStore(mem)
	rec := do(a, "GET", "/api/bot/wecom/events/k2?echostr=hello123", nil, "")
	if rec.Code != 500 || !strings.Contains(rec.Body.String(), "config missing") {
		t.Fatalf("未配 token/aeskey 应 config missing，得 %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", "/api/chat/stream", nil, `{}`)
	if rec.Code != 401 {
		t.Fatalf("SSE 未登录应401 得%d", rec.Code)
	}
}
