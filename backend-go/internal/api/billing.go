package api

import (
	"net/http"
	"os"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/pay"
	"iyunci.cn/beacon/internal/store"
)

// ── billing 域 ──
// 已迁：GET /api/app/billing（套餐懒判断 effectivePlan + 近 10 单，与 TS billing/page.tsx 口径一致，不含用量账单/价值小票）。
// 写面（下单/轮询查单兜底/模拟支付/退款预览/退款发起）已迁至 billing_write.go（pay 包：定价/签名/QR/APIv3 客户端/Mock）。
// 真实商户联调未做：BEACON_PAY_VENDOR=wxpay 且凭证齐备才构造真实客户端，上线前须向商户侧确认公钥模式。

func effectivePlan(plan string, exp *time.Time, now time.Time) (string, bool) {
	if plan == "" {
		plan = "free"
	}
	if plan == "free" || exp == nil {
		return plan, false
	}
	if exp.After(now) {
		return plan, false
	}
	return "free", true
}

func (a *App) billingGet(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	ss, ok := a.Store.(store.BillingStore)
	if !ok {
		notMigrated(w, "billing store")
		return
	}
	plan, exp, err := ss.GetTenantPlan(r.Context(), s.TenantID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	orders, err := ss.ListBillingOrders(r.Context(), s.TenantID, 10)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if orders == nil {
		orders = []store.BillingOrder{}
	}
	eff, expired := effectivePlan(plan, exp, time.Now())
	tier := platformTier(eff)
	resp := map[string]any{"ok": true, "plan": plan, "effectivePlan": eff, "expired": expired, "planExpiresAt": exp, "canManage": canRole(s.Role, "billing.manage"), "orders": orders, "tier": map[string]any{"daily": tier[0], "monthly": tier[1]}}
	if rs, ok2 := a.Store.(store.BillingReadStore); ok2 {
		nowBJ := time.Now().In(beijingLoc)
		monthStart := time.Date(nowBJ.Year(), nowBJ.Month(), 1, 0, 0, 0, 0, beijingLoc)
		todayStart := time.Date(nowBJ.Year(), nowBJ.Month(), nowBJ.Day(), 0, 0, 0, 0, beijingLoc)
		var days []time.Time
		for i := 6; i >= 0; i-- {
			days = append(days, todayStart.AddDate(0, 0, -i))
		}
		if u, err := rs.BillingUsage(r.Context(), s.TenantID, monthStart, days); err == nil {
			resp["usage"] = u
		}
		if v, err := rs.BillingValueReceipt(r.Context(), s.AccountID, s.WorkspaceID, monthStart); err == nil {
			resp["valueReceipt"] = map[string]any{"recommended": v.Recommended, "adopted": v.Adopted, "drafts": v.Drafts, "published": v.Published, "blocked": v.Blocked, "derived": v.Derived, "memories": v.Memories, "total": v.Total}
		}
	}
	resp["pricing"] = pay.PricingTable()
	resp["invoice"] = invoiceContact()
	if !a.Cfg.PaymentEnabled() {
		resp["checkout"] = map[string]any{"enabled": false, "reason": "当前版本不提供支付功能", "mocked": false}
	} else if provider, perr := a.payProvider(); perr != "" {
		resp["checkout"] = map[string]any{"enabled": false, "reason": perr, "mocked": false}
	} else {
		resp["checkout"] = map[string]any{"enabled": true, "reason": "", "mocked": provider.Mocked()}
	}
	httpx.JSON(w, 200, resp)
}

// invoiceContact 对位 lib/constants invoiceContact：客服微信/邮箱走 env，未配回占位文案。
func invoiceContact() map[string]any {
	wechat := strings.TrimSpace(os.Getenv("BEACON_CS_WECHAT"))
	email := strings.TrimSpace(os.Getenv("BEACON_CS_EMAIL"))
	configured := wechat != "" || email != ""
	if wechat == "" {
		wechat = "（待配置客服微信号）"
	}
	if email == "" {
		email = "（待配置客服邮箱）"
	}
	return map[string]any{"wechat": wechat, "email": email, "configured": configured}
}

func (a *App) billingWriteStub(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if _, ok := a.requireSession(w, r); !ok {
		return
	}
	httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_migrated", "error": "billing 写面（下单/查单/退款）依赖微信支付下单与查单兜底，未迁，继续走 TS"})
}

// platformTier 对位 TS PLATFORM_TIERS（platform 源）；未知 plan 按 free 最严档。
func platformTier(plan string) [2]int {
	switch plan {
	case "trial", "personal":
		return [2]int{200, 3000}
	case "enterprise":
		return [2]int{5000, 100000}
	default: // free、byok（平台 Key 兜底档）、未知
		return [2]int{30, 300}
	}
}
