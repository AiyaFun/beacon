package pay

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 假商户服务器：验证请求构造（路径/query/签名头/body 形状），不连真实微信。
func TestWxPayClientAgainstFakeServer(t *testing.T) {
	var gotAuth, gotPath, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.RequestURI()
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Request-ID", "req-123")
		switch {
		case strings.Contains(r.URL.Path, "/transactions/native"):
			_, _ = w.Write([]byte(`{"code_url":"weixin://wxpay/bizpayurl?pr=XYZ"}`))
		case strings.Contains(r.URL.Path, "/out-trade-no/"):
			_, _ = w.Write([]byte(`{"trade_state":"SUCCESS","transaction_id":"TX1","success_time":"2026-10-18T10:00:00+08:00","amount":{"total":12900}}`))
		case strings.Contains(r.URL.Path, "/refunds/") && r.Method == "GET":
			_, _ = w.Write([]byte(`{"refund_id":"RF1","out_refund_no":"bcr_x","status":"SUCCESS","amount":{"refund":12900}}`))
		case strings.Contains(r.URL.Path, "/refunds"):
			_, _ = w.Write([]byte(`{"refund_id":"RF1","out_refund_no":"bcr_x","status":"PROCESSING"}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c := &WxPayClient{AppID: "wxapp", MchID: officialTestMchid, SerialNo: "408B07E79B8269FEC3D5D3E6AB8ED163A6A380DB", PrivateKeyPEM: officialTestKey, NotifyURL: "https://example.com/api/pay/notify", Host: srv.URL}
	r, err := c.CreateNative(CreateNativeParams{OutTradeNo: "bcn_TEST1", AmountFen: 12900, Description: "烽火台 标准版 月付", TimeExpireISO: ToRFC3339(time.Now())})
	if err != nil || r.CodeURL == "" || r.RequestID != "req-123" {
		t.Fatalf("createNative: %+v %v", r, err)
	}
	if !strings.HasPrefix(gotAuth, "WECHATPAY2-SHA256-RSA2048 ") || !strings.Contains(gotAuth, `mchid="`+officialTestMchid+`"`) {
		t.Fatalf("Authorization 头: %s", gotAuth)
	}
	var body map[string]any
	_ = json.Unmarshal([]byte(gotBody), &body)
	if body["out_trade_no"] != "bcn_TEST1" || body["notify_url"] != "https://example.com/api/pay/notify" {
		t.Fatalf("body: %s", gotBody)
	}
	q, err := c.QueryByOutTradeNo("bcn_TEST1")
	if err != nil || q.TradeState != "SUCCESS" || q.TransactionID != "TX1" || q.AmountTotalFen == nil || *q.AmountTotalFen != 12900 {
		t.Fatalf("query: %+v %v", q, err)
	}
	if !strings.Contains(gotPath, "?mchid="+officialTestMchid) {
		t.Fatalf("查单路径应带 mchid query: %s", gotPath)
	}
	rf, err := c.Refund(RefundParams{OutTradeNo: "bcn_TEST1", OutRefundNo: "bcr_x", AmountRefundFen: 12900, AmountTotalFen: 12900})
	if err != nil || rf.Status != "PROCESSING" {
		t.Fatalf("refund: %+v %v", rf, err)
	}
	qr, err := c.QueryRefund("bcr_x")
	if err != nil || qr.Status != "SUCCESS" {
		t.Fatalf("queryRefund: %+v %v", qr, err)
	}
	if _, err := c.Refund(RefundParams{OutTradeNo: "bcn_TEST1", OutRefundNo: "bcr_x", AmountRefundFen: 99999, AmountTotalFen: 12900}); err == nil {
		t.Fatal("退款超额应拒")
	}
}

func TestWxPayErrorRetryable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		_, _ = w.Write([]byte(`{"code":"SYSTEM_ERROR","message":"系统异常"}`))
	}))
	defer srv.Close()
	c := &WxPayClient{AppID: "wxapp", MchID: officialTestMchid, SerialNo: "S", PrivateKeyPEM: officialTestKey, NotifyURL: "https://example.com/n", Host: srv.URL}
	_, err := c.CreateNative(CreateNativeParams{OutTradeNo: "bcn_T", AmountFen: 100, Description: "x"})
	we, ok := err.(*WxPayError)
	if !ok || !we.Retryable || we.Code != "SYSTEM_ERROR" {
		t.Fatalf("5xx 应可重试 WxPayError: %v", err)
	}
}

func TestMockProviderFlow(t *testing.T) {
	m := NewMockProvider()
	r, err := m.CreateNative(CreateNativeParams{OutTradeNo: "bcn_M1", AmountFen: 6900, Description: "x"})
	if err != nil || !strings.HasPrefix(r.CodeURL, "weixin://wxpay/bizpayurl?pr=MOCK") {
		t.Fatalf("mock create: %+v %v", r, err)
	}
	q, _ := m.QueryByOutTradeNo("bcn_M1")
	if q.TradeState != "NOTPAY" {
		t.Fatalf("未付应 NOTPAY: %+v", q)
	}
	if !m.MarkPaid("bcn_M1") || m.MarkPaid("bcn_M1") {
		t.Fatal("MarkPaid 幂等")
	}
	q, _ = m.QueryByOutTradeNo("bcn_M1")
	if q.TradeState != "SUCCESS" || q.AmountTotalFen == nil || *q.AmountTotalFen != 6900 {
		t.Fatalf("mock query: %+v", q)
	}
	rf, _ := m.Refund(RefundParams{OutTradeNo: "bcn_M1", OutRefundNo: "bcr_m", AmountRefundFen: 6900, AmountTotalFen: 6900})
	if rf.Status != "SUCCESS" {
		t.Fatalf("mock refund: %+v", rf)
	}
}

func TestPricingAndRefundPolicy(t *testing.T) {
	if fen, err := AmountFenFor("personal", 1); err != nil || fen != 12900 {
		t.Fatalf("personal 月: %d %v", fen, err)
	}
	if fen, _ := AmountFenFor("byok", 12); fen != 69000 {
		t.Fatalf("byok 年: %d", fen)
	}
	if fen, _ := AmountFenFor("byok", 1188); fen != 299900 {
		t.Fatalf("byok 买断: %d", fen)
	}
	if _, err := AmountFenFor("personal", 1188); err == nil {
		t.Fatal("personal 买断应拒")
	}
	if _, err := AmountFenFor("team", 1); err == nil {
		t.Fatal("team 不可自助下单")
	}
	now := time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC)
	exp := now.AddDate(0, 0, 20)
	gd := 30
	p := RefundPolicyFor(12900, 1, &gd, &exp, 3, now)
	if p.Kind != "prorated" || p.RefundFen != 8600 || p.UsedDays != 10 {
		t.Fatalf("折算: %+v", p)
	}
	p = RefundPolicyFor(12900, 1, &gd, &exp, 0, now)
	if p.Kind != "full" || p.RefundFen != 12900 {
		t.Fatalf("未消耗全退: %+v", p)
	}
	p = RefundPolicyFor(299900, 1188, &gd, &exp, 1, now)
	if p.Kind != "manual" {
		t.Fatalf("买断已用转人工: %+v", p)
	}
	if err := AssertCanPurchase("personal", &exp, "byok", 1, now); err == nil {
		t.Fatal("有效期内降档应拒")
	}
	if err := AssertCanPurchase("personal", &exp, "byok", 1188, now); err != nil {
		t.Fatalf("买断应放行: %v", err)
	}
	no := NewOutTradeNo(now)
	if !IsValidOutTradeNo(no) || !strings.HasPrefix(no, "bcn_") {
		t.Fatalf("单号: %s", no)
	}
	if len(OutRefundNoForOrder("ck12345678901234567890123456789012345")) != 32 {
		t.Fatal("退款单号截断 32")
	}
}
