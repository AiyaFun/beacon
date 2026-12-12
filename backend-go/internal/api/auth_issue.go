package api

// auth 域签发侧（轮6 只写代码不切流量）：OAuth 回调 / magic 消费 / 会话签发。
// 口径逐项对前置清单：cookie 名与属性、90 天滑动续期、AuthSession token 同格式、
// state 防 CSRF、magic 一次性 5 分钟、provider redirect+callback 同批。
// 全部可用合成数据与假 provider 验证；不碰真实 OAuth 应用、不真发 magic 邮件/短信。
// 流量仍由 Next 承接，切换排最后单独报批。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/bot"
	"iyunci.cn/beacon/internal/secrets"
	"iyunci.cn/beacon/internal/store"
)

const (
	authCookieName   = "beacon_session"
	authCookieMaxAge = 90 * 24 * 3600
)

// authSecure 对位 TS authCookieSecure：站点 URL 为 https 才置 Secure；无站点 URL 时按生产态。
func (a *App) authSecure() bool {
	if a.Cfg.SiteURL != "" {
		return strings.HasPrefix(a.Cfg.SiteURL, "https://")
	}
	return a.Cfg.IsProd()
}

func (a *App) setSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name: authCookieName, Value: token, HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: a.authSecure(), Path: "/", MaxAge: authCookieMaxAge,
	})
}

func (a *App) setShortCookie(w http.ResponseWriter, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: a.authSecure(), Path: "/", MaxAge: maxAge,
	})
}

func (a *App) siteBase(r *http.Request) string {
	if a.Cfg.SiteURL != "" {
		return strings.TrimSuffix(a.Cfg.SiteURL, "/")
	}
	proto := r.Header.Get("X-Forwarded-Proto")
	if proto == "" {
		proto = "http"
	}
	return proto + "://" + r.Host
}

func redirectTo(w http.ResponseWriter, location string) {
	w.Header().Set("Location", location)
	w.WriteHeader(http.StatusFound)
}

// authRateOK 限流准入（轮23-1② 起走共享存储：配 REDIS_URL 跨实例共享，未配进程内，故障 fail-closed）。
func authRateOK(key string, limit int, window time.Duration) bool {
	return rateStoreDefault().hit(key, limit, window)
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		// 仅信任反代追加的最近一跳，避免客户端伪造最左侧 X-Forwarded-For 绕过限流。
		for i := len(parts) - 1; i >= 0; i-- {
			if ip := strings.TrimSpace(parts[i]); ip != "" {
				return ip
			}
		}
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}

func randomHex(bytes int) string {
	b := make([]byte, bytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// requireSessionQuiet 只读解析会话不写响应（OAuth 回调里用）。
func (a *App) requireSessionQuiet2(r *http.Request, token string) (*store.Session, bool) {
	ss, ok := a.Store.(store.SessionStore)
	if !ok || token == "" {
		return nil, false
	}
	sess, err := ss.ResolveSession(r.Context(), token, "")
	if err != nil {
		return nil, false
	}
	return sess, sess != nil
}

func (a *App) requireSessionQuiet(r *http.Request) (*store.Session, bool) {
	ss, ok := a.Store.(store.SessionStore)
	if !ok {
		return nil, false
	}
	tok, _ := r.Cookie(authCookieName)
	if tok == nil || tok.Value == "" {
		return nil, false
	}
	sess, err := ss.ResolveSession(r.Context(), tok.Value, "")
	if err != nil || sess == nil {
		return nil, false
	}
	return sess, true
}

func (a *App) authStore(w http.ResponseWriter) (store.AuthIssueStore, bool) {
	as, ok := a.Store.(store.AuthIssueStore)
	if !ok {
		notMigrated(w, "auth issue store")
		return nil, false
	}
	return as, true
}

func (a *App) issueSessionAndRedirect(w http.ResponseWriter, r *http.Request, as store.AuthIssueStore, memberID, target string) {
	token, err := as.CreateAuthSession(r.Context(), memberID, r.UserAgent(), store.SessionTTL)
	if err != nil {
		redirectTo(w, a.siteBase(r)+"/login?err="+url.QueryEscape("登录失败，请重试"))
		return
	}
	a.setSessionCookie(w, token)
	redirectTo(w, target)
}

// ── magic 消费（oa / local 同形状）──

var magicShapeOA = func(s string) bool {
	if len(s) < 16 || len(s) > 96 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func (a *App) magicConsume(w http.ResponseWriter, r *http.Request, purpose, phonePrefix string, failMsg func() string) {
	as, ok := a.authStore(w)
	if !ok {
		return
	}
	ticket := strings.TrimSpace(r.URL.Query().Get("t"))
	if !magicShapeOA(ticket) {
		redirectTo(w, "/login?err="+url.QueryEscape("登录链接无效。"))
		return
	}
	phone, okConsume, err := as.ConsumeLoginTicket(r.Context(), purpose, ticket)
	if err != nil || !okConsume {
		redirectTo(w, "/login?err="+url.QueryEscape(failMsg()))
		return
	}
	memberID := strings.TrimPrefix(phone, phonePrefix)
	if purpose == "oa_login" {
		// oa 票据 phone 存的是身份串，先换成员
		bs, bok := a.Store.(interface {
			MemberBindingByOaIdentity(context.Context, string) (*store.MemberBinding, error)
		})
		if !bok {
			notMigrated(w, "oa identity store")
			return
		}
		mb, _ := bs.MemberBindingByOaIdentity(r.Context(), memberID)
		if mb == nil {
			redirectTo(w, "/login?err="+url.QueryEscape("账号已停用，请联系管理员。"))
			return
		}
		memberID = mb.MemberID
	}
	// 签票后成员被删/停用：签了会话也须解析得出来，否则按已停用处理（对位 TS 消费后查成员）。
	token, err := as.CreateAuthSession(r.Context(), memberID, r.UserAgent(), store.SessionTTL)
	if err != nil {
		redirectTo(w, "/login?err="+url.QueryEscape("登录失败，请重试"))
		return
	}
	if sess, _ := a.requireSessionQuiet2(r, token); sess == nil {
		_ = as.DestroyAuthSession(r.Context(), token)
		redirectTo(w, "/login?err="+url.QueryEscape("账号已停用，请联系管理员。"))
		return
	}
	a.setSessionCookie(w, token)
	// 相对当前访问源 302 到首页并去掉查询串（整机版局域网口径，见 TS 注释）。
	redirectTo(w, "/")
}

func (a *App) oaMagic(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if a.Cfg.Edition == "saas" { // can('oaLogin') 形态闸：SaaS 无此通道
		http.NotFound(w, r)
		return
	}
	if !authRateOK("oa:magic:"+clientIP(r), 30, 10*time.Minute) {
		redirectTo(w, "/login?err="+url.QueryEscape("尝试过于频繁，请稍后再试"))
		return
	}
	a.magicConsume(w, r, "oa_login", "oa-login:", func() string {
		return "登录链接已过期或已经用过了，请私聊机器人重新发「登录」。"
	})
}

func (a *App) localMagic(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if a.Cfg.Edition == "saas" {
		http.NotFound(w, r)
		return
	}
	if !authRateOK("local:magic:"+clientIP(r), 30, 10*time.Minute) {
		redirectTo(w, "/login?err="+url.QueryEscape("尝试过于频繁，请稍后再试"))
		return
	}
	a.magicConsume(w, r, "local-login", "local-login:", func() string {
		return "登录链接已过期或已经用过了，请让管理员重新生成一条。"
	})
}

// ── 飞书网页授权（整机/私有化形态）──

// feishuCodeExchange 供测试注入假 provider（生产走真飞书 OIDC，凭据只在请求内用不落响应）。
var feishuCodeExchange func(ctx context.Context, appID, appSecret, code string) (openID, name string, err error)

func feishuExchangeReal(ctx context.Context, appID, appSecret, code string) (string, string, error) {
	appToken, errStr := bot.NewFeishuClient("", nil).TenantAccessToken(ctx, appID, appSecret)
	if appToken == "" {
		return "", "", fmt.Errorf("飞书鉴权失败：%s", errStr)
	}
	body := strings.NewReader(`{"grant_type":"authorization_code","code":` + jsonStr(code) + `}`)
	req, err := http.NewRequestWithContext(ctx, "POST", "https://open.feishu.cn/open-apis/authen/v1/oidc/access_token", body)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+appToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	var v struct {
		Data struct {
			AccessToken string `json:"access_token"`
			OpenID      string `json:"open_id"`
			Name        string `json:"name"`
		} `json:"data"`
	}
	_ = json.Unmarshal(data, &v)
	if v.Data.OpenID == "" {
		return "", "", fmt.Errorf("飞书未返回用户身份")
	}
	return v.Data.OpenID, v.Data.Name, nil
}

func jsonStr(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func (a *App) feishuRedirect(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if a.Cfg.Edition == "saas" {
		http.NotFound(w, r)
		return
	}
	as, ok := a.authStore(w)
	if !ok {
		return
	}
	appID, _, found, _ := as.FeishuIntegration(r.Context())
	if !found {
		redirectTo(w, a.siteBase(r)+"/login?err="+url.QueryEscape("这台实例还没有配置飞书企业应用"))
		return
	}
	invite := ""
	for _, c := range r.URL.Query().Get("invite") {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' {
			invite += string(c)
		}
	}
	if len(invite) > 64 {
		invite = invite[:64]
	}
	state := randomHex(16)
	if invite != "" {
		state += "." + invite
	}
	a.setShortCookie(w, "beacon_oa_state", state, 600)
	redirectURI := a.siteBase(r) + "/api/auth/oa/feishu/callback"
	authURL := "https://open.feishu.cn/open-apis/authen/v1/authorize?app_id=" + url.QueryEscape(appID) +
		"&redirect_uri=" + url.QueryEscape(redirectURI) + "&state=" + url.QueryEscape(state)
	redirectTo(w, authURL)
}

func (a *App) feishuCallback(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if a.Cfg.Edition == "saas" {
		http.NotFound(w, r)
		return
	}
	fail := func(msg string) { redirectTo(w, a.siteBase(r)+"/login?err="+url.QueryEscape(msg)) }
	if !authRateOK("oa:web:"+clientIP(r), 30, 10*time.Minute) {
		fail("尝试过于频繁，请稍后再试")
		return
	}
	as, ok := a.authStore(w)
	if !ok {
		return
	}
	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")
	cookieState := ""
	if c, err := r.Cookie("beacon_oa_state"); err == nil {
		cookieState = c.Value
	}
	if code == "" {
		fail("授权失败：没有拿到 code")
		return
	}
	if state == "" || cookieState == "" || state != cookieState {
		fail("授权状态校验失败，请重新发起登录")
		return
	}
	inviteToken := ""
	if i := strings.Index(state, "."); i >= 0 {
		inviteToken = state[i+1:]
	}
	appID, secretsEnc, found, _ := as.FeishuIntegration(r.Context())
	if !found {
		fail("这台实例还没有配置飞书企业应用")
		return
	}
	secs := a.readBotSecretsMap(secretsEnc)
	appSecret, _ := secs["appSecret"].(string)
	if appSecret == "" {
		fail("飞书应用缺少 App Secret，请到「机器人与通知」补齐")
		return
	}
	exchange := feishuCodeExchange
	if exchange == nil {
		exchange = feishuExchangeReal
	}
	openID, displayName, err := exchange(r.Context(), appID, appSecret, code)
	if err != nil || openID == "" {
		fail("授权过程出错，请重新发起登录")
		return
	}
	identity := "feishu:" + openID
	bs, bok := a.Store.(interface {
		MemberBindingByOaIdentity(context.Context, string) (*store.MemberBinding, error)
	})
	if !bok {
		notMigrated(w, "oa identity store")
		return
	}
	member, _ := bs.MemberBindingByOaIdentity(r.Context(), identity)
	if member == nil {
		if inviteToken == "" {
			fail("你还不是成员。请私聊企业应用里的机器人发「登录」，或找管理员要邀请链接。")
			return
		}
		if _, joined, jerr := as.JoinMemberByInvite(r.Context(), inviteToken, identity, displayName, legalVersion); jerr != nil || !joined {
			fail("邀请码无效或已过期，请找管理员重新生成。")
			return
		}
		member, _ = bs.MemberBindingByOaIdentity(r.Context(), identity)
		if member == nil {
			fail("加入失败，请重试")
			return
		}
	}
	a.setShortCookie(w, "beacon_oa_state", "", -1)
	a.issueSessionAndRedirect(w, r, as, member.MemberID, a.siteBase(r)+"/")
}

// ── 微信登录（SaaS）──

// wechatExchange 供测试注入假 provider。
var wechatExchange func(ctx context.Context, appID, secret, code string) (openid, nickname string, err error)

func wechatExchangeReal(ctx context.Context, appID, secret, code string) (string, string, error) {
	u := "https://api.weixin.qq.com/sns/oauth2/access_token?appid=" + url.QueryEscape(appID) +
		"&secret=" + url.QueryEscape(secret) + "&code=" + url.QueryEscape(code) + "&grant_type=authorization_code"
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return "", "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	var v struct {
		AccessToken string `json:"access_token"`
		OpenID      string `json:"openid"`
	}
	_ = json.Unmarshal(data, &v)
	if v.OpenID == "" {
		return "", "", fmt.Errorf("微信未返回 openid")
	}
	nickname := ""
	u2 := "https://api.weixin.qq.com/sns/userinfo?access_token=" + url.QueryEscape(v.AccessToken) + "&openid=" + url.QueryEscape(v.OpenID) + "&lang=zh_CN"
	if req2, err2 := http.NewRequestWithContext(ctx, "GET", u2, nil); err2 == nil {
		if resp2, err3 := http.DefaultClient.Do(req2); err3 == nil {
			defer resp2.Body.Close()
			d2, _ := io.ReadAll(io.LimitReader(resp2.Body, 8192))
			var ui struct {
				Nickname string `json:"nickname"`
			}
			_ = json.Unmarshal(d2, &ui)
			nickname = ui.Nickname
		}
	}
	return v.OpenID, nickname, nil
}

func safeNextPath(s string) string {
	if s == "" || !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") || strings.HasPrefix(s, "/\\") || strings.ContainsAny(s, "\r\n") {
		return ""
	}
	return s
}

func (a *App) wechatRedirect(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	appID := os.Getenv("BEACON_WECHAT_APPID")
	if appID == "" || os.Getenv("BEACON_WECHAT_SECRET") == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(503)
		_, _ = w.Write([]byte(`{"error":"微信登录未启用"}`))
		return
	}
	inWechat := strings.Contains(strings.ToLower(r.UserAgent()), "micromessenger")
	redirectURI := a.siteBase(r) + "/api/auth/wechat/callback"
	state := randomHex(16)
	var authURL string
	if inWechat {
		authURL = "https://open.weixin.qq.com/connect/oauth2/authorize?appid=" + appID +
			"&redirect_uri=" + url.QueryEscape(redirectURI) + "&response_type=code&scope=snsapi_userinfo&state=" + state + "#wechat_redirect"
	} else {
		authURL = "https://open.weixin.qq.com/connect/qrconnect?appid=" + appID +
			"&redirect_uri=" + url.QueryEscape(redirectURI) + "&response_type=code&scope=snsapi_login&state=" + state + "#wechat_redirect"
	}
	a.setShortCookie(w, "beacon_wx_state", state, 300)
	if r.URL.Query().Get("mode") == "bind" {
		a.setShortCookie(w, "beacon_wx_mode", "bind", 300)
	} else {
		a.setShortCookie(w, "beacon_wx_mode", "", -1)
	}
	if ref := store.NormalizeReferralCode(r.URL.Query().Get("ref")); ref != "" {
		a.setShortCookie(w, "beacon_wx_ref", ref, 300)
	} else {
		a.setShortCookie(w, "beacon_wx_ref", "", -1)
	}
	if nxt := safeNextPath(r.URL.Query().Get("next")); nxt != "" {
		a.setShortCookie(w, "beacon_wx_next", nxt, 300)
	}
	redirectTo(w, authURL)
}

func (a *App) wechatCallback(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	as, ok := a.authStore(w)
	if !ok {
		return
	}
	failLogin := func(msg string) { redirectTo(w, a.siteBase(r)+"/login?err="+url.QueryEscape(msg)) }
	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")
	saved := ""
	if c, err := r.Cookie("beacon_wx_state"); err == nil {
		saved = c.Value
	}
	bindMode := false
	if c, err := r.Cookie("beacon_wx_mode"); err == nil && c.Value == "bind" {
		bindMode = true
	}
	if code == "" || state == "" || saved == "" || state != saved {
		failLogin("微信授权失败，请重试")
		return
	}
	exchange := wechatExchange
	if exchange == nil {
		exchange = wechatExchangeReal
	}
	openID, nickname, err := exchange(r.Context(), os.Getenv("BEACON_WECHAT_APPID"), os.Getenv("BEACON_WECHAT_SECRET"), code)
	if err != nil || openID == "" {
		failLogin("微信登录异常，请稍后重试")
		return
	}
	if bindMode {
		sess, sok := a.requireSessionQuiet(r)
		if !sok {
			failLogin("登录状态已失效，请先登录再绑定微信")
			return
		}
		if sess.TenantID == store.DemoTenantID {
			redirectTo(w, a.siteBase(r)+"/settings/account?error="+url.QueryEscape("演示账号不支持绑定，请注册后使用"))
			return
		}
		if existing, _ := as.MemberByWechatOpenID(r.Context(), openID); existing != nil && existing.MemberID != sess.MemberID {
			redirectTo(w, a.siteBase(r)+"/settings/account?error="+url.QueryEscape("该微信已绑定其他账号"))
			return
		}
		if err := as.BindWechatOpenID(r.Context(), sess.MemberID, openID); err != nil {
			redirectTo(w, a.siteBase(r)+"/settings/account?error="+url.QueryEscape("绑定失败，请重试"))
			return
		}
		redirectTo(w, a.siteBase(r)+"/settings/account?ok=wechat")
		return
	}
	member, _ := as.MemberByWechatOpenID(r.Context(), openID)
	isNew := false
	if member == nil {
		// 微信首登自动建号（轮23-1①，对位 TS provisionNewWechatUser）：新开租户+主工作区+owner+起始账号后继续签发。
		var perr error
		member, perr = as.ProvisionWechatUser(r.Context(), openID, nickname)
		if perr != nil || member == nil {
			failLogin("微信登录异常，请稍后重试")
			return
		}
		isNew = true
		// referral 归因接入签发链（轮23-1③）：仅建号那一刻、带有效 ref cookie 才发；失败不挡登录（TS 同口径）。
		if rs, ok := a.Store.(store.ReferralStore); ok {
			if c, err := r.Cookie("beacon_wx_ref"); err == nil && c.Value != "" {
				_, _ = rs.ApplyReferral(r.Context(), member.TenantID, c.Value, time.Now())
			}
		}
	}
	if member.Status != "" && member.Status != "active" {
		failLogin("账号已被停用，请联系工作区管理员")
		return
	}
	// 落点对位 TS 回调：next 优先；首次注册去冷启动向导；其余回首页。
	target := a.siteBase(r) + "/"
	if isNew {
		target = a.siteBase(r) + "/onboarding"
	}
	if c, err := r.Cookie("beacon_wx_next"); err == nil {
		if nxt := safeNextPath(c.Value); nxt != "" {
			target = a.siteBase(r) + nxt
		}
	}
	a.setShortCookie(w, "beacon_wx_state", "", -1)
	a.issueSessionAndRedirect(w, r, as, member.MemberID, target)
}

// ── 微博发布授权（非登录；bind 发布凭证）──

var weiboExchange func(ctx context.Context, appID, secret, code, redirectURI string) (token string, expiresIn int, err error)

func weiboExchangeReal(ctx context.Context, appID, secret, code, redirectURI string) (string, int, error) {
	form := url.Values{
		"client_id": {appID}, "client_secret": {secret}, "grant_type": {"authorization_code"},
		"code": {code}, "redirect_uri": {redirectURI},
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.weibo.com/oauth2/access_token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	var v struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	_ = json.Unmarshal(data, &v)
	if v.AccessToken == "" {
		return "", 0, fmt.Errorf("微博未返回 access_token")
	}
	return v.AccessToken, v.ExpiresIn, nil
}

func (a *App) weiboRedirect(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	as, ok := a.authStore(w)
	if !ok {
		return
	}
	appID, _, found, _ := as.PublishCredSecret(r.Context(), s.AccountID, "weibo")
	if !found || appID == "" {
		redirectTo(w, a.siteBase(r)+"/settings/keys?weibo=no-app")
		return
	}
	state := randomHex(16)
	a.setShortCookie(w, "beacon_weibo_state", state, 600)
	redirectURI := a.siteBase(r) + "/api/auth/weibo/callback"
	authURL := "https://api.weibo.com/oauth2/authorize?client_id=" + url.QueryEscape(appID) +
		"&redirect_uri=" + url.QueryEscape(redirectURI) + "&response_type=code&state=" + url.QueryEscape(state) + "&scope=statuses_update"
	redirectTo(w, authURL)
}

func (a *App) weiboCallback(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	back := func(k string) { redirectTo(w, a.siteBase(r)+"/settings/keys?weibo="+k) }
	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")
	expect := ""
	if c, err := r.Cookie("beacon_weibo_state"); err == nil {
		expect = c.Value
	}
	a.setShortCookie(w, "beacon_weibo_state", "", -1)
	if code == "" {
		back("cancelled")
		return
	}
	if state == "" || expect == "" || state != expect {
		back("state-mismatch")
		return
	}
	as, ok := a.authStore(w)
	if !ok {
		return
	}
	appID, secretEnc, found, _ := as.PublishCredSecret(r.Context(), s.AccountID, "weibo")
	if !found {
		back("no-app")
		return
	}
	secret := secretEnc
	if plain, err := secrets.Decrypt(secretEnc, a.Cfg.MasterKey, a.Cfg.IsProd()); err == nil && plain != "" {
		secret = plain
	}
	exchange := weiboExchange
	if exchange == nil {
		exchange = weiboExchangeReal
	}
	token, expiresIn, err := exchange(r.Context(), appID, secret, code, a.siteBase(r)+"/api/auth/weibo/callback")
	if err != nil {
		back("failed")
		return
	}
	var exp *time.Time
	if expiresIn > 0 {
		t := time.Now().Add(time.Duration(expiresIn) * time.Second)
		exp = &t
	}
	tokEnc, encErr := secrets.Encrypt(token, a.Cfg.MasterKey, a.Cfg.IsProd())
	if encErr != nil {
		back("failed")
		return
	}
	_ = as.SavePublishToken(r.Context(), s.AccountID, "weibo", tokEnc, exp)
	back("ok")
}
