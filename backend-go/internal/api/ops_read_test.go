package api

import (
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/store"
)

func opsPaths() []string {
	return []string{"/api/app/ops/overview", "/api/app/ops/tenants", "/api/app/ops/ai", "/api/app/ops/growth", "/api/app/ops/health", "/api/app/ops/parser", "/api/app/ops/audit"}
}

func TestOpsGateRejectsNonAdmin(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	// 普通成员（库里无超管位、无 env 白名单）→ 七页全 404（对位 TS notFound）
	mem.OpsMembers = []store.OpsMemberRow{{ID: "m1", Name: "甲", TenantID: "t1", Status: "active", PlatformAdmin: false}}
	for _, p := range opsPaths() {
		rec := do(a, "GET", p, h, "")
		if rec.Code != 404 {
			t.Fatalf("非超管 %s 应 404, got %d %s", p, rec.Code, rec.Body.String())
		}
	}
	// 未登录 → 404
	for _, p := range opsPaths() {
		rec := do(a, "GET", p, nil, "")
		if rec.Code != 404 {
			t.Fatalf("未登录 %s 应 404, got %d", p, rec.Code)
		}
	}
	// 演示租户即使库位为真也拒
	mem.OpsMembers = []store.OpsMemberRow{{ID: "m1", Name: "演示", TenantID: "demo-tenant-fixed-0001", Status: "active", PlatformAdmin: true}}
	rec := do(a, "GET", "/api/app/ops/overview", h, "")
	if rec.Code != 404 {
		t.Fatalf("演示租户应 404, got %d", rec.Code)
	}
	// 被停用成员拒
	mem.OpsMembers = []store.OpsMemberRow{{ID: "m1", Name: "甲", TenantID: "t1", Status: "suspended", PlatformAdmin: true}}
	rec = do(a, "GET", "/api/app/ops/overview", h, "")
	if rec.Code != 404 {
		t.Fatalf("停用成员应 404, got %d", rec.Code)
	}
}

func TestOpsAdminReadsSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	now := time.Now()
	phone := "13800138000"
	mem.OpsMembers = []store.OpsMemberRow{{ID: "m1", Name: "超管甲", TenantID: "t1", Status: "active", PlatformAdmin: true, Phone: &phone}}
	exp := now.Add(30 * 24 * time.Hour)
	mem.OpsTenantsSeed = []store.OpsTenantRow{
		{ID: "t1", Name: "测试工作区", Plan: "team", Status: "active", PlanExpiresAt: &exp, CreatedAt: now},
		{ID: "t2", Name: "过期租户", Plan: "personal", Status: "suspended", PlanExpiresAt: &now, CreatedAt: now},
	}
	mem.OpsAuditSeed = []store.OpsAuditRow{
		{ID: "a1", ActorMemberID: "m1", ActorName: "超管甲", Action: "tenant.plan", TargetType: "tenant", TargetID: "t2", TargetLabel: "过期租户", Detail: `{"before":"free","after":"team"}`, CreatedAt: now},
	}
	mem.OpsProvidersSeed = []store.OpsProviderRow{
		{ID: "pp1", Label: "主渠道", Vendor: "openai", BaseURL: "https://api.example.com", Model: "gpt-x", Region: "overseas", Routing: `{}`, Enabled: true, HasKey: true, CreatedAt: now},
	}
	mem.LlmCalls = []store.LlmCallRow{
		{ID: "lc1", Fn: "scoring", Provider: "p", Model: "m", CostUsd: 0.5, Source: "platform", CreatedAt: now},
		{ID: "lc2", Fn: "chat", Provider: "p", Model: "m", CostUsd: 0.25, Source: "mock", Mocked: true, CreatedAt: now},
	}
	vid := "visitor-1"
	mem.OpsFunnel = []struct {
		Row store.OpsFunnelEvent
		At  time.Time
	}{
		{Row: store.OpsFunnelEvent{Name: "landing_view", VisitorID: &vid}, At: now},
		{Row: store.OpsFunnelEvent{Name: "register_ok", VisitorID: &vid}, At: now},
		{Row: store.OpsFunnelEvent{Name: "download_click", Meta: "mac", VisitorID: &vid}, At: now},
	}
	mem.JobRuns = []store.JobRunRow{{ID: "j1", Name: "ingest_hot", Track: "batch_tenant", Status: "failed", StartedAt: now}}
	hit := 0.8
	mem.OpsRulesSeed = []store.OpsRuleRow{
		{ID: "r1", Platform: "douyin", Field: "followers", Selectors: `[".num"]`, Anchors: `["粉丝"]`, Status: "active", Version: 2, HitRate: &hit, Source: "llm"},
	}
	rec := do(a, "GET", "/api/app/ops/overview", h, "")
	if rec.Code != 200 {
		t.Fatalf("ops overview: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	// 过期租户 effectivePlan=free 不算付费；team 未过期算付费 → paid=1；suspended=1
	for _, want := range []string{`"tenantsTotal":2`, `"paidTenants":1`, `"suspended":1`, `"todayCalls":2`, `"todayFailedJobs":1`, "调整租户套餐", `"via":"db"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("ops overview 缺 %s: %s", want, body)
		}
	}
	rec = do(a, "GET", "/api/app/ops/ai", h, "")
	body = rec.Body.String()
	for _, want := range []string{"主渠道", `"hasKey":true`, `"mocked":1`, "scoring"} {
		if !strings.Contains(body, want) {
			t.Fatalf("ops ai 缺 %s: %s", want, body)
		}
	}
	if strings.Contains(body, "apiKeyEnc") {
		t.Fatalf("渠道密钥字段泄漏: %s", body)
	}
	rec = do(a, "GET", "/api/app/ops/growth?days=7", h, "")
	body = rec.Body.String()
	for _, want := range []string{"看到首页", `"visitors":1`, "注册成功"} {
		if !strings.Contains(body, want) {
			t.Fatalf("ops growth 缺 %s: %s", want, body)
		}
	}
	rec = do(a, "GET", "/api/app/ops/parser", h, "")
	if !strings.Contains(rec.Body.String(), `"hitRate":0.8`) {
		t.Fatalf("ops parser: %s", rec.Body.String())
	}
	rec = do(a, "GET", "/api/app/ops/tenants", h, "")
	if !strings.Contains(rec.Body.String(), "过期租户") || !strings.Contains(rec.Body.String(), `"effectivePlan":"free"`) {
		t.Fatalf("ops tenants: %s", rec.Body.String())
	}
	rec = do(a, "GET", "/app-spa/ops", nil, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "ops/") {
		t.Fatalf("spa ops: %d", rec.Code)
	}
}

func TestOpsBootstrapAdmin(t *testing.T) {
	t.Setenv("BEACON_PLATFORM_ADMINS", "13800138000")
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	phone := "+86 138-0013-8000" // 归一后应命中白名单
	mem.OpsMembers = []store.OpsMemberRow{{ID: "m1", Name: "引导超管", TenantID: "t1", Status: "active", PlatformAdmin: false, Phone: &phone}}
	rec := do(a, "GET", "/api/app/ops/overview", h, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"via":"bootstrap"`) {
		t.Fatalf("bootstrap 超管应放行: %d %s", rec.Code, rec.Body.String())
	}
	if !mem.OpsMembers[0].PlatformAdmin {
		t.Fatalf("bootstrap 命中应补写回库")
	}
}
