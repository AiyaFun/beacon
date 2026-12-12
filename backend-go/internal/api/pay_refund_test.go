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
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/pay"
	"iyunci.cn/beacon/internal/store"
)

// 退款回调全链：验签→解密→兑现（fake 商户密钥为本地生成、只测契约，未联调真实商户）。
func TestRefundNotifyFullChain(t *testing.T) {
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
	ctx := context.Background()
	mem.SeedTestOrder("o1", "t1", "personal", 1, 12900)
	if ok, _, _, err := mem.FulfillOrder(ctx, "o1", "tx1", nil, time.Now()); !ok || err != nil {
		t.Fatalf("seed paid: %v %v", ok, err)
	}
	order, _ := mem.GetPayOrder(ctx, "t1", "o1")
	if _, err := mem.CreatePayRefund(ctx, store.PayRefund{OutRefundNo: "bcr_1", OrderID: order.ID, OutTradeNo: "o1", TenantID: "t1", AmountRefundFen: 12900, AmountTotalFen: 12900}); err != nil {
		t.Fatal(err)
	}
	rf0, _ := mem.GetRefundByNo(ctx, "bcr_1")
	_ = mem.SetRefundStatus(ctx, rf0.ID, "processing", "")

	mkNotify := func(id, eventType, refundStatus string) (string, http.Header) {
		rfPlain := fmt.Sprintf(`{"mchid":"m1","out_trade_no":"o1","out_refund_no":"bcr_1","refund_id":"rfx1","refund_status":%q,"success_time":"2026-10-17T11:00:00+08:00","amount":{"refund":12900}}`, refundStatus)
		block, _ := aes.NewCipher([]byte(apiKey))
		gcm, _ := cipher.NewGCM(block)
		nonce := []byte("nonce1234567")
		sealed := gcm.Seal(nil, nonce, []byte(rfPlain), []byte("refund"))
		bodyMap := map[string]any{"id": id, "event_type": eventType, "summary": "退款成功", "resource": map[string]string{"ciphertext": base64.StdEncoding.EncodeToString(sealed), "nonce": string(nonce), "associated_data": "refund"}}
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
	doRefund := func(body string, h http.Header) int {
		req := httptest.NewRequest("POST", "/api/pay/refund-notify", strings.NewReader(body))
		req.Header = h
		rec := httptest.NewRecorder()
		a.Router().ServeHTTP(rec, req)
		return rec.Code
	}

	body, h := mkNotify("n1", "REFUND.SUCCESS", "SUCCESS")
	if code := doRefund(body, h); code != 204 {
		t.Fatalf("退款回调应 204 得 %d", code)
	}
	rf, _ := mem.GetRefundByNo(ctx, "bcr_1")
	if rf == nil || rf.Status != "success" {
		t.Fatalf("退款应兑现 success: %+v", rf)
	}
	// 重复回调（同 notify id）→ 204 幂等，不重复兑现
	if code := doRefund(body, h); code != 204 {
		t.Fatalf("重复回调应 204 得 %d", code)
	}
	// 非退款事件 → 204 忽略
	body2, h2 := mkNotify("n2", "TRANSACTION.SUCCESS", "SUCCESS")
	if code := doRefund(body2, h2); code != 204 {
		t.Fatalf("非退款事件应 204 得 %d", code)
	}
	// 验签失败 → 401
	h3 := http.Header{}
	h3.Set("Wechatpay-Timestamp", "1700000000")
	h3.Set("Wechatpay-Nonce", "nonceStr")
	h3.Set("Wechatpay-Serial", "PUB_KEY_ID_test")
	h3.Set("Wechatpay-Signature", base64.StdEncoding.EncodeToString([]byte("bad")))
	if code := doRefund(body, h3); code != 401 {
		t.Fatalf("坏签应 401 得 %d", code)
	}
	// appliance 形态 → 404
	a.Cfg.Edition = "appliance"
	if code := doRefund(body, h); code != 404 {
		t.Fatalf("企业版应 404 得 %d", code)
	}
}

// 对账：fake 通道查单成功 → 退款兑现（真实商户状态未联调，只测骨架契约）。
type fakeReconProvider struct{}

func (fakeReconProvider) Name() string { return "fake" }
func (fakeReconProvider) Mocked() bool { return true }
func (fakeReconProvider) CreateNative(pay.CreateNativeParams) (pay.CreateNativeResult, error) {
	return pay.CreateNativeResult{}, nil
}
func (fakeReconProvider) QueryByOutTradeNo(string) (pay.QueryResult, error) {
	return pay.QueryResult{TradeState: "NOTPAY"}, nil
}
func (fakeReconProvider) Refund(pay.RefundParams) (pay.RefundResult, error) {
	return pay.RefundResult{}, nil
}
func (fakeReconProvider) QueryRefund(no string) (pay.RefundResult, error) {
	if no == "bcr_bad" {
		return pay.RefundResult{}, fmt.Errorf("查单失败（模拟）")
	}
	return pay.RefundResult{OutRefundNo: no, RefundID: "rfx", Status: "SUCCESS", SuccessTimeISO: "2026-10-17T11:00:00+08:00"}, nil
}

func TestReconcileRefundsSkeleton(t *testing.T) {
	a, mem := testApp(t)
	ctx := context.Background()
	mem.SeedTestOrder("o1", "t1", "personal", 1, 12900)
	_, _, _, _ = mem.FulfillOrder(ctx, "o1", "tx1", nil, time.Now())
	order, _ := mem.GetPayOrder(ctx, "t1", "o1")
	for _, no := range []string{"bcr_1", "bcr_bad"} {
		_, _ = mem.CreatePayRefund(ctx, store.PayRefund{OutRefundNo: no, OrderID: order.ID, OutTradeNo: "o1", TenantID: "t1", AmountRefundFen: 12900, AmountTotalFen: 12900})
		rf, _ := mem.GetRefundByNo(ctx, no)
		_ = mem.SetRefundStatus(ctx, rf.ID, "processing", "")
	}
	scanned, settled, err := a.ReconcilePendingRefunds(ctx, fakeReconProvider{})
	if err != nil || scanned != 2 {
		t.Fatalf("对账扫描: %d %d %v", scanned, settled, err)
	}
	// bcr_1 的订单在 bcr_1 兑现时已被回收判定处理；bcr_bad 查单失败被隔离，仍 processing
	bad, _ := mem.GetRefundByNo(ctx, "bcr_bad")
	if bad == nil || bad.Status != "processing" {
		t.Fatalf("失败单应被隔离保留 processing: %+v", bad)
	}
	_ = settled
}
