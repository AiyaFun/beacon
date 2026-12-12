package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/secrets"
	"iyunci.cn/beacon/internal/store"
)

func cookieOf(rec interface{ Header() http.Header }, name string) string {
	for _, c := range rec.Header().Values("Set-Cookie") {
		if strings.HasPrefix(c, name+"=") {
			v := strings.TrimPrefix(c, name+"=")
			if i := strings.Index(v, ";"); i >= 0 {
				v = v[:i]
			}
			return v
		}
	}
	return ""
}

func seedAuthMember(mem *store.Memory) {
	mem.Members = []store.MemberRecord{{ID: "m1", TenantID: "t1", Name: "甲", Role: "owner", Status: "active"}}
	mem.Workspaces["ws1"] = store.Workspace{ID: "ws1", TenantID: "t1", Name: "测试工作区"}
}

func TestLocalMagicSynthetic(t *testing.T) {
	a, mem := testApp(t)
	seedAuthMember(mem)
	ticket := strings.Repeat("ab", 24) // 48 位 hex 合成票据
	if err := mem.CreateLoginTicket(context.Background(), "m1", ticket, time.Now().Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	rec := do(a, "GET", "/api/auth/local/magic?t="+ticket, nil, "")
	if rec.Code != 302 || rec.Header().Get("Location") != "/" {
		t.Fatalf("magic 落地: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	tok := cookieOf(rec, "beacon_session")
	if tok == "" || len(tok) < 40 {
		t.Fatalf("应签发会话 cookie，得 %q", tok)
	}
	// 一次性：重放同票据不得再签发
	rec = do(a, "GET", "/api/auth/local/magic?t="+ticket, nil, "")
	if !strings.Contains(rec.Header().Get("Location"), "/login?err=") {
		t.Fatalf("票据重放必须拒绝: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	// 形状不符
	rec = do(a, "GET", "/api/auth/local/magic?t=xyz", nil, "")
	if !strings.Contains(rec.Header().Get("Location"), "/login?err=") {
		t.Fatal("奇形票据必须拒绝")
	}
}

func TestFeishuOAuthSynthetic(t *testing.T) {
	a, mem := testApp(t)
	seedAuthMember(mem)
	enc, err := secrets.Encrypt(`{"appSecret":"fake-secret"}`, "", false)
	if err != nil {
		t.Fatal(err)
	}
	inbound := "cli_fake"
	mem.BotIntegrations = []store.BotRec{{ID: "b1", WorkspaceID: "ws1", Provider: "feishu", Label: "飞书", Enabled: true, InboundKey: &inbound, SecretsEnc: enc}}
	ident := "feishu:open_fake"
	mem.Members[0].OaIdentity = &ident
	feishuCodeExchange = func(context.Context, string, string, string) (string, string, error) {
		return "open_fake", "甲", nil
	}
	defer func() { feishuCodeExchange = nil }()

	rec := do(a, "GET", "/api/auth/oa/feishu/redirect", nil, "")
	if rec.Code != 302 || !strings.Contains(rec.Header().Get("Location"), "open.feishu.cn") {
		t.Fatalf("redirect: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	state := cookieOf(rec, "beacon_oa_state")
	if len(state) != 32 {
		t.Fatalf("state 应为 16 字节 hex，得 %q", state)
	}
	// state 不符 → CSRF 拒绝
	rec = do(a, "GET", "/api/auth/oa/feishu/callback?code=c1&state=deadbeef", map[string]string{"Cookie": "beacon_oa_state=" + state}, "")
	if !strings.Contains(rec.Header().Get("Location"), "/login?err=") {
		t.Fatal("state 不符必须拒绝")
	}
	// 正常回跳（假 provider）→ 签发会话
	rec = do(a, "GET", "/api/auth/oa/feishu/callback?code=c1&state="+state, map[string]string{"Cookie": "beacon_oa_state=" + state}, "")
	if rec.Code != 302 || cookieOf(rec, "beacon_session") == "" {
		t.Fatalf("callback 签发: %d loc=%s", rec.Code, rec.Header().Get("Location"))
	}
}

func TestFeishuInviteJoinSynthetic(t *testing.T) {
	a, mem := testApp(t)
	seedAuthMember(mem)
	mem.Members = nil
	enc, _ := secrets.Encrypt(`{"appSecret":"fake-secret"}`, "", false)
	inbound := "cli_fake"
	mem.BotIntegrations = []store.BotRec{{ID: "b1", WorkspaceID: "ws1", Provider: "feishu", Enabled: true, InboundKey: &inbound, SecretsEnc: enc}}
	mem.Invites = []store.InviteRecord{{ID: "iv1", TenantID: "t1", Role: "editor", Token: "inv_fake_token", Status: "pending", ExpiresAt: time.Now().Add(time.Hour)}}
	feishuCodeExchange = func(context.Context, string, string, string) (string, string, error) {
		return "open_new", "新同事", nil
	}
	defer func() { feishuCodeExchange = nil }()
	rec := do(a, "GET", "/api/auth/oa/feishu/redirect?invite=inv_fake_token", nil, "")
	state := cookieOf(rec, "beacon_oa_state")
	if !strings.Contains(state, ".inv_fake_token") {
		t.Fatalf("state 应带邀请码后缀: %q", state)
	}
	rec = do(a, "GET", "/api/auth/oa/feishu/callback?code=c1&state="+state, map[string]string{"Cookie": "beacon_oa_state=" + state}, "")
	if cookieOf(rec, "beacon_session") == "" {
		t.Fatalf("邀请加入后应签发: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if len(mem.Members) != 1 || mem.Invites[0].Status != "accepted" {
		t.Fatalf("入会落库: members=%v invites=%v", mem.Members, mem.Invites)
	}
}

func TestWechatOAuthSynthetic(t *testing.T) {
	a, mem := testApp(t)
	seedAuthMember(mem)
	open := "wx_open_fake"
	mem.Members[0].WechatOpenID = &open
	t.Setenv("BEACON_WECHAT_APPID", "wxfake")
	t.Setenv("BEACON_WECHAT_SECRET", "fake")
	wechatExchange = func(context.Context, string, string, string) (string, string, error) {
		return "wx_open_fake", "甲", nil
	}
	defer func() { wechatExchange = nil }()
	rec := do(a, "GET", "/api/auth/wechat/redirect", nil, "")
	if rec.Code != 302 || !strings.Contains(rec.Header().Get("Location"), "open.weixin.qq.com") {
		t.Fatalf("wx redirect: %d", rec.Code)
	}
	state := cookieOf(rec, "beacon_wx_state")
	rec = do(a, "GET", "/api/auth/wechat/callback?code=c1&state="+state, map[string]string{"Cookie": "beacon_wx_state=" + state}, "")
	if rec.Code != 302 || cookieOf(rec, "beacon_session") == "" {
		t.Fatalf("wx callback: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	// 未注册 openid → 自动建号→入会→签发全链（轮23-1①）：落 /onboarding、种齐租户/工作区/成员/起始账号
	before := len(mem.Members)
	wechatExchange = func(context.Context, string, string, string) (string, string, error) {
		return "wx_unknown", "新朋友", nil
	}
	rec = do(a, "GET", "/api/auth/wechat/redirect", nil, "")
	state = cookieOf(rec, "beacon_wx_state")
	rec = do(a, "GET", "/api/auth/wechat/callback?code=c1&state="+state, map[string]string{"Cookie": "beacon_wx_state=" + state}, "")
	if rec.Code != 302 || cookieOf(rec, "beacon_session") == "" || !strings.Contains(rec.Header().Get("Location"), "/onboarding") {
		t.Fatalf("微信自动建号签发: %d loc=%s", rec.Code, rec.Header().Get("Location"))
	}
	if len(mem.Members) != before+1 {
		t.Fatalf("建号应新增 1 成员: before=%d now=%d", before, len(mem.Members))
	}
	nm := mem.Members[len(mem.Members)-1]
	if nm.Name != "新朋友" || nm.Role != "owner" || nm.WechatOpenID == nil || *nm.WechatOpenID != "wx_unknown" {
		t.Fatalf("新成员口径: %+v", nm)
	}
	foundWS := false
	for _, w := range mem.Workspaces {
		if w.TenantID == nm.TenantID && w.Name == "主工作区" {
			foundWS = true
			if accs := mem.Accounts[w.ID]; len(accs) != 1 || accs[0].Name != "我的账号" || accs[0].Platform != "multi" {
				t.Fatalf("起始账号: %v", accs)
			}
		}
	}
	if !foundWS {
		t.Fatal("主工作区未建")
	}
	if seed, ok := mem.TenantPlanSeed[nm.TenantID]; !ok || seed.Plan != "trial" || seed.ExpiresAt == nil {
		t.Fatalf("trial 租户: %+v ok=%v", seed, ok)
	}
	// 二次登录走已有成员：不再建号、回首页
	wechatExchange = func(context.Context, string, string, string) (string, string, error) {
		return "wx_unknown", "新朋友", nil
	}
	rec = do(a, "GET", "/api/auth/wechat/redirect", nil, "")
	state = cookieOf(rec, "beacon_wx_state")
	rec = do(a, "GET", "/api/auth/wechat/callback?code=c1&state="+state, map[string]string{"Cookie": "beacon_wx_state=" + state}, "")
	if len(mem.Members) != before+1 || strings.Contains(rec.Header().Get("Location"), "/onboarding") {
		t.Fatalf("二次登录不应重复建号: members=%d loc=%s", len(mem.Members), rec.Header().Get("Location"))
	}
}

func TestSessionSlidingRenewalMem(t *testing.T) {
	_, mem := testApp(t)
	seedAuthMember(mem)
	tok, err := mem.CreateAuthSession(context.Background(), "m1", "ua", store.SessionTTL)
	if err != nil {
		t.Fatal(err)
	}
	// 把过期时间拨到剩余不足一半，应在解析时续满
	mem.SessionExpiry[tok] = time.Now().Add(24 * time.Hour)
	s, err := mem.ResolveSession(context.Background(), tok, "")
	if err != nil || s == nil {
		t.Fatalf("resolve: %v %+v", err, s)
	}
	if time.Until(mem.SessionExpiry[tok]) < 80*24*time.Hour {
		t.Fatal("滑动续期未延长")
	}
}

// 轮23-1③：微信建号带 ref → referral 落账；无 ref 时不落账、计划不变。
func TestWechatReferralAttributionSynthetic(t *testing.T) {
	a, mem := testApp(t)
	seedAuthMember(mem)
	t.Setenv("BEACON_WECHAT_APPID", "wxfake")
	t.Setenv("BEACON_WECHAT_SECRET", "fake")
	exp := time.Now().Add(10 * 24 * time.Hour)
	mem.TenantPlanSeed = map[string]struct {
		Plan      string
		ExpiresAt *time.Time
	}{"t1": {Plan: "trial", ExpiresAt: &exp}}
	mem.ReferralCodes = map[string]string{"t1": "ABCD2345"}
	wechatExchange = func(context.Context, string, string, string) (string, string, error) {
		return "wx_ref_new", "被邀者", nil
	}
	defer func() { wechatExchange = nil }()
	rec := do(a, "GET", "/api/auth/wechat/redirect?ref=abcd2345", nil, "")
	state := cookieOf(rec, "beacon_wx_state")
	ref := cookieOf(rec, "beacon_wx_ref")
	if ref != "ABCD2345" {
		t.Fatalf("ref cookie 归一: %q", ref)
	}
	cookie := "beacon_wx_state=" + state + "; beacon_wx_ref=" + ref
	rec = do(a, "GET", "/api/auth/wechat/callback?code=c1&state="+state, map[string]string{"Cookie": cookie}, "")
	if rec.Code != 302 || cookieOf(rec, "beacon_session") == "" {
		t.Fatalf("带 ref 建号签发: %d", rec.Code)
	}
	nm := mem.Members[len(mem.Members)-1]
	if mem.ReferredBy[nm.TenantID] != "t1" || len(mem.ReferralGrants) != 1 {
		t.Fatalf("归因落账: referredBy=%v grants=%v", mem.ReferredBy, mem.ReferralGrants)
	}
	if got := mem.TenantPlanSeed["t1"].ExpiresAt; got == nil || got.Sub(exp) < 7*24*time.Hour-time.Minute {
		t.Fatalf("邀请方应 +7 天: %v", got)
	}
}
