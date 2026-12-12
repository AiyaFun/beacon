package pay

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ── 请求签名（lib/pay/sign.ts buildSignMessage/buildAuthorization，与官方向量对拍见 wxpay_test.go）──

func BuildSignMessage(method, urlPath, timestamp, nonceStr, body string) string {
	return method + "\n" + urlPath + "\n" + timestamp + "\n" + nonceStr + "\n" + body + "\n"
}

func parsePrivateKey(pemStr string) (*rsa.PrivateKey, error) {
	norm := strings.ReplaceAll(strings.Trim(strings.TrimSpace(pemStr), `"'`), `\n`, "\n")
	block, _ := pem.Decode([]byte(norm))
	if block == nil {
		return nil, errors.New("私钥 PEM 解析失败")
	}
	if k, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		if rk, ok := k.(*rsa.PrivateKey); ok {
			return rk, nil
		}
		return nil, errors.New("私钥不是 RSA")
	}
	return x509.ParsePKCS1PrivateKey(block.Bytes)
}

func SignMessage(message, privateKeyPem string) (string, error) {
	key, err := parsePrivateKey(privateKeyPem)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(message))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(sig), nil
}

func BuildAuthorization(mchid, serialNo, privateKeyPem, method, urlPath, body, timestamp, nonceStr string) (string, error) {
	sig, err := SignMessage(BuildSignMessage(method, urlPath, timestamp, nonceStr, body), privateKeyPem)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`WECHATPAY2-SHA256-RSA2048 mchid="%s",nonce_str="%s",signature="%s",timestamp="%s",serial_no="%s"`,
		mchid, nonceStr, sig, timestamp, serialNo), nil
}

func NewNonceStr() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return strings.ToUpper(hex.EncodeToString(b))
}

func NewOutTradeNo(now time.Time) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return newNoWithPrefix("bcn_", now, hex.EncodeToString(b))
}

// ToRFC3339 带时区偏移格式（微信要 +08:00 式，不吃 Z）。
func ToRFC3339(t time.Time) string {
	return t.Format("2006-01-02T15:04:05-07:00")
}

// ── 通道接口与实现 ──

type CreateNativeParams struct {
	OutTradeNo    string
	AmountFen     int64
	Description   string
	TimeExpireISO string
	Attach        string
}

type CreateNativeResult struct {
	CodeURL   string
	RequestID string
}

type QueryResult struct {
	TradeState     string
	TradeStateDesc string
	TransactionID  string
	AmountTotalFen *int64
	SuccessTimeISO string
	RequestID      string
}

type RefundParams struct {
	OutTradeNo      string
	OutRefundNo     string
	AmountRefundFen int64
	AmountTotalFen  int64
	Reason          string
	NotifyURL       string
}

type RefundResult struct {
	OutRefundNo     string
	RefundID        string
	Status          string
	AmountRefundFen *int64
	SuccessTimeISO  string
	RequestID       string
}

type Provider interface {
	Name() string
	Mocked() bool
	CreateNative(p CreateNativeParams) (CreateNativeResult, error)
	QueryByOutTradeNo(outTradeNo string) (QueryResult, error)
	Refund(p RefundParams) (RefundResult, error)
	QueryRefund(outRefundNo string) (RefundResult, error)
}

type WxPayError struct {
	Code      string
	Message   string
	Status    int
	RequestID string
	Retryable bool
}

func (e *WxPayError) Error() string { return fmt.Sprintf("%s: %s", e.Code, e.Message) }

// WxPayClient 微信支付 APIv3（公钥模式）。HTTP 可注入假传输做契约测试；
// 真实商户调用只在 BEACON_PAY_VENDOR=wxpay 且凭证齐备时才由工厂构造（见 api 层闸门）。
type WxPayClient struct {
	AppID         string
	MchID         string
	SerialNo      string
	PrivateKeyPEM string
	NotifyURL     string
	Host          string // 默认 https://api.mch.weixin.qq.com
	HTTP          *http.Client
	Now           func() time.Time
	Nonce         func() string
}

func (c *WxPayClient) Name() string { return "wxpay-native" }
func (c *WxPayClient) Mocked() bool { return false }
func (c *WxPayClient) host() string {
	if c.Host != "" {
		return strings.TrimRight(c.Host, "/")
	}
	return "https://api.mch.weixin.qq.com"
}
func (c *WxPayClient) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func (c *WxPayClient) call(method, urlPath string, bodyObj any) (json.RawMessage, string, error) {
	var body string
	if bodyObj != nil {
		b, err := json.Marshal(bodyObj)
		if err != nil {
			return nil, "", err
		}
		body = string(b)
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	if c.Now != nil {
		ts = strconv.FormatInt(c.Now().Unix(), 10)
	}
	nonce := NewNonceStr()
	if c.Nonce != nil {
		nonce = c.Nonce()
	}
	auth, err := BuildAuthorization(c.MchID, c.SerialNo, c.PrivateKeyPEM, method, urlPath, body, ts, nonce)
	if err != nil {
		return nil, "", err
	}
	var rdr io.Reader
	if body != "" {
		rdr = bytes.NewReader([]byte(body))
	}
	req, err := http.NewRequest(method, c.host()+urlPath, rdr)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "beacon/1.0")
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		// 网络异常：可重试类（钱可能已动，回执丢了）——调用方据此落 unknown 而非 failed。
		return nil, "", &WxPayError{Code: "NETWORK", Message: err.Error(), Retryable: true}
	}
	defer resp.Body.Close()
	requestID := resp.Header.Get("Request-ID")
	text, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var eb struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(text, &eb)
		code := eb.Code
		if code == "" {
			code = fmt.Sprintf("HTTP_%d", resp.StatusCode)
		}
		msg := eb.Message
		if msg == "" {
			msg = fmt.Sprintf("微信支付接口 %d", resp.StatusCode)
		}
		return nil, requestID, &WxPayError{Code: code, Message: msg, Status: resp.StatusCode, RequestID: requestID, Retryable: resp.StatusCode >= 500 || resp.StatusCode == 429}
	}
	return json.RawMessage(text), requestID, nil
}

func truncRunesPay(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func (c *WxPayClient) CreateNative(p CreateNativeParams) (CreateNativeResult, error) {
	if p.AmountFen <= 0 {
		return CreateNativeResult{}, fmt.Errorf("下单金额必须是正整数分，收到 %d", p.AmountFen)
	}
	body := map[string]any{
		"appid": c.AppID, "mchid": c.MchID,
		"description":  truncRunesPay(StripAstralChars(p.Description), 127),
		"out_trade_no": p.OutTradeNo,
		"notify_url":   c.NotifyURL,
		"amount":       map[string]any{"total": p.AmountFen, "currency": "CNY"},
	}
	if p.TimeExpireISO != "" {
		body["time_expire"] = p.TimeExpireISO
	}
	if p.Attach != "" {
		body["attach"] = truncRunesPay(StripAstralChars(p.Attach), 128)
	}
	raw, requestID, err := c.call("POST", "/v3/pay/transactions/native", body)
	if err != nil {
		return CreateNativeResult{}, err
	}
	var out struct {
		CodeURL string `json:"code_url"`
	}
	_ = json.Unmarshal(raw, &out)
	if out.CodeURL == "" {
		return CreateNativeResult{}, &WxPayError{Code: "INVALID_RESPONSE", Message: "微信下单成功但未返回 code_url", Status: 200, RequestID: requestID}
	}
	return CreateNativeResult{CodeURL: out.CodeURL, RequestID: requestID}, nil
}

func (c *WxPayClient) QueryByOutTradeNo(outTradeNo string) (QueryResult, error) {
	urlPath := "/v3/pay/transactions/out-trade-no/" + url.PathEscape(outTradeNo) + "?mchid=" + url.QueryEscape(c.MchID)
	raw, requestID, err := c.call("GET", urlPath, nil)
	if err != nil {
		return QueryResult{}, err
	}
	var out struct {
		TradeState     string `json:"trade_state"`
		TradeStateDesc string `json:"trade_state_desc"`
		TransactionID  string `json:"transaction_id"`
		SuccessTime    string `json:"success_time"`
		Amount         *struct {
			Total *int64 `json:"total"`
		} `json:"amount"`
	}
	_ = json.Unmarshal(raw, &out)
	qr := QueryResult{TradeState: out.TradeState, TradeStateDesc: out.TradeStateDesc, TransactionID: out.TransactionID, SuccessTimeISO: out.SuccessTime, RequestID: requestID}
	if out.Amount != nil {
		qr.AmountTotalFen = out.Amount.Total
	}
	return qr, nil
}

func (c *WxPayClient) Refund(p RefundParams) (RefundResult, error) {
	if p.AmountRefundFen <= 0 {
		return RefundResult{}, fmt.Errorf("退款金额必须是正整数分，收到 %d", p.AmountRefundFen)
	}
	if p.AmountRefundFen > p.AmountTotalFen {
		return RefundResult{}, fmt.Errorf("退款金额 %d 不能大于原订单金额 %d", p.AmountRefundFen, p.AmountTotalFen)
	}
	body := map[string]any{
		"out_trade_no":  p.OutTradeNo,
		"out_refund_no": p.OutRefundNo,
		"amount":        map[string]any{"refund": p.AmountRefundFen, "total": p.AmountTotalFen, "currency": "CNY"},
	}
	if p.Reason != "" {
		body["reason"] = truncRunesPay(StripAstralChars(p.Reason), 80)
	}
	if p.NotifyURL != "" {
		body["notify_url"] = p.NotifyURL
	}
	raw, requestID, err := c.call("POST", "/v3/refund/domestic/refunds", body)
	if err != nil {
		return RefundResult{}, err
	}
	var out struct {
		RefundID    string `json:"refund_id"`
		OutRefundNo string `json:"out_refund_no"`
		Status      string `json:"status"`
		SuccessTime string `json:"success_time"`
		Amount      *struct {
			Refund *int64 `json:"refund"`
		} `json:"amount"`
	}
	_ = json.Unmarshal(raw, &out)
	st := out.Status
	if st == "" {
		st = "PROCESSING"
	}
	rr := RefundResult{OutRefundNo: out.OutRefundNo, RefundID: out.RefundID, Status: st, SuccessTimeISO: out.SuccessTime, RequestID: requestID}
	if rr.OutRefundNo == "" {
		rr.OutRefundNo = p.OutRefundNo
	}
	if out.Amount != nil {
		rr.AmountRefundFen = out.Amount.Refund
	}
	if rr.AmountRefundFen == nil {
		v := p.AmountRefundFen
		rr.AmountRefundFen = &v
	}
	return rr, nil
}

func (c *WxPayClient) QueryRefund(outRefundNo string) (RefundResult, error) {
	raw, requestID, err := c.call("GET", "/v3/refund/domestic/refunds/"+url.PathEscape(outRefundNo), nil)
	if err != nil {
		return RefundResult{}, err
	}
	var out struct {
		RefundID    string `json:"refund_id"`
		OutRefundNo string `json:"out_refund_no"`
		Status      string `json:"status"`
		SuccessTime string `json:"success_time"`
		Amount      *struct {
			Refund *int64 `json:"refund"`
		} `json:"amount"`
	}
	_ = json.Unmarshal(raw, &out)
	st := out.Status
	if st == "" {
		st = "PROCESSING"
	}
	rr := RefundResult{OutRefundNo: out.OutRefundNo, RefundID: out.RefundID, Status: st, SuccessTimeISO: out.SuccessTime, RequestID: requestID}
	if rr.OutRefundNo == "" {
		rr.OutRefundNo = outRefundNo
	}
	if out.Amount != nil {
		rr.AmountRefundFen = out.Amount.Refund
	}
	return rr, nil
}

// MockProvider 开发态 Mock 通道（与 lib/pay/mock.ts 同语义）。生产态禁止构造由工厂保证。
type MockProvider struct {
	mu     chan struct{}
	orders map[string]*mockOrder
}

type mockOrder struct {
	amountFen     int64
	paid          bool
	transactionID string
	successTime   string
}

func NewMockProvider() *MockProvider {
	return &MockProvider{mu: make(chan struct{}, 1), orders: map[string]*mockOrder{}}
}
func (m *MockProvider) Name() string { return "mock-pay" }
func (m *MockProvider) Mocked() bool { return true }

func (m *MockProvider) CreateNative(p CreateNativeParams) (CreateNativeResult, error) {
	m.mu <- struct{}{}
	defer func() { <-m.mu }()
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	pr := strings.ToUpper(hex.EncodeToString(b))
	m.orders[p.OutTradeNo] = &mockOrder{amountFen: p.AmountFen}
	return CreateNativeResult{CodeURL: "weixin://wxpay/bizpayurl?pr=MOCK" + pr, RequestID: "mock-" + pr}, nil
}

func (m *MockProvider) QueryByOutTradeNo(outTradeNo string) (QueryResult, error) {
	m.mu <- struct{}{}
	defer func() { <-m.mu }()
	o, ok := m.orders[outTradeNo]
	if !ok {
		return QueryResult{TradeState: "NOTPAY", TradeStateDesc: "订单不存在于 Mock 通道"}, nil
	}
	if !o.paid {
		return QueryResult{TradeState: "NOTPAY", TradeStateDesc: "模拟通道：尚未点击「模拟支付成功」"}, nil
	}
	amt := o.amountFen
	return QueryResult{TradeState: "SUCCESS", TradeStateDesc: "模拟支付成功", TransactionID: o.transactionID, AmountTotalFen: &amt, SuccessTimeISO: o.successTime}, nil
}

// MarkPaid dev 专用：标记已支付（不直接兑现，走查单兜底同款路径）。
func (m *MockProvider) MarkPaid(outTradeNo string) bool {
	m.mu <- struct{}{}
	defer func() { <-m.mu }()
	o, ok := m.orders[outTradeNo]
	if !ok || o.paid {
		return false
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	o.paid = true
	o.transactionID = "MOCKTX" + strings.ToUpper(hex.EncodeToString(b))
	o.successTime = time.Now().UTC().Format(time.RFC3339)
	return true
}

func (m *MockProvider) Refund(p RefundParams) (RefundResult, error) {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return RefundResult{OutRefundNo: p.OutRefundNo, RefundID: "MOCKREFUND" + strings.ToUpper(hex.EncodeToString(b)), Status: "SUCCESS", AmountRefundFen: &p.AmountRefundFen, SuccessTimeISO: time.Now().UTC().Format(time.RFC3339)}, nil
}

func (m *MockProvider) QueryRefund(outRefundNo string) (RefundResult, error) {
	return RefundResult{OutRefundNo: outRefundNo, Status: "SUCCESS"}, nil
}
