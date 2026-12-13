package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/platform"
	"iyunci.cn/beacon/internal/store"
)

const (
	pkceCookieName       = "beacon_pkce_v"
	oauthStateCookieName = "beacon_oauth_state"
	pkceCookieMaxAge     = 600 // 10 分钟有效
)

// platformLoginRedirect 发起云磁统一账号中心 OAuth 2.0 PKCE 授权码登录
// GET /api/app/auth/platform-login
func (a *App) platformLoginRedirect(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if a.Platform == nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "platform not initialized"})
		return
	}

	// 1. 生成 32 字节随机数作为 code_verifier (base64url 43 字符)
	rb := make([]byte, 32)
	_, _ = rand.Read(rb)
	verifier := base64.RawURLEncoding.EncodeToString(rb)

	// 2. 计算 S256 code_challenge
	h := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(h[:])

	// 3. state 防 CSRF
	sb := make([]byte, 16)
	_, _ = rand.Read(sb)
	state := base64.RawURLEncoding.EncodeToString(sb)

	// 保存 verifier 与 state 到短时 cookie
	a.setShortCookie(w, pkceCookieName, verifier, pkceCookieMaxAge)
	a.setShortCookie(w, oauthStateCookieName, state, pkceCookieMaxAge)

	redirectURI := a.siteBase(r) + "/auth/callback"
	if a.Cfg.IsProd() {
		redirectURI = "https://beacon.iyunci.cn/auth/callback"
	}

	authURL := fmtAuthorizeURL(a.Platform.Issuer(), a.Platform.AppID(), redirectURI, challenge, state)
	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("provider")), "wechat") {
		if u, err := url.Parse(authURL); err == nil {
			ret := u.Path
			if u.RawQuery != "" {
				ret += "?" + u.RawQuery
			}
			authURL = strings.TrimRight(a.Platform.Issuer(), "/") + "/v1/oauth/wechat/start?return=" + url.QueryEscape(ret)
		}
	}
	redirectTo(w, authURL)
}

func parsePlatformAccount(raw string) (kind, normalized string, errMsg string) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", "", "请输入手机号或邮箱"
	}
	if strings.Contains(v, "@") {
		e := strings.ToLower(v)
		parts := strings.Split(e, "@")
		if len(parts) != 2 || parts[0] == "" || !strings.Contains(parts[1], ".") {
			return "", "", "请输入正确的邮箱地址"
		}
		return "email", e, ""
	}
	// 手机号：去掉空格与横杠；保留开头的 +
	var b strings.Builder
	for i, ch := range v {
		if ch == ' ' || ch == '-' {
			continue
		}
		if ch == '+' && i == 0 {
			b.WriteRune(ch)
			continue
		}
		if ch >= '0' && ch <= '9' {
			b.WriteRune(ch)
		}
	}
	p := b.String()
	if len(p) < 7 {
		return "", "", "请输入正确的手机号或邮箱"
	}
	return "phone", p, ""
}

func clientIPFromRequest(r *http.Request) string {
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if i := strings.IndexByte(xff, ','); i >= 0 {
			xff = xff[:i]
		}
		return strings.TrimSpace(xff)
	}
	if xr := strings.TrimSpace(r.Header.Get("X-Real-IP")); xr != "" {
		return xr
	}
	return ""
}

// platformSendCode 代理调用云磁统一账号中心发送手机短信或邮箱验证码（原生内嵌登录用）
// POST /api/app/auth/platform-send-code
func (a *App) platformSendCode(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if a.Platform == nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "账号服务未就绪"})
		return
	}
	var req struct {
		Account string `json:"account"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.JSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求格式错误"})
		return
	}
	kind, account, errMsg := parsePlatformAccount(req.Account)
	if errMsg != "" {
		httpx.JSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": errMsg})
		return
	}

	devCode, err := a.Platform.SendLoginCode(r.Context(), kind, account, clientIPFromRequest(r))
	if err != nil {
		var apiErr *platform.APIError
		if errors.As(err, &apiErr) {
			status := apiErr.Status
			if status < 400 || status >= 600 {
				status = http.StatusBadRequest
			}
			httpx.JSON(w, status, map[string]any{"ok": false, "error": apiErr.Error(), "reason": apiErr.Reason})
			return
		}
		if a.Log != nil {
			a.Log.Error("[platform-auth] send code failed", "kind", kind, "err", err)
		}
		httpx.JSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": "发送验证码失败，请稍后重试"})
		return
	}
	out := map[string]any{"ok": true, "kind": kind}
	if devCode != "" {
		out["devCode"] = devCode
	}
	httpx.JSON(w, http.StatusOK, out)
}

// platformVerifyCode 代理调用云磁统一账号中心校验验证码，并直接签发烽火台会话（原生内嵌登录用）
// POST /api/app/auth/platform-verify-code
func (a *App) platformVerifyCode(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if a.Platform == nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "账号服务未就绪"})
		return
	}
	var req struct {
		Account string `json:"account"`
		Code    string `json:"code"`
		Consent bool   `json:"consent"`
		Next    string `json:"next"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.JSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求格式错误"})
		return
	}
	if !req.Consent {
		httpx.JSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请先阅读并同意隐私政策与服务条款"})
		return
	}
	kind, account, errMsg := parsePlatformAccount(req.Account)
	if errMsg != "" {
		httpx.JSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": errMsg})
		return
	}
	code := strings.TrimSpace(req.Code)
	if len(code) < 4 {
		httpx.JSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请输入验证码"})
		return
	}

	tokens, err := a.Platform.LoginWithCode(r.Context(), kind, account, code, r.UserAgent(), clientIPFromRequest(r))
	if err != nil {
		var apiErr *platform.APIError
		if errors.As(err, &apiErr) {
			status := apiErr.Status
			if status < 400 || status >= 600 {
				status = http.StatusBadRequest
			}
			httpx.JSON(w, status, map[string]any{"ok": false, "error": apiErr.Error(), "reason": apiErr.Reason})
			return
		}
		if a.Log != nil {
			a.Log.Error("[platform-auth] verify code failed", "kind", kind, "err", err)
		}
		httpx.JSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": "登录失败，请稍后重试"})
		return
	}

	member, err := a.resolveOrCreateMemberByToken(r.Context(), tokens.AccessToken)
	if err != nil {
		if a.Log != nil {
			a.Log.Error("[platform-auth] member resolve failed", "err", err)
		}
		httpx.JSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "初始化账号失败，请重试"})
		return
	}

	as, ok := a.Store.(store.AuthIssueStore)
	if !ok {
		httpx.JSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "存储层未就绪"})
		return
	}
	sessToken, err := as.CreateAuthSession(r.Context(), member.ID, r.UserAgent(), store.SessionTTL)
	if err != nil {
		httpx.JSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "签发会话失败"})
		return
	}

	a.setSessionCookie(w, sessToken)

	maxAge := tokens.ExpiresIn
	if maxAge <= 0 {
		maxAge = 86400 * 30
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "beacon_platform_token",
		Value:    tokens.AccessToken,
		Path:     "/",
		MaxAge:   maxAge,
		Secure:   a.Cfg.IsProd(),
		SameSite: http.SameSiteLaxMode,
	})

	dest := "/"
	if strings.HasPrefix(req.Next, "/") && !strings.HasPrefix(req.Next, "//") {
		dest = req.Next
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"redirectTo": dest,
		"member":     member,
	})
}

func fmtAuthorizeURL(issuer, appID, redirectURI, challenge, state string) string {
	q := url.Values{}
	q.Set("client_id", appID)
	q.Set("redirect_uri", redirectURI)
	q.Set("response_type", "code")
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	q.Set("state", state)
	return strings.TrimRight(issuer, "/") + "/authorize?" + q.Encode()
}

// platformOAuthCallback 处理平台 OAuth 2.0 跳回（https://beacon.iyunci.cn/auth/callback）
// GET /auth/callback
func (a *App) platformOAuthCallback(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if a.Platform == nil {
		redirectTo(w, a.siteBase(r)+"/login?err="+url.QueryEscape("账号服务未就绪"))
		return
	}

	code := strings.TrimSpace(r.URL.Query().Get("code"))
	if code == "" {
		errMsg := r.URL.Query().Get("error_description")
		if errMsg == "" {
			errMsg = r.URL.Query().Get("error")
		}
		if errMsg == "" {
			errMsg = "授权被取消或失败"
		}
		redirectTo(w, a.siteBase(r)+"/login?err="+url.QueryEscape(errMsg))
		return
	}

	// 校验 state 防 CSRF（fail-closed），并清理一次性短时 cookie
	gotState := strings.TrimSpace(r.URL.Query().Get("state"))
	sc, err := r.Cookie(oauthStateCookieName)
	a.setShortCookie(w, oauthStateCookieName, "", -1)
	if err != nil || sc == nil || sc.Value == "" || gotState == "" || subtle.ConstantTimeCompare([]byte(sc.Value), []byte(gotState)) != 1 {
		redirectTo(w, a.siteBase(r)+"/login?err="+url.QueryEscape("登录状态校验失败，请重试"))
		return
	}

	// 读取并清理 code_verifier
	var verifier string
	if c, err := r.Cookie(pkceCookieName); err == nil && c != nil {
		verifier = c.Value
		a.setShortCookie(w, pkceCookieName, "", -1)
	}

	redirectURI := a.siteBase(r) + "/auth/callback"
	if a.Cfg.IsProd() {
		redirectURI = "https://beacon.iyunci.cn/auth/callback"
	}

	// 换取平台 access token
	tokens, err := a.Platform.ExchangeCode(r.Context(), code, verifier, redirectURI)
	if err != nil {
		if a.Log != nil {
			a.Log.Error("[platform-auth] code exchange failed", "err", err)
		}
		redirectTo(w, a.siteBase(r)+"/login?err="+url.QueryEscape("换取账号凭证失败，请重试"))
		return
	}

	// 关联或创建本地成员，并签发会话
	member, err := a.resolveOrCreateMemberByToken(r.Context(), tokens.AccessToken)
	if err != nil {
		if a.Log != nil {
			a.Log.Error("[platform-auth] member resolve failed", "err", err)
		}
		redirectTo(w, a.siteBase(r)+"/login?err="+url.QueryEscape("初始化账号失败，请重试"))
		return
	}

	as, ok := a.Store.(store.AuthIssueStore)
	if !ok {
		redirectTo(w, a.siteBase(r)+"/login?err="+url.QueryEscape("存储层未就绪"))
		return
	}

	sessToken, err := as.CreateAuthSession(r.Context(), member.ID, r.UserAgent(), store.SessionTTL)
	if err != nil {
		redirectTo(w, a.siteBase(r)+"/login?err="+url.QueryEscape("签发会话失败"))
		return
	}

	a.setSessionCookie(w, sessToken)

	// 设置平台 token cookie，供前端向统一推送中心登记设备 (POST /v1/msg/devices) 以及在线客服单点免登
	maxAge := tokens.ExpiresIn
	if maxAge <= 0 {
		maxAge = 86400 * 30
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "beacon_platform_token",
		Value:    tokens.AccessToken,
		Path:     "/",
		MaxAge:   maxAge,
		Secure:   a.Cfg.IsProd(),
		SameSite: http.SameSiteLaxMode,
	})

	redirectTo(w, a.siteBase(r)+"/")
}

// platformTokenExchange 允许客户端前端直接通过已有平台 token 换取烽火台会话
// POST /api/app/auth/platform-token
func (a *App) platformTokenExchange(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if a.Platform == nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "platform not initialized"})
		return
	}

	var req struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Token) == "" {
		httpx.JSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "missing token"})
		return
	}

	member, err := a.resolveOrCreateMemberByToken(r.Context(), req.Token)
	if err != nil {
		httpx.JSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	as, ok := a.Store.(store.AuthIssueStore)
	if !ok {
		httpx.JSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "store error"})
		return
	}

	sessToken, err := as.CreateAuthSession(r.Context(), member.ID, r.UserAgent(), store.SessionTTL)
	if err != nil {
		httpx.JSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "create session failed"})
		return
	}

	a.setSessionCookie(w, sessToken)

	http.SetCookie(w, &http.Cookie{
		Name:     "beacon_platform_token",
		Value:    req.Token,
		Path:     "/",
		MaxAge:   86400 * 30,
		Secure:   a.Cfg.IsProd(),
		SameSite: http.SameSiteLaxMode,
	})

	httpx.JSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"member":  member,
		"session": sessToken,
	})
}

// resolveOrCreateMemberByToken 验证平台 token，并在本地匹配或创建成员
func (a *App) resolveOrCreateMemberByToken(ctx context.Context, token string) (*store.MemberRecord, error) {
	claims, err := a.Platform.VerifyToken(ctx, token)
	if err != nil {
		return nil, err
	}

	ms, ok := a.Store.(store.MemberStore)
	if !ok {
		return nil, errors.New("member store unavailable")
	}

	// 1. 按 accountId 精确查找已绑定的成员
	m, err := ms.FindMemberByAccountID(ctx, claims.UID)
	if err != nil {
		return nil, err
	}
	if m != nil {
		return m, nil
	}

	// 2. 查平台个人资料（取手机号与昵称）
	profile, _ := a.Platform.Me(ctx, token)
	phone := ""
	nickname := ""
	if profile != nil {
		phone = profile.Phone
		nickname = profile.Nickname
	}

	// 3. 若有手机号，尝试按手机号关联尚未绑定平台账号的老用户
	if phone != "" {
		if m, err := ms.FindMemberByPhone(ctx, phone); err == nil && m != nil && (m.AccountID == nil || *m.AccountID == "") {
			_ = ms.SetMemberAccountID(ctx, m.ID, claims.UID)
			m.AccountID = &claims.UID
			return m, nil
		}
	}

	// 4. 若有微信，尝试通过开放平台 openid 关联尚未绑定平台账号的老用户
	wxAppID := strings.TrimSpace(os.Getenv("WECHAT_OPEN_APP_ID"))
	if wxAppID == "" {
		wxAppID = "wxe8b1c0114255c3cd"
	}
	if ids, err := a.Platform.FetchUserIdentities(ctx, claims.UID); err == nil {
		for _, id := range ids {
			if id.Provider == "wechat" && id.Extra != nil {
				if openids, ok := id.Extra["openids"].(map[string]any); ok {
					if wxOpenID, ok := openids[wxAppID].(string); ok && wxOpenID != "" {
						if m, err := ms.FindMemberByWechatOpenID(ctx, wxOpenID); err == nil && m != nil && (m.AccountID == nil || *m.AccountID == "") {
							_ = ms.SetMemberAccountID(ctx, m.ID, claims.UID)
							m.AccountID = &claims.UID
							return m, nil
						}
					}
				}
			}
		}
	}

	// 5. 创建新成员与独立租户/工作区/默认创作者账号
	name := nickname
	if name == "" {
		shortUID := claims.UID
		if len(shortUID) > 6 {
			shortUID = shortUID[:6]
		}
		name = "云磁用户" + shortUID
	}

	var phonePtr *string
	if phone != "" {
		phonePtr = &phone
	}

	newMember, err := ms.CreateMemberWithAccountID(ctx, "", name, phonePtr, &claims.UID, "owner")
	if err != nil {
		return nil, err
	}
	return newMember, nil
}

// platformWechatCallbackBridge 将微信开放平台回调通过 Beacon 桥接回统一账号中心。
// 微信开放平台网站应用历史回调域可能绑在 beacon.iyunci.cn，经此 302 跳回 id.iyunci.cn/v1/oauth/wechat/callback。
// GET /v1/oauth/wechat/callback
func (a *App) platformWechatCallbackBridge(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	issuer := "https://id.iyunci.cn"
	if a.Platform != nil && a.Platform.Issuer() != "" {
		issuer = strings.TrimRight(a.Platform.Issuer(), "/")
	}
	target := issuer + "/v1/oauth/wechat/callback"
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, target, http.StatusFound)
}
