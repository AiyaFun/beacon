package api

import (
	"encoding/json"
	"io"
	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/pay"
	"iyunci.cn/beacon/internal/store"
	"net/http"
	"time"
)

func payFail(w http.ResponseWriter, status int, msg string) {
	httpx.JSON(w, status, map[string]any{"code": "FAIL", "message": msg})
}

// POST /api/pay/notify —— 与 TS 逐项对齐：企业版404 / 未配置503 / serial不符401 / 验签失败401 / 非成功事件204 / 解密失败400 / 金额不符记账204 / 兑现出错5xx让微信重发。
func (a *App) payNotify(w http.ResponseWriter, r *http.Request, _ map[string]string) {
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
	if notify.EventType != "TRANSACTION.SUCCESS" {
		w.WriteHeader(204)
		return
	}
	plain, err := pay.DecryptResource(cfg.WxPayAPIV3Key, *notify.Resource)
	if err != nil {
		payFail(w, 400, "报文解密失败")
		return
	}
	var tx struct {
		MchID         string `json:"mchid"`
		OutTradeNo    string `json:"out_trade_no"`
		TransactionID string `json:"transaction_id"`
		TradeState    string `json:"trade_state"`
		SuccessTime   string `json:"success_time"`
		Amount        *struct {
			Total int64 `json:"total"`
		} `json:"amount"`
	}
	if err := json.Unmarshal(plain, &tx); err != nil {
		payFail(w, 400, "交易报文不合法")
		return
	}
	if tx.MchID != "" && tx.MchID != cfg.WxPayMchID {
		payFail(w, 400, "商户号不匹配")
		return
	}
	if tx.OutTradeNo == "" || tx.TransactionID == "" {
		payFail(w, 400, "交易报文缺少订单号或交易号")
		return
	}
	ps, ok := a.Store.(store.PayStore)
	if !ok {
		payFail(w, 503, "pay store not migrated")
		return
	}
	dupProcessed, err := ps.RecordNotify(r.Context(), notify.ID, tx.OutTradeNo, notify.EventType)
	if err != nil {
		payFail(w, 500, "记账失败")
		return
	}
	if dupProcessed {
		w.WriteHeader(204)
		return
	}
	paidAt := time.Now()
	if tx.SuccessTime != "" {
		if t, err := time.Parse(time.RFC3339, tx.SuccessTime); err == nil {
			paidAt = t
		}
	}
	var amt *int64
	if tx.Amount != nil {
		amt = &tx.Amount.Total
	}
	okFulfill, _, reason, err := ps.FulfillOrder(r.Context(), tx.OutTradeNo, tx.TransactionID, amt, paidAt)
	if err != nil {
		payFail(w, 500, "兑现失败")
		return
	}
	if !okFulfill {
		a.Log.Error("回调兑现被拒", "outTradeNo", tx.OutTradeNo, "reason", reason)
		_ = ps.MarkNotifyProcessed(r.Context(), notify.ID)
		w.WriteHeader(204)
		return
	}
	_ = ps.MarkNotifyProcessed(r.Context(), notify.ID)
	w.WriteHeader(204)
}
