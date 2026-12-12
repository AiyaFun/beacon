package api

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

// 合成验证（轮13 组1）：ops 写动作只动合成租户/渠道/规则，每动作审计落账断言。
func TestOpsWriteSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	mem.OpsMembers = []store.OpsMemberRow{
		{ID: "m1", Name: "超管甲", TenantID: "t1", Status: "active", PlatformAdmin: true},
		{ID: "m2", Name: "成员乙", TenantID: "t-synth", Status: "active"},
	}
	mem.OpsTenantsSeed = []store.OpsTenantRow{
		{ID: "t1", Name: "超管自家", Plan: "enterprise", Status: "active"},
		{ID: "t-synth", Name: "合成租户", Plan: "free", Status: "active"},
	}
	mem.OpsProvidersSeed = []store.OpsProviderRow{
		{ID: "pp1", Label: "合成渠道", Vendor: "deepseek", BaseURL: "https://api.deepseek.com", Model: "deepseek-chat", Region: "cn", Routing: "{}", Enabled: true, HasKey: true},
	}
	mem.OpsRulesSeed = []store.OpsRuleRow{
		{ID: "r1", Platform: "douyin", Field: "followers", Status: "active", Version: 2, Selectors: "{}", Anchors: "{}"},
		{ID: "r2", Platform: "douyin", Field: "followers", Status: "retired", Version: 1, Selectors: "{}", Anchors: "{}"},
		{ID: "r3", Platform: "douyin", Field: "likes", Status: "candidate", Version: 1, Selectors: "{}", Anchors: "{}"},
	}
	auditCount := func(action string) int {
		n := 0
		for _, r := range mem.OpsAuditSeed {
			if r.Action == action {
				n++
			}
		}
		return n
	}
	post := func(path, body string) string {
		rec := do(a, "POST", path, h, body)
		return rec.Body.String()
	}

	// 改套餐：坏档位拒且不写审计
	if b := post("/api/app/ops/tenant/plan", `{"tenantId":"t-synth","plan":"gold"}`); !strings.Contains(b, "不支持的档位") || auditCount("tenant.plan") != 0 {
		t.Fatalf("坏档位: %s", b)
	}
	// 改套餐成功 + 审计（before/after）
	if b := post("/api/app/ops/tenant/plan", `{"tenantId":"t-synth","plan":"personal","expiresAt":"2026-12-31"}`); !strings.Contains(b, `"ok":true`) {
		t.Fatalf("改套餐: %s", b)
	}
	if mem.OpsTenantsSeed[1].Plan != "personal" || mem.OpsTenantsSeed[1].PlanExpiresAt == nil {
		t.Fatalf("套餐未落: %+v", mem.OpsTenantsSeed[1])
	}
	if auditCount("tenant.plan") != 1 || !strings.Contains(mem.OpsAuditSeed[len(mem.OpsAuditSeed)-1].Detail, `"before"`) {
		t.Fatalf("审计未落: %+v", mem.OpsAuditSeed)
	}
	// 封禁：无原因拒、封自己拒、封演示拒
	if b := post("/api/app/ops/tenant/suspend", `{"tenantId":"t-synth","reason":" "}`); !strings.Contains(b, "封禁原因") {
		t.Fatalf("无原因应拒: %s", b)
	}
	if b := post("/api/app/ops/tenant/suspend", `{"tenantId":"t1","reason":"x"}`); !strings.Contains(b, "自己") {
		t.Fatalf("封自己应拒: %s", b)
	}
	if b := post("/api/app/ops/tenant/suspend", `{"tenantId":"demo-tenant-fixed-0001","reason":"x"}`); !strings.Contains(b, "演示租户") {
		t.Fatalf("封演示应拒: %s", b)
	}
	if b := post("/api/app/ops/tenant/suspend", `{"tenantId":"t-synth","reason":"合成违规"}`); !strings.Contains(b, `"ok":true`) || mem.OpsTenantsSeed[1].Status != "suspended" || auditCount("tenant.suspend") != 1 {
		t.Fatalf("封禁: %s status=%s", b, mem.OpsTenantsSeed[1].Status)
	}
	if b := post("/api/app/ops/tenant/resume", `{"tenantId":"t-synth"}`); !strings.Contains(b, `"ok":true`) || mem.OpsTenantsSeed[1].Status != "active" || auditCount("tenant.resume") != 1 {
		t.Fatalf("解封: %s", b)
	}
	// 收回自己超管位拒；授予成员乙成功+审计
	if b := post("/api/app/ops/member/platform-admin", `{"memberId":"m1","value":false}`); !strings.Contains(b, "不能收回自己") {
		t.Fatalf("收回自己应拒: %s", b)
	}
	if b := post("/api/app/ops/member/platform-admin", `{"memberId":"m2","value":true}`); !strings.Contains(b, `"ok":true`) || !mem.OpsMembers[1].PlatformAdmin || auditCount("member.platform_admin") != 1 {
		t.Fatalf("授予超管: %s", b)
	}
	// 渠道：坏端点拒、合成 Key 建渠道成功（审计 detail 不含 Key）
	if b := post("/api/app/ops/provider/create", `{"label":"坏渠道","vendor":"deepseek","baseUrl":"https://evil.example.com","apiKey":"sk-synth","model":"m"}`); strings.Contains(b, `"ok":true`) {
		t.Fatalf("坏端点应拒: %s", b)
	}
	b := post("/api/app/ops/provider/create", `{"label":"合成新渠道","vendor":"deepseek","baseUrl":"https://api.deepseek.com","apiKey":"sk-synth-fake","model":"deepseek-chat","region":"cn"}`)
	if !strings.Contains(b, `"ok":true`) || auditCount("provider.create") != 1 {
		t.Fatalf("建渠道: %s", b)
	}
	last := mem.OpsAuditSeed[len(mem.OpsAuditSeed)-1]
	if strings.Contains(last.Detail, "sk-synth") || strings.Contains(b, "sk-synth") {
		t.Fatalf("审计/回参不得含 Key: %s %s", last.Detail, b)
	}
	// 路由：未知功能拒、image 指非 doubao 拒、chat 指合成渠道成功
	if b := post("/api/app/ops/provider/routing", `{"fn":"nope","providerId":"pp1"}`); !strings.Contains(b, "未知的功能") {
		t.Fatalf("未知功能: %s", b)
	}
	if b := post("/api/app/ops/provider/routing", `{"fn":"image","providerId":"pp1"}`); !strings.Contains(b, "豆包") {
		t.Fatalf("image 路由闸: %s", b)
	}
	if b := post("/api/app/ops/provider/routing", `{"fn":"chat","providerId":"pp1"}`); !strings.Contains(b, `"ok":true`) || auditCount("setting.update") < 1 {
		t.Fatalf("路由: %s", b)
	}
	// AI 配置：越界温度被 normalize 丢弃、预算落账
	if b := post("/api/app/ops/ai-config/save", `{"functions":{"chat":{"temperature":9,"timeoutMs":5000}},"budget":{"dailyUsdCap":3}}`); !strings.Contains(b, `"ok":true`) {
		t.Fatalf("存配置: %s", b)
	}
	saved := mem.OpsSettings["ai.config"]
	if strings.Contains(saved, `"temperature":9`) || !strings.Contains(saved, "5000") {
		t.Fatalf("normalize 口径: %s", saved)
	}
	// 规则：发布 candidate（旧 active 退役）+ 回滚（上一版点亮）
	if b := post("/api/app/ops/rule/activate", `{"ruleId":"r3"}`); !strings.Contains(b, `"ok":true`) {
		t.Fatalf("发布规则: %s", b)
	}
	// likes 字段此前无 active，发布后 r3 active；再对 followers 回滚：v2 退、v1 亮
	if b := post("/api/app/ops/rule/rollback", `{"platform":"douyin","field":"followers"}`); !strings.Contains(b, `"ok":true`) {
		t.Fatalf("回滚: %s", b)
	}
	byID := map[string]string{}
	for _, r := range mem.OpsRulesSeed {
		byID[r.ID] = r.Status
	}
	if byID["r1"] != "retired" || byID["r2"] != "active" || byID["r3"] != "active" {
		t.Fatalf("规则状态机: %v", byID)
	}
	if auditCount("parser.publish") != 1 || auditCount("parser.rollback") != 1 {
		t.Fatalf("规则审计: %v", mem.OpsAuditSeed)
	}
	// 无 active 可回滚 → 拒
	if b := post("/api/app/ops/rule/rollback", `{"platform":"x","field":"y"}`); strings.Contains(b, `"ok":true`) {
		t.Fatalf("无规则回滚应拒: %s", b)
	}
	// 闸门：连通性测试/候选生成不真触发
	if b := post("/api/app/ops/provider/test", `{"id":"pp1"}`); !strings.Contains(b, "不真测") {
		t.Fatalf("测试闸: %s", b)
	}
	if b := post("/api/app/ops/rule/propose", `{"incidentId":"i1"}`); !strings.Contains(b, "未迁") {
		t.Fatalf("生成闸: %s", b)
	}
}

// 非超管与未登录对写端点统一 404（探活口径）。
func TestOpsWriteGate404(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	mem.OpsMembers = []store.OpsMemberRow{{ID: "m1", Name: "甲", TenantID: "t1", Status: "active", PlatformAdmin: false}}
	for _, p := range []string{"/api/app/ops/tenant/plan", "/api/app/ops/provider/create", "/api/app/ops/rule/activate"} {
		if rec := do(a, "POST", p, h, `{}`); rec.Code != 404 {
			t.Fatalf("非超管 %s 应 404 got %d", p, rec.Code)
		}
		if rec := do(a, "POST", p, nil, `{}`); rec.Code != 404 {
			t.Fatalf("未登录 %s 应 404 got %d", p, rec.Code)
		}
	}
}
