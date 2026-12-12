package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/pay"
	"iyunci.cn/beacon/internal/store"
)

// ── billing 支付写面 ──
// 已迁：下单（服务端定价 amountFenFor、降档闸 assertCanPurchase、落单后调通道、失败置 failed 防孤儿单）、
// 轮询查单兜底（syncOrder 同款：SUCCESS→FulfillOrder 幂等兑现、CLOSED 系关单、NOTPAY+码过期关单）、
// refund-preview（refundPolicyFor + 安全回收判据，纯读）、refund 发起（先落退款单再调通道、
// 确定性单号、失败分 definiteReject→failed / 未知→unknown、即时 SUCCESS 走 ApplyRefundSuccess 真值点）、
// mock-pay（仅非生产 + Mock 通道时可用，同 TS 三道闸）。
// 通道：BEACON_PAY_VENDOR=wxpay 且 BEACON_WXPAY_* 齐备时构造真实 APIv3 客户端（请求构造/签名已由
// pay 包官方向量与假服务器契约测试焊死）；未配 vendor 时生产态硬失败、非生产用 Mock。
// 真实商户联调（真凭证、真回调域名）未做过——上线前须按 docs/微信支付接入.md 向商户侧确认公钥模式。

func (a *App) payWriteStore(w http.ResponseWriter) (store.PayWriteStore, bool) {
	ss, ok := a.Store.(store.PayWriteStore)
	if !ok {
		notMigrated(w, "billing write store")
		return nil, false
	}
	return ss, true
}

// payProviderOverride 供契约测试注入（假 WxPay 服务器 / Mock）；生产恒为 nil。
var payProviderOverride pay.Provider

// Mock 通道进程内单例（同 TS 工厂缓存：下单/mock-pay/查单必须命中同一内存态）。
var cachedMockPay pay.Provider

func (a *App) payProvider() (pay.Provider, string) {
	if payProviderOverride != nil {
		return payProviderOverride, ""
	}
	vendor := strings.TrimSpace(a.Cfg.PayVendor)
	if vendor == "" {
		if a.Cfg.IsProd() {
			return nil, "生产环境安全阻塞：未配置 BEACON_PAY_VENDOR（生产必须配置真实支付通道，回退 Mock 等于免费升档）"
		}
		if cachedMockPay == nil {
			cachedMockPay = pay.NewMockProvider()
		}
		return cachedMockPay, ""
	}
	if vendor != "wxpay" {
		return nil, fmt.Sprintf("BEACON_PAY_VENDOR=%s 不支持，当前仅支持 wxpay", vendor)
	}
	missing := []string{}
	if a.Cfg.WxPayAppID == "" {
		missing = append(missing, "BEACON_WXPAY_APPID")
	}
	if a.Cfg.WxPayMchID == "" {
		missing = append(missing, "BEACON_WXPAY_MCHID")
	}
	if a.Cfg.WxPaySerialNo == "" {
		missing = append(missing, "BEACON_WXPAY_SERIAL_NO")
	}
	if a.Cfg.WxPayPrivateKeyPEM == "" {
		missing = append(missing, "BEACON_WXPAY_PRIVATE_KEY")
	}
	if a.Cfg.WxPayNotifyURL == "" {
		missing = append(missing, "BEACON_WXPAY_NOTIFY_URL")
	}
	if len(missing) > 0 {
		return nil, "BEACON_PAY_VENDOR=wxpay 但缺少必需环境变量：" + strings.Join(missing, "、")
	}
	return &pay.WxPayClient{
		AppID: a.Cfg.WxPayAppID, MchID: a.Cfg.WxPayMchID, SerialNo: a.Cfg.WxPaySerialNo,
		PrivateKeyPEM: a.Cfg.WxPayPrivateKeyPEM, NotifyURL: a.Cfg.WxPayNotifyURL,
	}, ""
}

func (a *App) billingGate(w http.ResponseWriter, r *http.Request) (*store.Session, bool) {
	if !a.Cfg.PaymentEnabled() {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "当前版本不提供支付功能"})
		return nil, false
	}
	s, ok := a.requireSession(w, r)
	if !ok {
		return nil, false
	}
	if !a.requireAction(w, s, "billing.manage") {
		return nil, false
	}
	if !demoGuard(w, s) {
		return nil, false
	}
	return s, true
}

func (a *App) billingCreateOrder(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.billingGate(w, r)
	if !ok {
		return
	}
	var body struct {
		Plan         string `json:"plan"`
		PeriodMonths int    `json:"periodMonths"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if !pay.IsPaidPlan(body.Plan) {
		setFail(w, "请选择有效的套餐档位")
		return
	}
	if !pay.IsPeriodMonths(body.PeriodMonths) {
		setFail(w, "购买时长仅支持 1 个月或 12 个月")
		return
	}
	ws, ok := a.payWriteStore(w)
	if !ok {
		return
	}
	bs, ok := a.Store.(store.BillingStore)
	if !ok {
		notMigrated(w, "billing store")
		return
	}
	provider, perr := a.payProvider()
	if perr != "" {
		setFail(w, perr)
		return
	}
	curPlan, curExp, err := bs.GetTenantPlan(r.Context(), s.TenantID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if err := pay.AssertCanPurchase(curPlan, curExp, body.Plan, body.PeriodMonths, time.Now()); err != nil {
		setFail(w, err.Error())
		return
	}
	amountFen, err := pay.AmountFenFor(body.Plan, body.PeriodMonths)
	if err != nil {
		setFail(w, err.Error())
		return
	}
	outTradeNo := pay.NewOutTradeNo(time.Now())
	providerName := "wxpay_native"
	if provider.Mocked() {
		providerName = "mock"
	}
	orderID, err := ws.CreatePayOrder(r.Context(), store.PayOrder{
		OutTradeNo: outTradeNo, TenantID: s.TenantID, MemberID: s.MemberID,
		Plan: body.Plan, PeriodMonths: body.PeriodMonths, AmountFen: amountFen, Provider: providerName,
	})
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	codeExpiresAt := time.Now().Add(2 * time.Hour)
	res, err := provider.CreateNative(pay.CreateNativeParams{
		OutTradeNo: outTradeNo, AmountFen: amountFen,
		Description:   pay.DescriptionFor(body.Plan, body.PeriodMonths),
		TimeExpireISO: pay.ToRFC3339(codeExpiresAt),
	})
	if err != nil {
		// 通道失败必须置 failed，否则孤儿单永远 created 且关单 job 扫不到（同 TS 注释）。
		_ = ws.FailPayOrder(r.Context(), orderID, truncRunes(err.Error(), 300))
		setFail(w, err.Error())
		return
	}
	_ = ws.SetOrderCodeURL(r.Context(), orderID, res.CodeURL, codeExpiresAt, res.RequestID)
	qrSvg, qerr := pay.RenderQrSvg(res.CodeURL, 240, "")
	if qerr != nil {
		setFail(w, qerr.Error())
		return
	}
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "outTradeNo": outTradeNo, "amountFen": amountFen,
		"qrSvg": qrSvg, "codeUrl": res.CodeURL,
		"codeExpiresAt": codeExpiresAt.UTC().Format(time.RFC3339), "mocked": provider.Mocked(),
	})
}

// syncOrder 查单兜底（与 TS syncOrderFromWechat 同口径）。fulfilled 返回本次是否新兑现。
func (a *App) syncOrder(r *http.Request, ws store.PayWriteStore, provider pay.Provider, order *store.PayOrder) {
	if order.Status != "created" {
		return
	}
	q, err := provider.QueryByOutTradeNo(order.OutTradeNo)
	if err != nil {
		return // 查单失败不影响用户（回调可能仍会到）
	}
	ps, ok := a.Store.(store.PayStore)
	if !ok {
		return
	}
	switch q.TradeState {
	case "SUCCESS":
		if q.TransactionID == "" {
			return
		}
		paidAt := time.Now()
		if q.SuccessTimeISO != "" {
			if t, err := time.Parse(time.RFC3339, q.SuccessTimeISO); err == nil {
				paidAt = t
			}
		}
		_, _, _, _ = ps.FulfillOrder(r.Context(), order.OutTradeNo, q.TransactionID, q.AmountTotalFen, paidAt)
	case "CLOSED", "REVOKED", "PAYERROR":
		_, _ = ws.ClosePayOrder(r.Context(), order.OutTradeNo, "微信侧状态 "+q.TradeState)
	case "NOTPAY":
		if order.CodeExpiresAt != nil && order.CodeExpiresAt.Before(time.Now()) {
			_, _ = ws.ClosePayOrder(r.Context(), order.OutTradeNo, "二维码超时未支付（重新下单会换新单号）")
		}
	}
}

func (a *App) billingPollOrder(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.billingGate(w, r)
	if !ok {
		return
	}
	var body struct {
		OutTradeNo string `json:"outTradeNo"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ws, ok := a.payWriteStore(w)
	if !ok {
		return
	}
	order, err := ws.GetPayOrder(r.Context(), s.TenantID, body.OutTradeNo)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if order == nil {
		setFail(w, "订单不存在")
		return
	}
	if order.Status == "created" {
		if provider, perr := a.payProvider(); perr == "" {
			a.syncOrder(r, ws, provider, order)
			order, _ = ws.GetPayOrder(r.Context(), s.TenantID, body.OutTradeNo)
		}
	}
	var newExp *string
	if order.NewPlanExpiresAt != nil {
		v := order.NewPlanExpiresAt.UTC().Format(time.RFC3339)
		newExp = &v
	}
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "status": order.Status, "failReason": order.FailReason,
		"plan": order.Plan, "grantedDays": order.GrantedDays, "newPlanExpiresAt": newExp,
	})
}

func (a *App) billingMockPay(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.billingGate(w, r)
	if !ok {
		return
	}
	if a.Cfg.IsProd() {
		setFail(w, "生产环境不可用")
		return
	}
	provider, perr := a.payProvider()
	if perr != "" {
		setFail(w, perr)
		return
	}
	mp, isMock := provider.(*pay.MockProvider)
	if !provider.Mocked() || !isMock {
		setFail(w, "当前不是 Mock 支付通道")
		return
	}
	var body struct {
		OutTradeNo string `json:"outTradeNo"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ws, ok := a.payWriteStore(w)
	if !ok {
		return
	}
	order, _ := ws.GetPayOrder(r.Context(), s.TenantID, body.OutTradeNo)
	if order == nil {
		setFail(w, "订单不存在")
		return
	}
	mp.MarkPaid(body.OutTradeNo)
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func csContact(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return strings.TrimSpace(v)
}

func refundPolicyOf(order *store.PayOrder, consumed int) pay.RefundPolicy {
	return pay.RefundPolicyFor(order.AmountFen, order.PeriodMonths, order.GrantedDays, order.NewPlanExpiresAt, consumed, time.Now())
}

func safelyRecoverableOrder(order *store.PayOrder, tenantPlan string, tenantExp *time.Time) bool {
	if tenantPlan != order.Plan {
		return false
	}
	if order.NewPlanExpiresAt == nil || tenantExp == nil {
		return false
	}
	return tenantExp.Equal(*order.NewPlanExpiresAt)
}

func (a *App) billingRefundPreview(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.billingGate(w, r)
	if !ok {
		return
	}
	var body struct {
		OutTradeNo string `json:"outTradeNo"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ws, ok := a.payWriteStore(w)
	if !ok {
		return
	}
	order, _ := ws.GetPayOrder(r.Context(), s.TenantID, body.OutTradeNo)
	if order == nil {
		setFail(w, "订单不存在")
		return
	}
	if order.Status != "paid" {
		setFail(w, fmt.Sprintf("订单状态为 %s，只有已支付(paid)的订单可退款", order.Status))
		return
	}
	bs, _ := a.Store.(store.BillingStore)
	tenantPlan, tenantExp, _ := bs.GetTenantPlan(r.Context(), s.TenantID)
	since := order.CreatedAt
	if order.PaidAt != nil {
		since = *order.PaidAt
	}
	consumed, _ := ws.ConsumedCount(r.Context(), s.TenantID, since)
	policy := refundPolicyOf(order, consumed)
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "kind": policy.Kind, "refundFen": policy.RefundFen,
		"usedDays": policy.UsedDays, "remainingDays": policy.RemainingDays, "totalDays": policy.TotalDays,
		"consumedCount": policy.ConsumedCount, "reason": policy.Reason,
		"recoverable": safelyRecoverableOrder(order, tenantPlan, tenantExp),
		"csEmail":     csContact(a.Cfg.CsEmail, "（待配置客服邮箱）"), "csWechat": csContact(a.Cfg.CsWechat, "（待配置客服微信号）"),
	})
}

func (a *App) billingRefund(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.billingGate(w, r)
	if !ok {
		return
	}
	var body struct {
		OutTradeNo string `json:"outTradeNo"`
		Reason     string `json:"reason"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	a.doRefund(w, r, s.TenantID, s.MemberID, body.OutTradeNo, body.Reason, "用户自助申请退款")
}

// doRefund 退款核心（自助与 internal 运维共用）：金额由服务端从原订单读，不接受入参金额。
func (a *App) doRefund(w http.ResponseWriter, r *http.Request, tenantID, operator, outTradeNo, reasonIn, defaultReason string) {
	ws, ok := a.payWriteStore(w)
	if !ok {
		return
	}
	order, _ := ws.GetPayOrder(r.Context(), tenantID, outTradeNo)
	if order == nil {
		setFail(w, "订单不存在")
		return
	}
	if order.Status != "paid" {
		setFail(w, fmt.Sprintf("订单状态为 %s，只有已支付(paid)的订单可退款", order.Status))
		return
	}
	if existing, _ := ws.FindActiveRefund(r.Context(), order.ID); existing != nil {
		setFail(w, fmt.Sprintf("该订单已存在退款单（%s，状态 %s），不重复发起", existing.OutRefundNo, existing.Status))
		return
	}
	bs, _ := a.Store.(store.BillingStore)
	tenantPlan, tenantExp, _ := bs.GetTenantPlan(r.Context(), tenantID)
	if !safelyRecoverableOrder(order, tenantPlan, tenantExp) {
		setFail(w, "该订单之上已有后续购买或套餐变更，自助退款会误伤当前套餐。请人工核对后在微信商户平台手动退款并手工调整套餐。")
		return
	}
	since := order.CreatedAt
	if order.PaidAt != nil {
		since = *order.PaidAt
	}
	consumed, _ := ws.ConsumedCount(r.Context(), tenantID, since)
	policy := refundPolicyOf(order, consumed)
	if policy.Kind == "manual" {
		setFail(w, policy.Reason)
		return
	}
	reason := strings.TrimSpace(reasonIn)
	if reason == "" {
		reason = defaultReason
	}
	reason = truncRunes(reason, 80)
	outRefundNo := pay.OutRefundNoForOrder(order.ID)
	// failed/closed 的旧行复用（确定性单号撞唯一键的兜底，同 TS 2026-08-30 修）。
	refundID := ""
	if stale, _ := ws.GetRefundByNo(r.Context(), outRefundNo); stale != nil {
		done, _ := ws.RevivePayRefund(r.Context(), stale.ID, policy.RefundFen, order.AmountFen, &reason, operator)
		if !done {
			setFail(w, fmt.Sprintf("该订单已存在退款单（%s，状态 %s），不重复发起", outRefundNo, stale.Status))
			return
		}
		refundID = stale.ID
	} else {
		id, err := ws.CreatePayRefund(r.Context(), store.PayRefund{
			OutRefundNo: outRefundNo, OrderID: order.ID, OutTradeNo: order.OutTradeNo, TenantID: order.TenantID,
			AmountRefundFen: policy.RefundFen, AmountTotalFen: order.AmountFen, Reason: &reason, Operator: operator,
		})
		if err != nil {
			if strings.Contains(err.Error(), "unique") || strings.Contains(err.Error(), "23505") || strings.Contains(err.Error(), "P2002") {
				setFail(w, fmt.Sprintf("该订单已存在退款单（%s），请勿并发/重复发起", outRefundNo))
				return
			}
			httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
			return
		}
		refundID = id
	}
	provider, perr := a.payProvider()
	if perr != "" {
		_ = ws.SetRefundStatus(r.Context(), refundID, "failed", truncRunes(perr, 300))
		setFail(w, perr)
		return
	}
	res, err := provider.Refund(pay.RefundParams{
		OutTradeNo: order.OutTradeNo, OutRefundNo: outRefundNo,
		AmountRefundFen: policy.RefundFen, AmountTotalFen: order.AmountFen,
		Reason: reason, NotifyURL: a.Cfg.WxPayRefundNotifyURL,
	})
	if err != nil {
		// 明确拒绝=钱没动→failed；可重试/网络=钱可能已退→unknown 待对账（同 TS bug #1 修复）。
		var we *pay.WxPayError
		definite := errors.As(err, &we) && !we.Retryable
		status := "unknown"
		if definite {
			status = "failed"
		}
		_ = ws.SetRefundStatus(r.Context(), refundID, status, truncRunes(err.Error(), 300))
		if definite {
			setFail(w, err.Error())
		} else {
			setFail(w, err.Error()+"（退款结果未知，请稍后用查单/回调对账，勿直接重发）")
		}
		return
	}
	var rfID *string
	if res.RefundID != "" {
		rfID = &res.RefundID
	}
	_ = ws.SetRefundIDs(r.Context(), refundID, rfID, res.RequestID)
	switch res.Status {
	case "SUCCESS":
		successAt := time.Now()
		if res.SuccessTimeISO != "" {
			if t, err := time.Parse(time.RFC3339, res.SuccessTimeISO); err == nil {
				successAt = t
			}
		}
		_, _, recovered, _, _ := ws.ApplyRefundSuccess(r.Context(), outRefundNo, res.RefundID, successAt)
		httpx.JSON(w, 200, map[string]any{"ok": true, "status": "SUCCESS", "amountRefundFen": policy.RefundFen, "kind": policy.Kind, "planRecovered": recovered})
	case "CLOSED", "ABNORMAL":
		_ = ws.SetRefundStatus(r.Context(), refundID, strings.ToLower(res.Status), "微信退款状态 "+res.Status)
		setFail(w, "微信退款未成功："+res.Status)
	default: // PROCESSING
		_ = ws.SetRefundStatus(r.Context(), refundID, "processing", "")
		httpx.JSON(w, 200, map[string]any{"ok": true, "status": res.Status, "amountRefundFen": policy.RefundFen, "kind": policy.Kind, "planRecovered": false})
	}
}
