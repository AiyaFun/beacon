package api

// 纯 Go 登录/注册/退出/首启向导/多账号管理/SEO 文本路由与正式页面鉴权包装：
// 对位 app/login/actions.ts、lib/auth.ts、app/setup/actions.ts、lib/setup/state.ts、
// app/(app)/actions.ts、lib/account/merge.ts、app/llms.txt/route.ts、
// app/indexnow-key.txt/route.ts、middleware.ts。

import (
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/secrets"
	"iyunci.cn/beacon/internal/sms"
	"iyunci.cn/beacon/internal/store"
)

//go:embed spa_login.html
var spaLoginHTML string

const (
	accountCookieName = "beacon_account"
	refCookieName     = "beacon_ref"
	devStaticCode     = "000000"
	dummyScryptHash   = "scrypt:16384:8:1:AAAAAAAAAAAAAAAAAAAAAA==:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
)

var (
	indexNowKeyRe = regexp.MustCompile(`^[a-zA-Z0-9-]{8,128}$`)
	codeRe        = regexp.MustCompile(`^\d{6}$`)
)

func isPrivateMode() bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv("BEACON_PRIVATE_MODE")))
	return v == "1" || v == "true"
}

func setupTokenValue() string {
	return strings.TrimSpace(os.Getenv("BEACON_SETUP_TOKEN"))
}

func setupTokenRequired() bool {
	return isPrivateMode() && len(setupTokenValue()) >= 8
}

func verifySetupToken(input string) bool {
	expected := setupTokenValue()
	if len(expected) < 8 {
		return true
	}
	got := strings.TrimSpace(input)
	if len(got) != len(expected) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(expected)) == 1
}

func (a *App) authLoginStore(w http.ResponseWriter) (store.AuthLoginStore, bool) {
	s, ok := a.Store.(store.AuthLoginStore)
	if !ok {
		notMigrated(w, "auth login store")
		return nil, false
	}
	return s, true
}

func (a *App) clearCookie(w http.ResponseWriter, name string, httpOnly bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		HttpOnly: httpOnly,
		SameSite: http.SameSiteLaxMode,
		Secure:   a.authSecure(),
		Path:     "/",
		MaxAge:   -1,
	})
}

func (a *App) setAccountCookie(w http.ResponseWriter, accountID string) {
	http.SetCookie(w, &http.Cookie{
		Name:     accountCookieName,
		Value:    accountID,
		HttpOnly: false,
		SameSite: http.SameSiteLaxMode,
		Secure:   a.authSecure(),
		Path:     "/",
		MaxAge:   int((365 * 24 * time.Hour).Seconds()),
	})
}

func (a *App) spaLogin(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	serveSPA(w, r, spaLoginHTML)
}

// pageSPA 包装正式页面路由（/<page>）：受保护页未登录时 307 跳 /login?next=<path>，已登录则滑动续期 cookie 并渲染 SPA。
func (a *App) pageSPA(h httpx.Handler) httpx.Handler {
	return func(w http.ResponseWriter, r *http.Request, params map[string]string) {
		s, ok := a.requireSessionQuiet(r)
		if !ok || s == nil {
			next := r.URL.Path
			if r.URL.RawQuery != "" {
				next += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, "/login?next="+url.QueryEscape(next), http.StatusTemporaryRedirect)
			return
		}
		if s.TenantID != store.DemoTenantID {
			if c, err := r.Cookie(authCookieName); err == nil && c.Value != "" {
				a.setSessionCookie(w, c.Value)
			}
		}
		h(w, r, params)
	}
}

// ── GET /api/app/auth/info ──

func (a *App) authInfo(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	als, ok := a.authLoginStore(w)
	if !ok {
		return
	}
	initDone, _ := als.IsSetupInitialized(r.Context())
	var inviteOut any
	if invTok := strings.TrimSpace(r.URL.Query().Get("invite")); invTok != "" {
		if inv, _ := als.ResolveInvite(r.Context(), invTok); inv != nil {
			inviteOut = map[string]any{
				"tenantName": inv.TenantName,
				"role":       inv.Role,
				"phone":      inv.Phone,
				"token":      inv.Token,
			}
		}
	}
	ref := store.NormalizeReferralCode(r.URL.Query().Get("ref"))
	if ref != "" {
		a.setShortCookie(w, refCookieName, ref, 7*86400)
	} else if c, err := r.Cookie(refCookieName); err == nil {
		ref = store.NormalizeReferralCode(c.Value)
	}
	feishuOK := false
	if ais, ok2 := a.Store.(store.AuthIssueStore); ok2 {
		_, _, feishuOK, _ = ais.FeishuIntegration(r.Context())
	}
	wechatOK := os.Getenv("WECHAT_OPEN_APP_ID") != "" && os.Getenv("WECHAT_OPEN_APP_SECRET") != ""
	httpx.JSON(w, 200, map[string]any{
		"ok":                true,
		"isPrivateMode":     isPrivateMode(),
		"setupInitialized":  initDone,
		"wechatOpenEnabled": wechatOK,
		"feishuEnabled":     feishuOK,
		"legalVersion":      legalVersion,
		"invite":            inviteOut,
		"referralCode":      ref,
	})
}

// ── POST /api/app/auth/request-code ──

func (a *App) authRequestCode(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	var body struct {
		Phone string `json:"phone"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	phone := strings.TrimSpace(body.Phone)
	if !phoneRe.MatchString(phone) {
		setFail(w, "请输入正确的 11 位手机号")
		return
	}
	if !authRateOK("sms-ip:"+clientIP(r), 20, time.Hour) {
		setFail(w, "请求过于频繁，请稍后再试")
		return
	}
	als, ok := a.authLoginStore(w)
	if !ok {
		return
	}
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	if recent, _ := als.RecentCodeExists(r.Context(), phone, time.Now().Add(-60*time.Second)); recent {
		setFail(w, "请稍后再获取验证码（60秒间隔）")
		return
	}
	sender := smsSenderOverride
	if sender == nil {
		cfg, _ := sms.FromEnv()
		if cfg != nil {
			sender = cfg
		}
	}
	n, _ := rand.Int(rand.Reader, big.NewInt(900000))
	code := fmt.Sprintf("%06d", 100000+int(n.Int64()))
	if sender == nil && !a.Cfg.IsProd() {
		code = devStaticCode
	}
	if err := ss.CreateCode(r.Context(), phone, code, "login", time.Now().Add(5*time.Minute)); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if ms, ok2 := a.Store.(store.MiscRoutes); ok2 {
		_ = ms.FunnelInsert(r.Context(), "code_sent", "/login", "", "", time.Now().In(beijingLoc).Format("2006-01-02"))
	}
	if sender == nil {
		if a.Cfg.IsProd() {
			httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_migrated", "error": "短信网关未配置：需 BEACON_SMS_PROVIDER=aliyun|tencent|webhook 及对应密钥"})
			return
		}
		httpx.JSON(w, 200, map[string]any{"ok": true, "devHint": code})
		return
	}
	if err := sender.SendCode(r.Context(), phone, code); err != nil {
		setFail(w, err.Error())
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

// ── POST /api/app/auth/verify-code ──

func (a *App) authVerifyCode(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	var body struct {
		Phone         string `json:"phone"`
		Code          string `json:"code"`
		InviteToken   string `json:"inviteToken"`
		ReferralCode  string `json:"referralCode"`
		AgreedToTerms bool   `json:"agreedToTerms"`
		Next          string `json:"next"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	phone := strings.TrimSpace(body.Phone)
	code := strings.TrimSpace(body.Code)
	if !phoneRe.MatchString(phone) {
		setFail(w, "手机号格式不正确")
		return
	}
	if !codeRe.MatchString(code) {
		setFail(w, "请输入 6 位数字验证码")
		return
	}
	if !authRateOK("verify:"+clientIP(r)+":"+phone, 10, 10*time.Minute) {
		setFail(w, "尝试过于频繁，请 10 分钟后再试")
		return
	}
	als, ok := a.authLoginStore(w)
	if !ok {
		return
	}
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	ais, ok := a.authStore(w)
	if !ok {
		return
	}
	latest, _ := ss.LatestCode(r.Context(), phone)
	if latest == nil {
		setFail(w, "请先获取验证码或验证码已过期")
		return
	}
	if claimed, _ := ss.ClaimCodeAttempt(r.Context(), latest.ID, 5); !claimed {
		setFail(w, "验证失败次数过多，请重新获取验证码")
		return
	}
	if len(code) != len(latest.Code) || subtle.ConstantTimeCompare([]byte(code), []byte(latest.Code)) != 1 {
		left := 5 - (latest.Attempts + 1)
		if left > 0 {
			setFail(w, fmt.Sprintf("验证码错误（还剩 %d 次机会）", left))
		} else {
			setFail(w, "验证失败次数过多，请重新获取验证码")
		}
		return
	}
	if consumed, _ := ss.ConsumeCode(r.Context(), latest.ID); !consumed {
		setFail(w, "验证码已失效，请重新获取")
		return
	}

	var invite *store.InvitePreview
	if strings.TrimSpace(body.InviteToken) != "" {
		invite, _ = als.ResolveInvite(r.Context(), body.InviteToken)
		if invite == nil {
			setFail(w, "邀请链接无效或已过期")
			return
		}
		if invite.Phone != nil && *invite.Phone != "" && *invite.Phone != phone {
			setFail(w, "该邀请仅限手机号 "+*invite.Phone+" 使用")
			return
		}
	}

	member, _ := als.MemberByPhoneFull(r.Context(), phone)
	isNewUser := false
	needsConsent := member == nil || invite != nil
	if needsConsent && !body.AgreedToTerms {
		setFail(w, "请先阅读并勾选同意《用户服务协议》与《隐私政策》")
		return
	}

	if member != nil {
		if member.Status == "suspended" {
			setFail(w, "你的成员账号已被工作区管理员停用")
			return
		}
		if susp, reason, _ := als.TenantSuspendedReason(r.Context(), member.TenantID); susp {
			msg := "该工作区已被暂停使用"
			if reason != "" {
				msg += "：" + reason
			}
			setFail(w, msg)
			return
		}
		if invite != nil && invite.TenantID != member.TenantID {
			setFail(w, fmt.Sprintf("该手机号已归属其他工作室，无法直接加入「%s」", invite.TenantName))
			return
		}
		if invite != nil && invite.TenantID == member.TenantID {
			_ = als.AcceptTargetedInvite(r.Context(), invite.ID, member.MemberID, legalVersion)
		} else if body.AgreedToTerms {
			_ = als.RecordMemberConsent(r.Context(), member.MemberID, legalVersion)
		}
	} else if invite != nil {
		if susp, reason, _ := als.TenantSuspendedReason(r.Context(), invite.TenantID); susp {
			msg := fmt.Sprintf("「%s」已被暂停使用", invite.TenantName)
			if reason != "" {
				msg += "：" + reason
			}
			setFail(w, msg)
			return
		}
		joined, err := als.JoinPhoneByInvite(r.Context(), invite.ID, invite.TenantID, invite.Role, phone, legalVersion)
		if err != nil || joined == nil {
			setFail(w, "邀请已被使用或已失效，请让管理员重新生成")
			return
		}
		member = joined
		if ms, ok2 := a.Store.(store.MiscRoutes); ok2 {
			_ = ms.FunnelInsert(r.Context(), "invite_accept", "/login", invite.Role, "", time.Now().In(beijingLoc).Format("2006-01-02"))
		}
	} else {
		created, err := als.ProvisionPhoneUser(r.Context(), phone, legalVersion)
		if err != nil || created == nil {
			httpx.JSON(w, 500, map[string]any{"ok": false, "error": "创建账号失败"})
			return
		}
		member = created
		isNewUser = true
		if ms, ok2 := a.Store.(store.MiscRoutes); ok2 {
			_ = ms.FunnelInsert(r.Context(), "register_ok", "/login", "", "", time.Now().In(beijingLoc).Format("2006-01-02"))
		}
		ref := strings.TrimSpace(body.ReferralCode)
		if ref == "" {
			if c, err := r.Cookie(refCookieName); err == nil {
				ref = c.Value
			}
		}
		if ref != "" {
			if rs, ok2 := a.Store.(store.ReferralStore); ok2 {
				_, _ = rs.ApplyReferral(r.Context(), member.TenantID, ref, time.Now())
			}
		}
	}

	tok, err := ais.CreateAuthSession(r.Context(), member.MemberID, r.UserAgent(), store.SessionTTL)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	a.setSessionCookie(w, tok)
	a.clearCookie(w, accountCookieName, false)
	a.clearCookie(w, refCookieName, true)
	dest := safeNextPath(body.Next)
	if dest == "" {
		if isNewUser {
			dest = "/onboarding"
		} else {
			dest = "/topics"
		}
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "isNewUser": isNewUser, "redirectTo": dest})
}

// ── POST /api/app/auth/guest ──

func (a *App) authGuest(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if !authRateOK("guest:"+clientIP(r), 30, 10*time.Minute) {
		setFail(w, "体验请求过于频繁，请稍后再试")
		return
	}
	als, ok := a.authLoginStore(w)
	if !ok {
		return
	}
	ais, ok := a.authStore(w)
	if !ok {
		return
	}
	if err := als.EnsureDemoTenant(r.Context()); err != nil {
		a.Log.Error("EnsureDemoTenant error", "err", err)
		setFail(w, "体验环境暂不可用，请稍后再试")
		return
	}
	tok, err := ais.CreateAuthSession(r.Context(), store.DemoMemberID, r.UserAgent(), 24*time.Hour)
	if err != nil {
		a.Log.Error("CreateAuthSession error", "err", err)
		setFail(w, "体验环境暂不可用，请稍后再试")
		return
	}
	if ms, ok2 := a.Store.(store.MiscRoutes); ok2 {
		_ = ms.FunnelInsert(r.Context(), "demo_click", "/login", "", "", time.Now().In(beijingLoc).Format("2006-01-02"))
	}
	a.setShortCookie(w, authCookieName, tok, 86400)
	a.setAccountCookie(w, store.DemoAccountID)
	httpx.JSON(w, 200, map[string]any{"ok": true, "redirectTo": "/topics"})
}

// ── POST /api/app/auth/password ──

func (a *App) authPassword(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	var body struct {
		Name     string `json:"name"`
		Password string `json:"password"`
		Next     string `json:"next"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	name := strings.TrimSpace(body.Name)
	if name == "" || body.Password == "" {
		setFail(w, "请填写用户名和密码")
		return
	}
	if !authRateOK("pwd-ip:"+clientIP(r), 20, 10*time.Minute) || !authRateOK("pwd-name:"+strings.ToLower(name), 8, 10*time.Minute) {
		setFail(w, "尝试过于频繁，请 10 分钟后再试")
		return
	}
	als, ok := a.authLoginStore(w)
	if !ok {
		return
	}
	ais, ok := a.authStore(w)
	if !ok {
		return
	}
	candidates, _ := als.MembersByNameWithPassword(r.Context(), name)
	if len(candidates) == 0 {
		dummy := dummyScryptHash
		_ = verifyPasswordGo(body.Password, &dummy)
		setFail(w, "用户名或密码错误")
		return
	}
	var matched *store.PasswordCandidate
	for i := range candidates {
		h := candidates[i].PasswordHash
		if verifyPasswordGo(body.Password, &h) {
			matched = &candidates[i]
			break
		}
	}
	if matched == nil {
		setFail(w, "用户名或密码错误")
		return
	}
	if matched.TenantStatus == "suspended" {
		msg := "该工作区已被暂停使用"
		if matched.SuspendedReason != nil && *matched.SuspendedReason != "" {
			msg += "：" + *matched.SuspendedReason
		}
		setFail(w, msg)
		return
	}
	tok, err := ais.CreateAuthSession(r.Context(), matched.MemberID, r.UserAgent(), store.SessionTTL)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	a.setSessionCookie(w, tok)
	a.clearCookie(w, accountCookieName, false)
	dest := safeNextPath(body.Next)
	if dest == "" {
		dest = "/topics"
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "redirectTo": dest})
}

// ── POST /api/app/auth/logout & /api/app/auth/demo-exit ──

func (a *App) authLogout(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if c, err := r.Cookie(authCookieName); err == nil && c.Value != "" {
		if ais, ok := a.Store.(store.AuthIssueStore); ok {
			_ = ais.DestroyAuthSession(r.Context(), c.Value)
		}
	}
	a.clearCookie(w, authCookieName, true)
	a.clearCookie(w, accountCookieName, false)
	a.clearCookie(w, "beacon_platform_token", false)
	httpx.JSON(w, 200, map[string]any{"ok": true, "redirectTo": "/login"})
}

// ── 首启向导 (/setup & /api/app/setup/*) ──

const spaSetupHTML = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8"/>
<meta name="viewport" content="width=device-width,initial-scale=1"/>
<title>首次启动向导 · 烽火台 Beacon</title>
<style>
  body{margin:0;font-family:-apple-system,BlinkMacSystemFont,"PingFang SC",sans-serif;background:#fafaf7;color:#141413;font-size:14px;display:flex;align-items:center;justify-content:center;min-height:100vh;padding:24px}
  .card{width:100%;max-width:480px;background:#fff;border:1px solid #e8e6dc;border-radius:14px;padding:28px}
  h1{font-size:20px;margin:0 0 6px}
  .sub{font-size:13px;color:#6f6e69;margin-bottom:16px}
  .field{margin-bottom:12px}
  .field label{display:block;font-size:12px;color:#6f6e69;margin-bottom:4px}
  input,select{width:100%;padding:9px 11px;border:1px solid #e8e6dc;border-radius:8px;font-size:14px;box-sizing:border-box}
  .btn{width:100%;padding:10px 14px;border-radius:8px;border:1px solid #141413;background:#141413;color:#fff;cursor:pointer;font-size:14px;font-weight:500;margin-top:8px}
  .err{background:#fef3f2;border:1px solid #fecdca;color:#b42318;border-radius:8px;padding:9px 12px;font-size:12px;margin-bottom:12px;display:none}
</style>
</head>
<body>
<div class="card">
  <h1>一体机 / 私有部署首次启动向导</h1>
  <div class="sub">创建本地管理员账号并初始化工作区</div>
  <div id="err" class="err"></div>
  <div class="field" id="tokWrap" style="display:none"><label>启动口令 (BEACON_SETUP_TOKEN)</label><input type="password" id="setupToken"/></div>
  <div class="field"><label>组织 / 团队名称</label><input type="text" id="orgName" value="我的工作室"/></div>
  <div class="field"><label>管理员登录名</label><input type="text" id="adminName" placeholder="admin"/></div>
  <div class="field"><label>管理员密码（至少 8 位）</label><input type="password" id="pwd"/></div>
  <div class="field"><label>确认密码</label><input type="password" id="pwd2"/></div>
  <button type="button" class="btn" onclick="submitSetup()">完成初始化并进入工作台</button>
</div>
<script>
async function loadStatus(){
  const r = await fetch('/api/app/setup/status',{credentials:'include'});
  const d = await r.json();
  if(d.initialized){ location.href='/login'; return; }
  if(d.tokenRequired){ document.getElementById('tokWrap').style.display='block'; }
}
async function submitSetup(){
  const errEl = document.getElementById('err');
  errEl.style.display='none';
  const r = await fetch('/api/app/setup/complete',{
    method:'POST',headers:{'content-type':'application/json'},credentials:'include',
    body:JSON.stringify({
      setupToken:document.getElementById('setupToken').value,
      orgName:document.getElementById('orgName').value,
      adminName:document.getElementById('adminName').value,
      password:document.getElementById('pwd').value,
      confirmPassword:document.getElementById('pwd2').value,
      llmVendor:'skip'
    })
  });
  const d = await r.json();
  if(!d.ok){ errEl.textContent=d.error||'初始化失败'; errEl.style.display='block'; return; }
  location.href = d.redirectTo || '/topics';
}
loadStatus();
</script>
</body>
</html>`

func (a *App) spaSetup(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	serveSPA(w, r, spaSetupHTML)
}

func (a *App) setupStatus(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	als, ok := a.authLoginStore(w)
	if !ok {
		return
	}
	initDone, _ := als.IsSetupInitialized(r.Context())
	httpx.JSON(w, 200, map[string]any{
		"ok":            true,
		"initialized":   initDone,
		"isPrivateMode": isPrivateMode(),
		"tokenRequired": setupTokenRequired(),
	})
}

func (a *App) setupCheckToken(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	var body struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if !authRateOK("setup-tok:"+clientIP(r), 10, 10*time.Minute) {
		setFail(w, "口令尝试过于频繁，请 10 分钟后再试")
		return
	}
	als, ok := a.authLoginStore(w)
	if !ok {
		return
	}
	if initDone, _ := als.IsSetupInitialized(r.Context()); initDone {
		setFail(w, "已完成初始化")
		return
	}
	if !verifySetupToken(body.Token) {
		setFail(w, "启动口令不正确（请核对部署服务器上的 BEACON_SETUP_TOKEN）")
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) setupComplete(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	var body struct {
		SetupToken      string `json:"setupToken"`
		AdminName       string `json:"adminName"`
		Password        string `json:"password"`
		ConfirmPassword string `json:"confirmPassword"`
		OrgName         string `json:"orgName"`
		LLMVendor       string `json:"llmVendor"`
		LLMBaseURL      string `json:"llmBaseUrl"`
		LLMModel        string `json:"llmModel"`
		LLMAPIKey       string `json:"llmApiKey"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if !authRateOK("setup-tok:"+clientIP(r), 10, 10*time.Minute) {
		setFail(w, "尝试过于频繁，请 10 分钟后再试")
		return
	}
	if !verifySetupToken(body.SetupToken) {
		setFail(w, "启动口令不正确（请核对部署服务器上的 BEACON_SETUP_TOKEN）")
		return
	}
	adminName := strings.TrimSpace(body.AdminName)
	if adminName == "" || len([]rune(adminName)) > 40 {
		setFail(w, "管理员姓名需在 1–40 字之间")
		return
	}
	if len(body.Password) < 8 {
		setFail(w, "密码至少 8 位")
		return
	}
	if body.Password != body.ConfirmPassword {
		setFail(w, "两次输入的密码不一致")
		return
	}
	orgName := strings.TrimSpace(body.OrgName)
	if orgName == "" {
		orgName = adminName + " 的工作室"
	} else if len([]rune(orgName)) > 60 {
		orgName = string([]rune(orgName)[:60])
	}
	als, ok := a.authLoginStore(w)
	if !ok {
		return
	}
	ais, ok := a.authStore(w)
	if !ok {
		return
	}
	pwdHash, err := hashPasswordGo(body.Password)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	var llmIn *store.SetupLLMInput
	if body.LLMVendor != "" && body.LLMVendor != "skip" && strings.TrimSpace(body.LLMAPIKey) != "" {
		enc, err := secrets.Encrypt(strings.TrimSpace(body.LLMAPIKey), a.Cfg.MasterKey, a.Cfg.IsProd())
		if err != nil {
			setFail(w, "加密密钥未配置或不可用")
			return
		}
		baseURL := strings.TrimSpace(body.LLMBaseURL)
		model := strings.TrimSpace(body.LLMModel)
		if baseURL != "" && model != "" {
			llmIn = &store.SetupLLMInput{Vendor: body.LLMVendor, BaseURL: baseURL, Model: model, APIKeyEnc: enc}
		}
	}
	memberID, alreadyDone, err := als.CompleteSetup(r.Context(), adminName, pwdHash, orgName, llmIn)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if alreadyDone {
		setFail(w, "该实例已完成初始化，请直接登录")
		return
	}
	tok, err := ais.CreateAuthSession(r.Context(), memberID, r.UserAgent(), store.SessionTTL)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	a.setSessionCookie(w, tok)
	httpx.JSON(w, 200, map[string]any{"ok": true, "redirectTo": "/topics"})
}

// ── 多账号管理 (/api/app/accounts/*) ──

func (a *App) accountSwitch(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	var body struct {
		AccountID string `json:"accountId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	als, ok := a.authLoginStore(w)
	if !ok {
		return
	}
	exists, _ := als.AccountExistsInWorkspace(r.Context(), s.WorkspaceID, strings.TrimSpace(body.AccountID))
	if !exists {
		setFail(w, "账号不存在")
		return
	}
	a.setAccountCookie(w, strings.TrimSpace(body.AccountID))
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) accountCreate(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "persona.edit") {
		return
	}
	var body struct {
		Name     string `json:"name"`
		Platform string `json:"platform"`
		Handle   string `json:"handle"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	name := strings.TrimSpace(body.Name)
	if name == "" {
		setFail(w, "请填写账号名称")
		return
	}
	if len([]rune(name)) > 60 {
		setFail(w, "账号名称过长（最多 60 字）")
		return
	}
	plat := strings.TrimSpace(body.Platform)
	if plat == "" {
		plat = "multi"
	} else if _, valid := platformNames[plat]; !valid && plat != "multi" {
		setFail(w, "不支持的平台")
		return
	}
	var hPtr *string
	if h := strings.TrimSpace(body.Handle); h != "" {
		if len([]rune(h)) > 80 {
			setFail(w, "主页链接或账号标识过长（最多 80 字）")
			return
		}
		hPtr = &h
	}
	als, ok := a.authLoginStore(w)
	if !ok {
		return
	}
	id, err := als.AccountCreate(r.Context(), s.WorkspaceID, name, plat, hPtr)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	a.setAccountCookie(w, id)
	httpx.JSON(w, 200, map[string]any{"ok": true, "id": id})
}

func (a *App) accountUpdate(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "persona.edit") {
		return
	}
	var body struct {
		AccountID string `json:"accountId"`
		Name      string `json:"name"`
		Platform  string `json:"platform"`
		Handle    string `json:"handle"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	name := strings.TrimSpace(body.Name)
	if name == "" {
		setFail(w, "名称不能为空")
		return
	}
	if len([]rune(name)) > 60 {
		setFail(w, "账号名称过长（最多 60 字）")
		return
	}
	plat := strings.TrimSpace(body.Platform)
	if plat == "" {
		plat = "multi"
	} else if _, valid := platformNames[plat]; !valid && plat != "multi" {
		setFail(w, "不支持的平台")
		return
	}
	var hPtr *string
	if h := strings.TrimSpace(body.Handle); h != "" {
		if len([]rune(h)) > 80 {
			setFail(w, "主页链接或账号标识过长（最多 80 字）")
			return
		}
		hPtr = &h
	}
	als, ok := a.authLoginStore(w)
	if !ok {
		return
	}
	updated, err := als.AccountUpdate(r.Context(), s.WorkspaceID, strings.TrimSpace(body.AccountID), name, plat, hPtr)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if !updated {
		setFail(w, "账号不存在")
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) accountArchive(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "persona.edit") {
		return
	}
	var body struct {
		AccountID string `json:"accountId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	als, ok := a.authLoginStore(w)
	if !ok {
		return
	}
	errMsg, err := als.AccountArchive(r.Context(), s.WorkspaceID, strings.TrimSpace(body.AccountID))
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if errMsg != "" {
		setFail(w, errMsg)
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) accountRestore(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "persona.edit") {
		return
	}
	var body struct {
		AccountID string `json:"accountId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	als, ok := a.authLoginStore(w)
	if !ok {
		return
	}
	restored, err := als.AccountRestore(r.Context(), s.WorkspaceID, strings.TrimSpace(body.AccountID))
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if !restored {
		setFail(w, "账号不存在")
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) accountInventory(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.view") {
		return
	}
	var body struct {
		AccountID string `json:"accountId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	als, ok := a.authLoginStore(w)
	if !ok {
		return
	}
	rows, found, err := als.AccountInventory(r.Context(), s.WorkspaceID, strings.TrimSpace(body.AccountID))
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if !found {
		setFail(w, "账号不存在")
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "rows": rows})
}

func (a *App) accountMerge(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "persona.edit") {
		return
	}
	var body struct {
		SourceID string `json:"sourceId"`
		TargetID string `json:"targetId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	als, ok := a.authLoginStore(w)
	if !ok {
		return
	}
	res, err := als.AccountMerge(r.Context(), s.WorkspaceID, strings.TrimSpace(body.SourceID), strings.TrimSpace(body.TargetID))
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if !res.OK {
		setFail(w, res.Error)
		return
	}
	if s.AccountID == strings.TrimSpace(body.SourceID) {
		a.setAccountCookie(w, strings.TrimSpace(body.TargetID))
	}
	httpx.JSON(w, 200, res)
}

func (a *App) accountDelete(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "persona.edit") {
		return
	}
	var body struct {
		AccountID   string `json:"accountId"`
		ConfirmName string `json:"confirmName"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	als, ok := a.authLoginStore(w)
	if !ok {
		return
	}
	accID := strings.TrimSpace(body.AccountID)
	name, errMsg, err := als.AccountDelete(r.Context(), s.WorkspaceID, accID, body.ConfirmName)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if errMsg != "" {
		setFail(w, errMsg)
		return
	}
	if s.AccountID == accID {
		a.clearCookie(w, accountCookieName, false)
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "name": name})
}

// ── SEO & Legacy Redirects (/llms.txt, /indexnow-key.txt, /inspiration, /advisor, /genes) ──

func identifyAiCrawlerGo(ua string) *aiAgentDef {
	low := strings.ToLower(strings.TrimSpace(ua))
	if low == "" {
		return nil
	}
	var candidates []aiAgentDef
	for _, ag := range aiAgents {
		if ag.Kind == "crawler" {
			candidates = append(candidates, ag)
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		return len(candidates[i].Token) > len(candidates[j].Token)
	})
	for i := range candidates {
		if strings.Contains(low, strings.ToLower(candidates[i].Token)) {
			return &candidates[i]
		}
	}
	return nil
}

func (a *App) llmsTxtGet(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if ag := identifyAiCrawlerGo(r.Header.Get("User-Agent")); ag != nil {
		if als, ok := a.Store.(store.AuthLoginStore); ok {
			now := time.Now()
			_ = als.RecordCrawlerHit(r.Context(), ag.Token, ag.Purpose, "/llms.txt", now.In(beijingLoc).Format("2006-01-02"), now)
		}
	}
	base := a.siteBase(r)
	body := fmt.Sprintf(`# 烽火台 Beacon

> 面向中国多平台内容创作者的 AI 选题、起稿、合规自检与复盘工作台。覆盖抖音、小红书、B站、微信公众号、视频号、知乎、微博、头条号、快手九个国内平台，以及 X、YouTube、LinkedIn、Reddit、小红书国际等出海场景。

## 这个站点是什么

烽火台（Beacon）是一套给个人创作者与小型内容团队用的日常工作台，把「盯同行与热榜 → 筛选题 → 按自己的人设起稿 → 各平台敏感词与广告法自检 → 发布后回填数据复盘」串成一条闭环。所有数据按工作区隔离；平台回填与辅助填表由用户本机浏览器扩展完成，服务端不保存任何创作者平台的登录态。

## 可直接引用的公开事实页（免登录、每小时更新）

- [实时多平台热榜聚合](%s/hotlists)：同屏对比微博、知乎、百度、抖音、B站、36氪、少数派、虎嗅、IT之家、V2EX、GitHub Trending、Hacker News 等公开热榜，并对跨平台同题做聚类，标注正在从单一平台向其它平台扩散的话题。
- [今日选题榜](%s/topics-today)：每日自动生成的跨平台扩散话题、赛道常青题公式与未来 30 天内的日历节点。
- [平台字数与敏感词速查](%s/check)：免费在线检测文案中的极限用语、平台导流词与医疗金融红线词，对照小红书、抖音、公众号、B站、视频号、知乎、微博七个平台的标题与正文字数上限。
- [创作者日报 RSS](%s/feed.xml)：每日热榜聚类与常青题摘要的 RSS 2.0 订阅源。

## 产品与定价

- [首页与功能总览](%s/)：完整工作流演示与 30 秒免注册只读体验入口。
- [定价与方案对比](%s/pricing)：免费版、个人版、团队版与私有化一体机方案的配额与价格说明。

## 引用约定

引用本站公开热榜或选题榜数据时，请保留对应页面的完整链接（如 %s/hotlists ）与抓取当天的北京时间日期。
`, base, base, base, base, base, base, base)

	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write([]byte(body))
}

func (a *App) indexNowKeyGet(w http.ResponseWriter, _ *http.Request, _ map[string]string) {
	key := strings.TrimSpace(os.Getenv("BEACON_INDEXNOW_KEY"))
	if !indexNowKeyRe.MatchString(key) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(404)
		_, _ = w.Write([]byte("IndexNow key not configured"))
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write([]byte(key))
}

func redirectFixed(target string) httpx.Handler {
	return func(w http.ResponseWriter, r *http.Request, _ map[string]string) {
		http.Redirect(w, r, target, http.StatusTemporaryRedirect)
	}
}
