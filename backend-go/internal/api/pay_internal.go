package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

type orderByNoFinder interface {
	FindPayOrderByOutTradeNo(ctx context.Context, outTradeNo string) (*store.PayOrder, error)
}

func (a *App) findOrderByOutTradeNo(r *http.Request, outTradeNo string) *store.PayOrder {
	f, ok := a.Store.(orderByNoFinder)
	if !ok {
		return nil
	}
	order, err := f.FindPayOrderByOutTradeNo(r.Context(), outTradeNo)
	if err != nil {
		return nil
	}
	return order
}

// POST /api/internal/pay/refund（批6，对位 TS 同名路由）：
// 双重门禁：PaymentEnabled（非 saas 回 404）+ 未配 BEACON_ADMIN_TOKEN 回 503 +
// x-beacon-admin-token 常量时间比对失败 401。通过后走 doRefund（金额服务端读订单，operator 落审计）。
func (a *App) internalPayRefund(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if !a.Cfg.PaymentEnabled() {
		httpx.JSON(w, 404, map[string]any{"code": "FAIL", "message": "Not Found"})
		return
	}
	expected := strings.TrimSpace(a.Cfg.AdminToken)
	if expected == "" {
		httpx.JSON(w, 503, map[string]any{"ok": false, "error": "退款通道未启用（未配置 BEACON_ADMIN_TOKEN）"})
		return
	}
	provided := r.Header.Get("x-beacon-admin-token")
	if len(provided) != len(expected) || subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
		httpx.JSON(w, 401, map[string]any{"ok": false, "error": "unauthorized"})
		return
	}
	var body struct {
		OutTradeNo string `json:"outTradeNo"`
		Reason     string `json:"reason"`
		Operator   string `json:"operator"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	if strings.TrimSpace(body.OutTradeNo) == "" {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "缺少 outTradeNo"})
		return
	}
	order := a.findOrderByOutTradeNo(r, body.OutTradeNo)
	if order == nil {
		setFail(w, "订单不存在")
		return
	}
	operator := strings.TrimSpace(body.Operator)
	if operator == "" {
		operator = "ops"
	}
	if len([]rune(operator)) > 64 {
		operator = string([]rune(operator)[:64])
	}
	a.doRefund(w, r, order.TenantID, operator, body.OutTradeNo, body.Reason, "运维退款")
}
