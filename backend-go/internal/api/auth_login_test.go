package api

import (
	"net/http"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

func TestAuthPhoneOTPAndReferralFlow(t *testing.T) {
	a, mem := testApp(t)
	if mem.ReferralCodes == nil {
		mem.ReferralCodes = map[string]string{}
	}
	mem.ReferralCodes["t1"] = "ABCDEFGH"

	// 1. /api/app/auth/info 带 ref 会种 beacon_ref cookie
	r := do(a, "GET", "/api/app/auth/info?ref=ABCDEFGH", nil, "")
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"referralCode":"ABCDEFGH"`) {
		t.Fatalf("auth info: %d %s", r.Code, r.Body.String())
	}

	// 2. request-code 格式校验 + 正常发送（开发环境无网关回 devHint=000000）
	r = do(a, "POST", "/api/app/auth/request-code", nil, `{"phone":"123"}`)
	if !strings.Contains(r.Body.String(), "11 位手机号") {
		t.Fatalf("bad phone: %s", r.Body.String())
	}
	r = do(a, "POST", "/api/app/auth/request-code", nil, `{"phone":"13912345678"}`)
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"devHint":"000000"`) {
		t.Fatalf("request code: %d %s", r.Code, r.Body.String())
	}
	// 60s 内重复发送被拦
	r = do(a, "POST", "/api/app/auth/request-code", nil, `{"phone":"13912345678"}`)
	if !strings.Contains(r.Body.String(), "60秒间隔") {
		t.Fatalf("expected 60s throttle: %s", r.Body.String())
	}

	// 3. verify-code：错码扣次数 -> 未勾选协议被拦 -> 正确验证码自动建号 + 归因邀请码 + 签发会话
	r = do(a, "POST", "/api/app/auth/verify-code", nil, `{"phone":"13912345678","code":"999999","agreedToTerms":true}`)
	if !strings.Contains(r.Body.String(), "还剩 4 次机会") {
		t.Fatalf("wrong code: %s", r.Body.String())
	}
	r = do(a, "POST", "/api/app/auth/verify-code", nil, `{"phone":"13912345678","code":"000000","agreedToTerms":false}`)
	if !strings.Contains(r.Body.String(), "服务协议") {
		t.Fatalf("consent required: %s", r.Body.String())
	}
	// 重新发一枚给真正注册用
	mem.Codes = nil
	_ = do(a, "POST", "/api/app/auth/request-code", nil, `{"phone":"13912345678"}`)
	r = do(a, "POST", "/api/app/auth/verify-code", nil, `{"phone":"13912345678","code":"000000","agreedToTerms":true,"referralCode":"ABCDEFGH"}`)
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"isNewUser":true`) || !strings.Contains(r.Body.String(), `"/onboarding"`) {
		t.Fatalf("verify new user: %d %s", r.Code, r.Body.String())
	}
	if len(mem.ReferralGrants) != 1 {
		t.Fatalf("referral grant not applied: %+v", mem.ReferralGrants)
	}
}

func TestAuthGuestPasswordSetupAndLogout(t *testing.T) {
	a, mem := testApp(t)

	// 1. 首启向导：未初始化 -> 完成初始化并自动登录 -> 再调报已初始化
	r := do(a, "GET", "/api/app/setup/status", nil, "")
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"initialized":false`) {
		t.Fatalf("setup status: %s", r.Body.String())
	}
	r = do(a, "POST", "/api/app/setup/complete", nil, `{"adminName":"系统管理员","password":"password123","confirmPassword":"password123","orgName":"私有化团队"}`)
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"ok":true`) {
		t.Fatalf("setup complete: %d %s", r.Code, r.Body.String())
	}
	r = do(a, "POST", "/api/app/setup/complete", nil, `{"adminName":"系统管理员","password":"password123","confirmPassword":"password123"}`)
	if !strings.Contains(r.Body.String(), "已完成初始化") {
		t.Fatalf("setup repeat: %s", r.Body.String())
	}

	// 2. 密码登录：错密被拒 -> 正确密码签发 beacon_session
	r = do(a, "POST", "/api/app/auth/password", nil, `{"name":"系统管理员","password":"wrongpassword"}`)
	if !strings.Contains(r.Body.String(), "用户名或密码错误") {
		t.Fatalf("wrong pwd: %s", r.Body.String())
	}
	r = do(a, "POST", "/api/app/auth/password", nil, `{"name":"系统管理员","password":"password123","next":"/settings"}`)
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"/settings"`) {
		t.Fatalf("pwd login ok: %d %s", r.Code, r.Body.String())
	}

	// 3. 访客体验登录 + 退出销毁会话
	r = do(a, "POST", "/api/app/auth/guest", nil, `{}`)
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"/topics"`) {
		t.Fatalf("guest login: %d %s", r.Code, r.Body.String())
	}
	var sessTok string
	for _, c := range r.Result().Cookies() {
		if c.Name == authCookieName {
			sessTok = c.Value
		}
	}
	if sessTok == "" {
		t.Fatal("missing session cookie")
	}
	r = do(a, "POST", "/api/app/auth/demo-exit", map[string]string{"Cookie": "beacon_session=" + sessTok}, `{}`)
	if r.Code != 200 {
		t.Fatalf("demo exit: %d", r.Code)
	}
	if _, exists := mem.Sessions[sessTok]; exists {
		t.Fatal("session should be destroyed after logout")
	}
}

func TestAccountsLifecycleAndMerge(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")

	// 1. 创建第二个账号
	r := do(a, "POST", "/api/app/accounts/create", h, `{"name":"小红书副号","platform":"xiaohongshu","handle":"@sub"}`)
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"ok":true`) {
		t.Fatalf("create account: %d %s", r.Code, r.Body.String())
	}
	accs := mem.Accounts["ws1"]
	if len(accs) != 2 {
		t.Fatalf("expected 2 accounts, got %d", len(accs))
	}
	subID := accs[1].ID

	// 2. 切换、更新、归档、恢复、清单、删除
	r = do(a, "POST", "/api/app/accounts/switch", h, `{"accountId":"`+subID+`"}`)
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"ok":true`) {
		t.Fatalf("switch: %s", r.Body.String())
	}
	r = do(a, "POST", "/api/app/accounts/update", h, `{"accountId":"`+subID+`","name":"小红书矩阵号","platform":"multi","handle":"@matrix"}`)
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"ok":true`) {
		t.Fatalf("update: %s", r.Body.String())
	}
	// 未归档直接删应拦住
	r = do(a, "POST", "/api/app/accounts/delete", h, `{"accountId":"`+subID+`","confirmName":"小红书矩阵号"}`)
	if !strings.Contains(r.Body.String(), "只有已归档的账号能删除") {
		t.Fatalf("delete active should fail: %s", r.Body.String())
	}
	r = do(a, "POST", "/api/app/accounts/archive", h, `{"accountId":"`+subID+`"}`)
	if !strings.Contains(r.Body.String(), `"ok":true`) {
		t.Fatalf("archive: %s", r.Body.String())
	}
	r = do(a, "POST", "/api/app/accounts/restore", h, `{"accountId":"`+subID+`"}`)
	if !strings.Contains(r.Body.String(), `"ok":true`) {
		t.Fatalf("restore: %s", r.Body.String())
	}
	r = do(a, "POST", "/api/app/accounts/inventory", h, `{"accountId":"`+subID+`"}`)
	if !strings.Contains(r.Body.String(), `"rows"`) {
		t.Fatalf("inventory: %s", r.Body.String())
	}
	// 合并 acc1 -> subID（target 为 multi 兼容任意平台）
	mem.Drafts = append(mem.Drafts, store.DraftRec{ID: "d-merge", AccountID: "acc1", Title: "待搬草稿"})
	r = do(a, "POST", "/api/app/accounts/merge", h, `{"sourceId":"acc1","targetId":"`+subID+`"}`)
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"ok":true`) || mem.Drafts[0].AccountID != subID {
		t.Fatalf("merge: %d %s", r.Code, r.Body.String())
	}
}

func TestFormalRoutesAndSEOTextEndpoints(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")

	// 1. /llms.txt 返 markdown 且记录 AI 爬虫命中
	r := do(a, "GET", "/llms.txt", map[string]string{"User-Agent": "Mozilla/5.0 (compatible; GPTBot/1.2)"}, "")
	if r.Code != 200 || !strings.Contains(r.Body.String(), "烽火台 Beacon") || len(mem.CrawlerHitsSeed) != 1 {
		t.Fatalf("llms.txt: %d hits=%d", r.Code, len(mem.CrawlerHitsSeed))
	}

	// 2. /indexnow-key.txt 未配返 404，配了返 200
	r = do(a, "GET", "/indexnow-key.txt", nil, "")
	if r.Code != 404 {
		t.Fatalf("indexnow unconfigured want 404 got %d", r.Code)
	}
	t.Setenv("BEACON_INDEXNOW_KEY", "beacon-indexnow-key-12345")
	r = do(a, "GET", "/indexnow-key.txt", nil, "")
	if r.Code != 200 || r.Body.String() != "beacon-indexnow-key-12345" {
		t.Fatalf("indexnow configured: %d %s", r.Code, r.Body.String())
	}

	// 3. 旧路径 307 重定向
	for path, want := range map[string]string{
		"/inspiration": "/topics?view=inspiration",
		"/advisor":     "/topics?view=advisor",
		"/genes":       "/data?view=genes",
	} {
		r = do(a, "GET", path, nil, "")
		if r.Code != http.StatusTemporaryRedirect || r.Header().Get("Location") != want {
			t.Fatalf("%s -> %d %s", path, r.Code, r.Header().Get("Location"))
		}
	}

	// 4. 正式受保护路由：未登录 307 -> /login?next=...，已登录 200 渲染 SPA
	r = do(a, "GET", "/settings?tab=keys", nil, "")
	if r.Code != http.StatusTemporaryRedirect || !strings.HasPrefix(r.Header().Get("Location"), "/login?next=") {
		t.Fatalf("unauth /settings: %d %s", r.Code, r.Header().Get("Location"))
	}
	r = do(a, "GET", "/settings", h, "")
	if r.Code != 200 || !strings.Contains(r.Body.String(), "<!doctype html>") {
		t.Fatalf("authed /settings: %d", r.Code)
	}
	r = do(a, "GET", "/login", nil, "")
	if r.Code != 200 || !strings.Contains(r.Body.String(), "登录烽火台") {
		t.Fatalf("/login page: %d", r.Code)
	}
}
