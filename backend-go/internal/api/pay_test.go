package api

import (
	"context"
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"iyunci.cn/beacon/internal/pay"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPayCryptoRoundtrip(t *testing.T) {
	key := strings.Repeat("k", 32)
	// encrypt like WeChat: AES-GCM nonce utf8, tag appended
	block, _ := aes.NewCipher([]byte(key))
	gcm, _ := cipher.NewGCM(block)
	plain := []byte(`{"mchid":"m1","out_trade_no":"o1","transaction_id":"tx1","trade_state":"SUCCESS","amount":{"total":12900}}`)
	nonce := []byte("nonce1234567")
	sealed := gcm.Seal(nil, nonce, plain, []byte("transaction"))
	out, err := pay.DecryptResource(key, pay.Resource{Ciphertext: base64.StdEncoding.EncodeToString(sealed), Nonce: string(nonce), AssociatedData: "transaction"})
	if err != nil || !strings.Contains(string(out), "o1") {
		t.Fatalf("%v %s", err, out)
	}
	// tamper
	sealed[0] ^= 0xff
	_, err = pay.DecryptResource(key, pay.Resource{Ciphertext: base64.StdEncoding.EncodeToString(sealed), Nonce: string(nonce), AssociatedData: "transaction"})
	if err == nil {
		t.Fatal("篡改密文应解密失败（authTag）")
	}
}
func TestPayNotifyFullChain(t *testing.T) {
	a, mem := testApp(t)
	a.Cfg.Edition = "saas"
	priv, _ := rsa.GenerateKey(rand.Reader, 2048)
	pubDER, _ := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	pubPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}))
	apiKey := strings.Repeat("k", 32)
	a.Cfg.WxPayPublicKeyPEM = pubPEM
	a.Cfg.WxPayPublicKeyID = "PUB_KEY_ID_test"
	a.Cfg.WxPayAPIV3Key = apiKey
	a.Cfg.WxPayMchID = "m1"
	mem.SeedTestOrder("o1", "t1", "personal", 1, 12900)

	mkNotify := func(id string, total int64) (string, http.Header) {
		txPlain := fmt.Sprintf(`{"mchid":"m1","out_trade_no":"o1","transaction_id":"tx1","trade_state":"SUCCESS","success_time":"2026-10-17T10:00:00+08:00","amount":{"total":%d}}`, total)
		block, _ := aes.NewCipher([]byte(apiKey))
		gcm, _ := cipher.NewGCM(block)
		nonce := []byte("nonce1234567")
		sealed := gcm.Seal(nil, nonce, []byte(txPlain), []byte("transaction"))
		bodyMap := map[string]any{"id": id, "event_type": "TRANSACTION.SUCCESS", "summary": "支付成功", "resource": map[string]string{"ciphertext": base64.StdEncoding.EncodeToString(sealed), "nonce": string(nonce), "associated_data": "transaction"}}
		body, _ := json.Marshal(bodyMap)
		msg := "1700000000\nnonceStr\n" + string(body) + "\n"
		sum := sha256.Sum256([]byte(msg))
		sig, _ := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, sum[:])
		h := http.Header{}
		h.Set("Wechatpay-Timestamp", "1700000000")
		h.Set("Wechatpay-Nonce", "nonceStr")
		h.Set("Wechatpay-Serial", "PUB_KEY_ID_test")
		h.Set("Wechatpay-Signature", base64.StdEncoding.EncodeToString(sig))
		return string(body), h
	}
	doPay := func(body string, h http.Header) int {
		req := httptest.NewRequest("POST", "/api/pay/notify", strings.NewReader(body))
		req.Header = h
		rec := httptest.NewRecorder()
		a.Router().ServeHTTP(rec, req)
		return rec.Code
	}
	_ = httptest.NewRequest
	body, h := mkNotify("n1", 12900)
	if code := doPay(body, h); code != 204 {
		t.Fatalf("正常回调应204 得%d", code)
	}
	// 重发同一 notify: processed 已标记 -> 204 且不重复兑现
	if code := doPay(body, h); code != 204 {
		t.Fatalf("重复回调应204 得%d", code)
	}
	// 金额不符: 新订单+新 notify
	mem.SeedTestOrder("o2", "t1", "personal", 1, 12900)
	// 用 pay 包直接测 Fulfill 金额闸（notify 的 out_trade_no 固定 o1，这里测 store 层）
	if ok, _, reason, _ := mem.FulfillOrder(reqCtx(), "o2", "tx2", ptrI64(1), timeNow()); ok || !strings.Contains(reason, "金额不匹配") {
		t.Fatalf("金额闸 %v %s", ok, reason)
	}
	// 企业版 404
	a.Cfg.Edition = "appliance"
	body, h = mkNotify("n9", 12900)
	if code := doPay(body, h); code != 404 {
		t.Fatalf("企业版应404 得%d", code)
	}
}

func reqCtx() context.Context { return context.Background() }
func timeNow() time.Time      { return time.Now() }
func ptrI64(v int64) *int64   { return &v }
