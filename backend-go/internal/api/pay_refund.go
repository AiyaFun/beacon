package api

// 退款回调与对账：对位 TS app/api/pay/refund-notify/route.ts 与
// lib/pay/order.ts 的 applyRefundResult / reconcilePending{Orders,Refunds}。
// 验签/解密复用已迁 pay 包（与支付回调同构）；真实商户联调未做——
// 查单走 pay.Provider 接口，测试以 fake 通道验证，生产未配通道时对账不启动。

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/pay"
	"iyunci.cn/beacon/internal/store"
)

// applyRefundResult 对位 TS 同名：非 SUCCESS 从可复核态迁移不回收套餐；
// SUCCESS 走 store 的唯一真值点 ApplyRefundSuccess（条件写+安全回收）。
func (a *App) applyRefundResult(ctx context.Context, ps store.PayWriteStore, outRefundNo, refundID, state, successISO string) (bool, string, error) {
	if state != "SUCCESS" {
		if err := ps.RefundSetNonSuccess(ctx, outRefundNo, strings.ToLower(state)); err != nil {
			return false, "", err
		}
		return true, "", nil
	}
	successAt := time.Now()
	if successISO != "" {
		if t, err := time.Parse(time.RFC3339, successISO); err == nil {
			successAt = t
		}
	}
	ok, _, _, reason, err := ps.ApplyRefundSuccess(ctx, outRefundNo, refundID, successAt)
	if err != nil {
		return false, "", err
	}
	return ok, reason, nil
}

// POST /api/pay/refund-notify —— 与 TS 逐项对齐：形态闸 404 / 未配置 503 /
// serial 不符 401 / 验签失败 401 / 非 REFUND 事件 204 / 解密失败 400 /
// 商户号不符 400 / 缺 out_refund_no 400 / 兑现被拒记账 204 / 异常 5xx 请重发。
func (a *App) refundNotify(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if !a.Cfg.PaymentEnabled() {
		payFail(w, 404, "Not Found")
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	cfg := a.Cfg
	if cfg.WxPayPublicKeyPEM == "" || cfg.WxPayPublicKeyID == "" || cfg.WxPayAPIV3Key == "" || cfg.WxPayMchID == "" {
		payFail(w, 503, "支付通道未配置")
		return
	}
	if r.Header.Get("Wechatpay-Serial") != cfg.WxPayPublicKeyID {
		payFail(w, 401, "签名证书序列号不匹配")
		return
	}
	if !pay.VerifySignature(r.Header.Get("Wechatpay-Timestamp"), r.Header.Get("Wechatpay-Nonce"), string(raw), r.Header.Get("Wechatpay-Signature"), cfg.WxPayPublicKeyPEM) {
		payFail(w, 401, "签名验证失败")
		return
	}
	var notify struct {
		ID        string        `json:"id"`
		EventType string        `json:"event_type"`
		Summary   string        `json:"summary"`
		Resource  *pay.Resource `json:"resource"`
	}
	if err := json.Unmarshal(raw, &notify); err != nil {
		payFail(w, 400, "报文不是合法 JSON")
		return
	}
	if notify.ID == "" || notify.Resource == nil {
		payFail(w, 400, "报文缺少 id 或 resource")
		return
	}
	if !strings.HasPrefix(notify.EventType, "REFUND.") {
		w.WriteHeader(204)
		return
	}
	plain, err := pay.DecryptResource(cfg.WxPayAPIV3Key, *notify.Resource)
	if err != nil {
		payFail(w, 400, "报文解密失败")
		return
	}
	var rf struct {
		MchID        string `json:"mchid"`
		OutTradeNo   string `json:"out_trade_no"`
		OutRefundNo  string `json:"out_refund_no"`
		RefundID     string `json:"refund_id"`
		RefundStatus string `json:"refund_status"`
		SuccessTime  string `json:"success_time"`
		Amount       *struct {
			Refund int64 `json:"refund"`
		} `json:"amount"`
	}
	if err := json.Unmarshal(plain, &rf); err != nil {
		payFail(w, 400, "退款报文不合法")
		return
	}
	if rf.MchID != "" && rf.MchID != cfg.WxPayMchID {
		payFail(w, 400, "商户号不匹配")
		return
	}
	if rf.OutRefundNo == "" {
		payFail(w, 400, "退款报文缺少 out_refund_no")
		return
	}
	ps, ok := a.Store.(store.PayStore)
	if !ok {
		payFail(w, 503, "pay store not migrated")
		return
	}
	pws, ok := a.Store.(store.PayWriteStore)
	if !ok {
		payFail(w, 503, "pay write store not migrated")
		return
	}
	dupProcessed, err := ps.RecordNotify(r.Context(), notify.ID, rf.OutTradeNo, notify.EventType)
	if err != nil {
		payFail(w, 500, "记账失败")
		return
	}
	if dupProcessed {
		w.WriteHeader(204)
		return
	}
	okApply, reason, err := a.applyRefundResult(r.Context(), pws, rf.OutRefundNo, rf.RefundID, pay.ToRefundState(rf.RefundStatus), rf.SuccessTime)
	if err != nil {
		payFail(w, 500, "处理失败，请重试")
		return
	}
	if !okApply {
		a.Log.Error("退款回调兑现被拒", "outRefundNo", rf.OutRefundNo, "reason", reason)
		_ = ps.MarkNotifyProcessed(r.Context(), notify.ID)
		w.WriteHeader(204)
		return
	}
	_ = ps.MarkNotifyProcessed(r.Context(), notify.ID)
	w.WriteHeader(204)
}

// ReconcilePendingOrders 对账待支付订单（7 天窗口、上限 200、逐条隔离）。
// 由 jobs 定时触发的生产接线未迁（见方案清单）；查单成功走既有 FulfillOrder 兜底。
func (a *App) ReconcilePendingOrders(ctx context.Context, provider pay.Provider) (int, int, error) {
	pws, ok := a.Store.(store.PayWriteStore)
	if !ok {
		return 0, 0, nil
	}
	nos, err := pws.ReconcileOrderNos(ctx, time.Now().Add(-pay.ReconcileWindowDays*24*time.Hour), pay.ReconcileTake)
	if err != nil {
		return 0, 0, err
	}
	ps, _ := a.Store.(store.PayStore)
	scanned, settled := pay.RunReconcile(nos, func(outTradeNo string) bool {
		if provider == nil || ps == nil {
			return false
		}
		q, qerr := provider.QueryByOutTradeNo(outTradeNo)
		if qerr != nil || q.TradeState != "SUCCESS" {
			return false
		}
		paidAt := time.Now()
		if q.SuccessTimeISO != "" {
			if t, perr := time.Parse(time.RFC3339, q.SuccessTimeISO); perr == nil {
				paidAt = t
			}
		}
		okFulfill, _, _, ferr := ps.FulfillOrder(ctx, outTradeNo, q.TransactionID, q.AmountTotalFen, paidAt)
		return ferr == nil && okFulfill
	})
	return scanned, settled, nil
}

// ReconcilePendingRefunds 对账可复核退款单（上限 200、逐条隔离）：
// 查单终态经 applyRefundResult 兑现（与回调同一条路）。
func (a *App) ReconcilePendingRefunds(ctx context.Context, provider pay.Provider) (int, int, error) {
	pws, ok := a.Store.(store.PayWriteStore)
	if !ok {
		return 0, 0, nil
	}
	nos, err := pws.ReconcileRefundNos(ctx, pay.ReconcileTake)
	if err != nil {
		return 0, 0, err
	}
	scanned, settled := pay.RunReconcile(nos, func(outRefundNo string) bool {
		if provider == nil {
			return false
		}
		rf, gerr := pws.GetRefundByNo(ctx, outRefundNo)
		if gerr != nil || rf == nil {
			return false
		}
		q, qerr := provider.QueryRefund(outRefundNo)
		if pay.DecideRefundSync(true, rf.Status, qerr != nil) != "apply" {
			return false
		}
		okApply, _, aerr := a.applyRefundResult(ctx, pws, outRefundNo, q.RefundID, pay.ToRefundState(q.Status), q.SuccessTimeISO)
		return aerr == nil && okApply
	})
	return scanned, settled, nil
}
