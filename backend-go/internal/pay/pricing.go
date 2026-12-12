package pay

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"
)

// ── 定价（与 lib/pay/pricing.ts 逐项对齐；金额只在服务端算）──

const LifetimeMonths = 1188
const ByokLifetimeFen = 299900

type planPrice struct {
	Name     string
	MonthFen int64
	YearFen  int64
}

var pricingTable = map[string]planPrice{
	"personal": {"标准版", 12900, 129000},
	"byok":     {"自带 Key 版", 6900, 69000},
}

func PlanName(p string) string {
	if v, ok := pricingTable[p]; ok {
		return v.Name
	}
	return p
}

func IsPeriodMonths(x int) bool { return x == 1 || x == 12 || x == LifetimeMonths }
func IsLifetime(x int) bool     { return x == LifetimeMonths }

func AmountFenFor(plan string, periodMonths int) (int64, error) {
	if !IsPaidPlan(plan) {
		return 0, fmt.Errorf("不可下单的档位：%s", plan)
	}
	if !IsPeriodMonths(periodMonths) {
		return 0, fmt.Errorf("不支持的购买时长：%d 个月（仅 1 / 12 / 永久买断）", periodMonths)
	}
	if IsLifetime(periodMonths) {
		if plan != "byok" {
			return 0, fmt.Errorf("永久买断仅支持自带 Key 版，%s不可买断", pricingTable[plan].Name)
		}
		return ByokLifetimeFen, nil
	}
	if periodMonths == 12 {
		return pricingTable[plan].YearFen, nil
	}
	return pricingTable[plan].MonthFen, nil
}

func DailyFenOf(plan string) float64 {
	if !IsPaidPlan(plan) {
		return 0
	}
	return float64(pricingTable[plan].MonthFen) / 30
}

func DescriptionFor(plan string, periodMonths int) string {
	if IsLifetime(periodMonths) {
		return fmt.Sprintf("烽火台 %s 永久买断", pricingTable[plan].Name)
	}
	if periodMonths == 12 {
		return fmt.Sprintf("烽火台 %s 年付", pricingTable[plan].Name)
	}
	return fmt.Sprintf("烽火台 %s 月付", pricingTable[plan].Name)
}

// ── 购买闸（lib/pay/plan.ts assertCanPurchase）──

func effectivePlanStr(plan string, exp *time.Time, now time.Time) string {
	if plan == "" {
		plan = "free"
	}
	if plan == "free" || exp == nil {
		return plan
	}
	if exp.After(now) {
		return plan
	}
	return "free"
}

func isPlanExpired(plan string, exp *time.Time, now time.Time) bool {
	if plan == "" || plan == "free" || exp == nil {
		return false
	}
	return !exp.After(now)
}

func AssertCanPurchase(currentPlan string, currentExpiresAt *time.Time, newPlan string, periodMonths int, now time.Time) error {
	if effectivePlanStr(currentPlan, currentExpiresAt, now) == "enterprise" {
		return fmt.Errorf("当前为企业版，暂不支持自助购买%s，如需变更套餐请联系商务。", PlanName(newPlan))
	}
	if IsPaidPlan(currentPlan) && currentExpiresAt == nil {
		return fmt.Errorf("当前 %s 为永久有效（无到期日），自助购买会把它改成有期限的套餐。如需变更套餐请联系客服处理。", PlanName(currentPlan))
	}
	if IsLifetime(periodMonths) {
		return nil
	}
	if currentExpiresAt == nil || isPlanExpired(currentPlan, currentExpiresAt, now) || !IsPaidPlan(currentPlan) {
		return nil
	}
	if currentPlan == newPlan {
		return nil
	}
	if DailyFenOf(newPlan) < DailyFenOf(currentPlan) {
		return fmt.Errorf("当前 %s 仍在有效期内（至 %s），不能直接降档到%s。可等当前套餐到期后再购买，或联系客服处理。",
			PlanName(currentPlan), currentExpiresAt.Format("2006-01-02"), PlanName(newPlan))
	}
	return nil
}

// ── 退款口径（lib/pay/refund-amount.ts，纯函数）──

type RefundPolicy struct {
	Kind          string `json:"kind"`
	RefundFen     int64  `json:"refundFen"`
	TotalDays     int    `json:"totalDays"`
	UsedDays      int    `json:"usedDays"`
	RemainingDays int    `json:"remainingDays"`
	ConsumedCount int    `json:"consumedCount"`
	Reason        string `json:"reason"`
}

func RefundPolicyFor(amountFen int64, periodMonths int, grantedDays *int, newPlanExpiresAt *time.Time, consumedCount int, now time.Time) RefundPolicy {
	totalDays := 0
	if grantedDays != nil {
		totalDays = *grantedDays
	}
	remaining := 0
	if newPlanExpiresAt != nil {
		remaining = int(math.Ceil(newPlanExpiresAt.Sub(now).Hours() / 24))
		if remaining < 0 {
			remaining = 0
		}
	}
	used := totalDays - remaining
	if used < 0 {
		used = 0
	}
	if consumedCount <= 0 {
		return RefundPolicy{Kind: "full", RefundFen: amountFen, TotalDays: totalDays, UsedDays: 0, RemainingDays: totalDays, ConsumedCount: 0, Reason: "未消耗任何 AI 次数，可全额退款。"}
	}
	if IsLifetime(periodMonths) {
		return RefundPolicy{Kind: "manual", RefundFen: 0, TotalDays: totalDays, UsedDays: used, RemainingDays: remaining, ConsumedCount: consumedCount, Reason: "永久买断已开始使用，不支持自助退款，请联系客服核对处理。"}
	}
	if totalDays <= 0 {
		return RefundPolicy{Kind: "manual", RefundFen: 0, TotalDays: totalDays, UsedDays: used, RemainingDays: remaining, ConsumedCount: consumedCount, Reason: "订单发放天数异常，无法自动折算，请联系客服处理。"}
	}
	raw := int64(math.Round(float64(amountFen) * float64(remaining) / float64(totalDays)))
	refund := raw
	if refund > amountFen {
		refund = amountFen
	}
	if refund < 0 {
		refund = 0
	}
	return RefundPolicy{Kind: "prorated", RefundFen: refund, TotalDays: totalDays, UsedDays: used, RemainingDays: remaining, ConsumedCount: consumedCount,
		Reason: fmt.Sprintf("已使用 %d 天、剩余 %d 天。按剩余天数折算，可退 ¥%.2f。", used, remaining, float64(refund)/100)}
}

// ── 单号 / 字符（lib/pay/sign.ts）──

func StripAstralChars(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 0x10000 {
			return -1
		}
		return r
	}, s)
}

func IsValidOutTradeNo(s string) bool {
	if len(s) < 6 || len(s) > 32 {
		return false
	}
	for _, r := range s {
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == '|' || r == '*') {
			return false
		}
		if r > 127 {
			return false
		}
	}
	return true
}

func base36Upper(n int64) string {
	if n == 0 {
		return "0"
	}
	const digits = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	var b []byte
	for n > 0 {
		b = append([]byte{digits[n%36]}, b...)
		n /= 36
	}
	return string(b)
}

func newNoWithPrefix(prefix string, now time.Time, randHex string) string {
	ts := base36Upper(now.UnixMilli())
	for len(ts) < 9 {
		ts = "0" + ts
	}
	r := strings.ToUpper(randHex)
	if len(r) > 11 {
		r = r[:11]
	}
	return prefix + ts + r
}

func OutRefundNoForOrder(orderID string) string {
	no := "bcr_" + orderID
	if len(no) > 32 {
		no = no[:32]
	}
	return no
}

// PricingTable 展示用价目（与 TS PRICING/displayFenFor 同源常量，SPA 不手写第二份数字）。
func PricingTable() []map[string]any {
	out := []map[string]any{}
	for _, p := range []string{"personal", "byok"} {
		v := pricingTable[p]
		row := map[string]any{"plan": p, "name": v.Name, "monthFen": v.MonthFen, "yearFen": v.YearFen}
		if p == "byok" {
			row["lifetimeFen"] = int64(ByokLifetimeFen)
			row["lifetimeMonths"] = LifetimeMonths
		}
		out = append(out, row)
	}
	return out
}
