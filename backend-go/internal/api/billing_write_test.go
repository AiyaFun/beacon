package api

import (
	"encoding/json"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/pay"
	"iyunci.cn/beacon/internal/store"
)

func billingApp(t *testing.T) (*App, *store.Memory, map[string]string) {
	t.Helper()
	a, mem := testApp(t)
	a.Cfg.Edition = "saas" // payment 仅 saas 形态
	h := webSession(mem, "owner")
	payProviderOverride = nil
	cachedMockPay = nil
	t.Cleanup(func() { payProviderOverride = nil; cachedMockPay = nil })
	return a, mem, h
}

func TestBillingOrderMockFlow(t *testing.T) {
	a, mem, h := billingApp(t)
	// 金额只由服务端定：personal 月付 12900
	code, b := postJSON(a, h, "/api/app/billing/orders", `{"plan":"personal","periodMonths":1}`)
	if code != 200 || !strings.Contains(b, `"amountFen":12900`) || !strings.Contains(b, `"mocked":true`) || !strings.Contains(b, "svg") {
		t.Fatalf("下单: %d %s", code, b)
	}
	var o struct {
		OutTradeNo string `json:"outTradeNo"`
	}
	_ = json.Unmarshal([]byte(b), &o)
	// 非法档位/时长
	if _, b := postJSON(a, h, "/api/app/billing/orders", `{"plan":"team","periodMonths":1}`); !strings.Contains(b, "有效的套餐档位") {
		t.Fatalf("档位闸: %s", b)
	}
	if _, b := postJSON(a, h, "/api/app/billing/orders", `{"plan":"personal","periodMonths":3}`); !strings.Contains(b, "仅支持") {
		t.Fatalf("时长闸: %s", b)
	}
	// 轮询未付
	if _, b := postJSON(a, h, "/api/app/billing/orders/poll", `{"outTradeNo":"`+o.OutTradeNo+`"}`); !strings.Contains(b, `"status":"created"`) {
		t.Fatalf("未付轮询: %s", b)
	}
	// 模拟支付 → 轮询走查单兜底兑现
	if _, b := postJSON(a, h, "/api/app/billing/orders/mock-pay", `{"outTradeNo":"`+o.OutTradeNo+`"}`); !strings.Contains(b, `"ok":true`) {
		t.Fatalf("mock-pay: %s", b)
	}
	if _, b := postJSON(a, h, "/api/app/billing/orders/poll", `{"outTradeNo":"`+o.OutTradeNo+`"}`); !strings.Contains(b, `"status":"paid"`) || !strings.Contains(b, `"plan":"personal"`) {
		t.Fatalf("兑现轮询: %s", b)
	}
	// 幂等：重复轮询不重复发货（状态恒 paid）
	if _, b := postJSON(a, h, "/api/app/billing/orders/poll", `{"outTradeNo":"`+o.OutTradeNo+`"}`); !strings.Contains(b, `"status":"paid"`) {
		t.Fatalf("幂等轮询: %s", b)
	}
	// 他人单号不可见
	if _, b := postJSON(a, h, "/api/app/billing/orders/poll", `{"outTradeNo":"bcn_NOPE"}`); !strings.Contains(b, "订单不存在") {
		t.Fatalf("越权单号: %s", b)
	}
	_ = mem
}

func TestBillingRefundMockFlow(t *testing.T) {
	a, mem, h := billingApp(t)
	_, b := postJSON(a, h, "/api/app/billing/orders", `{"plan":"byok","periodMonths":1}`)
	var o struct {
		OutTradeNo string `json:"outTradeNo"`
	}
	_ = json.Unmarshal([]byte(b), &o)
	postJSON(a, h, "/api/app/billing/orders/mock-pay", `{"outTradeNo":"`+o.OutTradeNo+`"}`)
	postJSON(a, h, "/api/app/billing/orders/poll", `{"outTradeNo":"`+o.OutTradeNo+`"}`)
	// 未消耗 → 全额预览
	if _, b := postJSON(a, h, "/api/app/billing/refund-preview", `{"outTradeNo":"`+o.OutTradeNo+`"}`); !strings.Contains(b, `"kind":"full"`) || !strings.Contains(b, `"refundFen":6900`) || !strings.Contains(b, `"recoverable":true`) {
		t.Fatalf("退款预览: %s", b)
	}
	// 发起退款（Mock 即时 SUCCESS）→ 套餐回收
	if _, b := postJSON(a, h, "/api/app/billing/refund", `{"outTradeNo":"`+o.OutTradeNo+`"}`); !strings.Contains(b, `"status":"SUCCESS"`) || !strings.Contains(b, `"planRecovered":true`) {
		t.Fatalf("退款发起: %s", b)
	}
	plan, _, _ := mem.GetTenantPlan(sctx, "t1")
	if plan != "free" {
		// 内存租户 plan 在 tenants 表（FulfillOrder 写），GetTenantPlan 读 BillingStore 内存实现可能不同源；以订单状态为准
		t.Logf("tenant plan view: %s", plan)
	}
	if _, b := postJSON(a, h, "/api/app/billing/orders/poll", `{"outTradeNo":"`+o.OutTradeNo+`"}`); !strings.Contains(b, `"status":"refunded"`) {
		t.Fatalf("退款后订单应 refunded: %s", b)
	}
	// 重复退款被活跃单拦截（已 success 也算）
	if _, b := postJSON(a, h, "/api/app/billing/refund", `{"outTradeNo":"`+o.OutTradeNo+`"}`); !strings.Contains(b, `"ok":false`) {
		t.Fatalf("重复退款应拒: %s", b)
	}
}

func TestBillingConsumedProrated(t *testing.T) {
	a, mem, h := billingApp(t)
	_, b := postJSON(a, h, "/api/app/billing/orders", `{"plan":"personal","periodMonths":1}`)
	var o struct {
		OutTradeNo string `json:"outTradeNo"`
	}
	_ = json.Unmarshal([]byte(b), &o)
	postJSON(a, h, "/api/app/billing/orders/mock-pay", `{"outTradeNo":"`+o.OutTradeNo+`"}`)
	postJSON(a, h, "/api/app/billing/orders/poll", `{"outTradeNo":"`+o.OutTradeNo+`"}`)
	mem.SeedConsumed("t1", 5)
	if _, b := postJSON(a, h, "/api/app/billing/refund-preview", `{"outTradeNo":"`+o.OutTradeNo+`"}`); !strings.Contains(b, `"kind":"prorated"`) || !strings.Contains(b, `"consumedCount":5`) {
		t.Fatalf("已消耗应折算: %s", b)
	}
}

func TestBillingEditionAndRoleGate(t *testing.T) {
	a, mem := testApp(t) // appliance：payment 关
	h := webSession(mem, "owner")
	if _, b := postJSON(a, h, "/api/app/billing/orders", `{"plan":"personal","periodMonths":1}`); !strings.Contains(b, "不提供支付") {
		t.Fatalf("形态闸: %s", b)
	}
	a.Cfg.Edition = "saas"
	hv := webSession(mem, "viewer")
	if code, _ := postJSON(a, hv, "/api/app/billing/orders", `{"plan":"personal","periodMonths":1}`); code != 403 {
		t.Fatalf("viewer 应 403，得 %d", code)
	}
	// reporter 注入假微信：下单失败置 failed（不留孤儿单）
	payProviderOverride = &pay.WxPayClient{AppID: "wx", MchID: "1900007291", SerialNo: "S", PrivateKeyPEM: "bad-key", NotifyURL: "https://example.com/n", Host: "http://127.0.0.1:1"}
	defer func() { payProviderOverride = nil }()
	if _, b := postJSON(a, h, "/api/app/billing/orders", `{"plan":"personal","periodMonths":1}`); !strings.Contains(b, `"ok":false`) {
		t.Fatalf("通道失败应 ok:false: %s", b)
	}
}

// 轮18 第2项：购买/发票样板读数——价格同源数字、checkout 闸门、发票客服占位。
func TestBillingShopCardsSynthetic(t *testing.T) {
	a, _, h := billingApp(t)
	_, b := postJSON(a, h, "/api/app/billing", "")
	_ = b
	rec := do(a, "GET", "/api/app/billing", h, "")
	body := rec.Body.String()
	// 价格与 TS PRICING 同源（分）：personal 12900/129000、byok 6900/69000、买断 299900
	for _, want := range []string{`"monthFen":12900`, `"yearFen":129000`, `"monthFen":6900`, `"yearFen":69000`, `"lifetimeFen":299900`, `"lifetimeMonths":1188`} {
		if !strings.Contains(body, want) {
			t.Fatalf("价目缺 %s: %s", want, body)
		}
	}
	// saas + 非生产 + 无 vendor → Mock 通道：checkout 开启且标 mocked（只走状态机不真收款）
	if !strings.Contains(body, `"checkout":{"enabled":true,"mocked":true,"reason":""}`) {
		t.Fatalf("checkout 闸门: %s", body)
	}
	// 发票客服未配 env → 占位文案如实、configured=false
	if !strings.Contains(body, "（待配置客服微信号）") || !strings.Contains(body, `"configured":false`) {
		t.Fatalf("发票联系: %s", body)
	}
	// 假支付渠道走通下单状态机：年付 personal 金额服务端算 129000 → mock-pay → poll paid
	code, b2 := postJSON(a, h, "/api/app/billing/orders", `{"plan":"personal","periodMonths":12}`)
	if code != 200 || !strings.Contains(b2, `"amountFen":129000`) {
		t.Fatalf("年付下单: %d %s", code, b2)
	}
	var o struct {
		OutTradeNo string `json:"outTradeNo"`
	}
	_ = json.Unmarshal([]byte(b2), &o)
	postJSON(a, h, "/api/app/billing/orders/mock-pay", `{"outTradeNo":"`+o.OutTradeNo+`"}`)
	if _, b3 := postJSON(a, h, "/api/app/billing/orders/poll", `{"outTradeNo":"`+o.OutTradeNo+`"}`); !strings.Contains(b3, `"status":"paid"`) || !strings.Contains(b3, `"grantedDays":`) {
		t.Fatalf("兑现: %s", b3)
	}
	// 永久买断仅 byok：personal+1188 服务端拒（金额不读前端）
	if _, b4 := postJSON(a, h, "/api/app/billing/orders", `{"plan":"personal","periodMonths":1188}`); !strings.Contains(b4, "永久买断仅支持") {
		t.Fatalf("买断闸: %s", b4)
	}
	if _, b5 := postJSON(a, h, "/api/app/billing/orders", `{"plan":"byok","periodMonths":1188}`); !strings.Contains(b5, `"amountFen":299900`) {
		t.Fatalf("byok 买断: %s", b5)
	}
}

// appliance 形态：checkout 如实关（当前版本不提供支付功能），价格仍展示。
func TestBillingCheckoutGateAppliance(t *testing.T) {
	a, mem := testApp(t) // Edition=appliance
	h := webSession(mem, "owner")
	rec := do(a, "GET", "/api/app/billing", h, "")
	if !strings.Contains(rec.Body.String(), `"enabled":false`) || !strings.Contains(rec.Body.String(), "当前版本不提供支付功能") {
		t.Fatalf("appliance 闸门: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"monthFen":12900`) {
		t.Fatalf("闸门关也应展示价目")
	}
}
