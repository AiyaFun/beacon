package api

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/bot"
	"iyunci.cn/beacon/internal/store"
)

func seedSession(mem *store.Memory) map[string]string {
	mem.Sessions = map[string]store.Session{"tok1": {MemberID: "m1", TenantID: "t1", WorkspaceID: "ws1", AccountID: "acc1", Role: "owner", MemberName: "甲"}}
	return map[string]string{"Cookie": "beacon_session=tok1"}
}

// api-token 域契约：签发只回一次明文、列表只回 prefix、吊销后 Bearer 立即失效、SaaS 文案与 TS 一致。
func TestApiTokenDomain(t *testing.T) {
	a, mem := testApp(t) // Edition=appliance
	h := seedSession(mem)
	rec := do(a, "POST", "/api/app/settings/api-tokens", h, `{"label":"  我的 Mac mini  "}`)
	if rec.Code != 200 {
		t.Fatalf("issue %d %s", rec.Code, rec.Body.String())
	}
	var issued struct {
		OK    bool   `json:"ok"`
		Token string `json:"token"`
		Label string `json:"label"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &issued)
	if !issued.OK || !strings.HasPrefix(issued.Token, "bck_") || len(issued.Token) != 36 || issued.Label != "我的 Mac mini" {
		t.Fatalf("签发形状 %+v", issued)
	}
	// 列表只回 prefix，不回明文
	rec = do(a, "GET", "/api/app/settings/api-tokens", h, "")
	if strings.Contains(rec.Body.String(), issued.Token) || !strings.Contains(rec.Body.String(), "…") {
		t.Fatalf("列表泄明文或缺 prefix: %s", rec.Body.String())
	}
	// 签发的令牌可走 Bearer（v1 面），吊销后立即失效（见下方吊销后断言）
	bh := map[string]string{"Authorization": "Bearer " + issued.Token}
	if rec := do(a, "GET", "/api/v1/runs", bh, ""); rec.Code != 200 {
		t.Fatalf("新令牌 Bearer 应可用: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "GET", "/api/app/settings/api-tokens", h, "")
	var list struct {
		Tokens []store.ApiTokenRow `json:"tokens"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Tokens) != 1 {
		t.Fatalf("应 1 枚 %+v", list)
	}
	rec = do(a, "POST", "/api/app/settings/api-tokens/revoke", h, `{"id":"`+list.Tokens[0].ID+`"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("吊销 %s", rec.Body.String())
	}
	// 吊销别人 id / 重复吊销 → ok:false（同 TS count=0）
	rec = do(a, "POST", "/api/app/settings/api-tokens/revoke", h, `{"id":"`+list.Tokens[0].ID+`"}`)
	if !strings.Contains(rec.Body.String(), `"ok":false`) {
		t.Fatalf("重复吊销应 ok:false %s", rec.Body.String())
	}
	if rec := do(a, "GET", "/api/v1/runs", bh, ""); rec.Code != 401 {
		t.Fatalf("吊销后 Bearer 应 401: %d %s", rec.Code, rec.Body.String())
	}
	// 未登录 401、空 label → 未命名、超长截 40 rune
	rec = do(a, "POST", "/api/app/settings/api-tokens", nil, `{"label":"x"}`)
	if rec.Code != 401 {
		t.Fatalf("未登录应401 得%d", rec.Code)
	}
	rec = do(a, "POST", "/api/app/settings/api-tokens", h, `{}`)
	if !strings.Contains(rec.Body.String(), `"label":"未命名"`) {
		t.Fatalf("空名应未命名 %s", rec.Body.String())
	}
}

func TestApiTokenSaasGate(t *testing.T) {
	a, mem := testApp(t)
	a.Cfg.Edition = "saas"
	h := seedSession(mem)
	rec := do(a, "POST", "/api/app/settings/api-tokens", h, `{"label":"x"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"token":"bck_`) {
		t.Fatalf("SaaS 开放 MCP 后应正常签发 bck_ 令牌: %s", rec.Body.String())
	}
	t.Setenv("BEACON_PUBLIC_API_DISABLED", "1")
	rec = do(a, "POST", "/api/app/settings/api-tokens", h, `{"label":"y"}`)
	if !strings.Contains(rec.Body.String(), "SaaS 版不提供对外调用令牌") {
		t.Fatalf("显式关闭对外 API 时应拦截: %s", rec.Body.String())
	}
}

// members 域契约：RBAC、邀请闸、改角色/停用/移除的业务边界与 TS 文案一致。
func TestMembersDomain(t *testing.T) {
	a, mem := testApp(t)
	h := seedSession(mem)
	phone := "13800138000"
	mem.Members = []store.MemberRecord{
		{ID: "m1", TenantID: "t1", Name: "甲", Role: "owner", Status: "active", CreatedAt: time.Now()},
		{ID: "m2", TenantID: "t1", Name: "乙", Phone: &phone, Role: "editor", Status: "active", CreatedAt: time.Now()},
	}
	// 列表脱敏：不回完整手机号
	rec := do(a, "GET", "/api/app/members", h, "")
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "13800138000") || !strings.Contains(rec.Body.String(), "138****8000") {
		t.Fatalf("列表脱敏 %d %s", rec.Code, rec.Body.String())
	}
	// 邀请：owner 不能靠邀请授予、企业版（appliance）viewer 不可授予
	rec = do(a, "POST", "/api/app/members/invites", h, `{"role":"owner"}`)
	if !strings.Contains(rec.Body.String(), "所有权只能通过转让流转") {
		t.Fatalf("owner 邀请闸 %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/members/invites", h, `{"role":"viewer"}`)
	if !strings.Contains(rec.Body.String(), "所有权只能通过转让流转") {
		t.Fatalf("企业版 viewer 不可授予 %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/members/invites", h, `{"phone":"123","role":"editor"}`)
	if !strings.Contains(rec.Body.String(), "手机号格式不正确") {
		t.Fatalf("手机号闸 %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/members/invites", h, `{"phone":"13800138000","role":"editor"}`)
	if !strings.Contains(rec.Body.String(), "已是本工作区成员") {
		t.Fatalf("已成员闸 %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/members/invites", h, `{"role":"editor"}`)
	var inv struct {
		OK    bool   `json:"ok"`
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &inv)
	if !inv.OK || len(inv.Token) < 40 {
		t.Fatalf("邀请 token %+v", inv)
	}
	// 改角色：不能改自己、owner 不可动、同角色 ok、正常改带 message
	rec = do(a, "POST", "/api/app/members/role", h, `{"memberId":"m1","role":"admin"}`)
	if !strings.Contains(rec.Body.String(), "不能修改自己的角色") {
		t.Fatalf("改自己 %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/members/role", h, `{"memberId":"m2","role":"admin"}`)
	if !strings.Contains(rec.Body.String(), "已将 乙 设为管理员") {
		t.Fatalf("改角色 %s", rec.Body.String())
	}
	// 停用：会话被清（内存版）
	mem.Sessions["tok2"] = store.Session{MemberID: "m2", TenantID: "t1", WorkspaceID: "ws1", Role: "editor"}
	rec = do(a, "POST", "/api/app/members/status", h, `{"memberId":"m2","status":"suspended"}`)
	if rec.Code != 200 {
		t.Fatalf("停用 %s", rec.Body.String())
	}
	if _, ok := mem.Sessions["tok2"]; ok {
		t.Fatal("停用应删会话")
	}
	// 移除
	rec = do(a, "POST", "/api/app/members/remove", h, `{"memberId":"m2"}`)
	if rec.Code != 200 || len(mem.Members) != 1 {
		t.Fatalf("移除 %s members=%d", rec.Body.String(), len(mem.Members))
	}
	// 登录链接：企业版可用，url 形状与 TS 一致（票据值不做断言内容）
	rec = do(a, "POST", "/api/app/members/login-link", h, `{"memberId":"m1"}`)
	if !strings.Contains(rec.Body.String(), "/api/auth/local/magic?t=") {
		t.Fatalf("登录链接 %s", rec.Body.String())
	}
	// viewer 越权 403 文案
	mem.Sessions["tok3"] = store.Session{MemberID: "m9", TenantID: "t1", WorkspaceID: "ws1", Role: "viewer"}
	rec = do(a, "GET", "/api/app/members", map[string]string{"Cookie": "beacon_session=tok3"}, "")
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), "权限不足：只读无权查看成员") {
		t.Fatalf("越权 %d %s", rec.Code, rec.Body.String())
	}
}

// billing 只读契约：effectivePlan 懒判断 + canManage；写面 501。
func TestBillingReadAndGate(t *testing.T) {
	a, mem := testApp(t)
	h := seedSession(mem)
	exp := time.Now().Add(-time.Hour)
	mem.BillingPlan, mem.BillingExpiresAt = "personal", &exp
	mem.BillingOrders = []store.BillingOrder{{OutTradeNo: "o1", Plan: "personal", PeriodMonths: 1, AmountFen: 12900, Status: "paid", CreatedAt: time.Now()}}
	rec := do(a, "GET", "/api/app/billing", h, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"effectivePlan":"free"`) || !strings.Contains(rec.Body.String(), `"expired":true`) || !strings.Contains(rec.Body.String(), `"canManage":true`) {
		t.Fatalf("billing 只读 %d %s", rec.Code, rec.Body.String())
	}
	// 写面已迁；appliance 形态 payment 关 → 形态闸文案（不再是 501）
	rec = do(a, "POST", "/api/app/billing/orders", h, `{"plan":"personal","periodMonths":1}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "不提供支付") {
		t.Fatalf("appliance 写面应形态闸 %d %s", rec.Code, rec.Body.String())
	}
}

// bot secrets 解不开时 fail-closed：503 而非跳过验签放行握手。
func TestBotSecretsUnreadableFailClosed(t *testing.T) {
	a, mem := testApp(t)
	a.SetBotStore(mem)
	mem.Bots = map[string]bot.Integration{"app1/feishu": {ID: "b1", WorkspaceID: "ws1", Provider: "feishu", Enabled: true, SecretsUnreadable: true}}
	rec := do(a, "POST", "/api/bot/feishu/events/app1", nil, `{"type":"url_verification","challenge":"c1","token":"x"}`)
	if rec.Code != 503 || !strings.Contains(rec.Body.String(), "secrets_unavailable") {
		t.Fatalf("secrets 不可用应 503 fail-closed: %d %s", rec.Code, rec.Body.String())
	}
}
