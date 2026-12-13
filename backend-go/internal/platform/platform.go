// Package platform：对接云磁统一平台（账号中心 / 支付中心 / 推送中心 / AI 网关，id.iyunci.cn）。
// 严格遵守公司规范（@/Volumes/aiyafun/account/docs/公司规范.md）第 3 节：
// Go 后端必须使用 pkg/accountverify 验平台 access token 与 webhook 签名，aud 必须为 beacon。
package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"iyunci.cn/account/pkg/accountverify"
)

type Config struct {
	Issuer        string
	AppID         string
	AppSecret     string
	WebhookSecret string
}

func LoadConfigFromEnv() Config {
	iss := strings.TrimSpace(os.Getenv("PLATFORM_ISSUER"))
	if iss == "" {
		iss = accountverify.DefaultIssuer
	}
	appID := strings.TrimSpace(os.Getenv("PLATFORM_APP_ID"))
	if appID == "" {
		appID = "beacon"
	}
	return Config{
		Issuer:        iss,
		AppID:         appID,
		AppSecret:     strings.TrimSpace(os.Getenv("PLATFORM_APP_SECRET")),
		WebhookSecret: strings.TrimSpace(os.Getenv("PLATFORM_WEBHOOK_SECRET")),
	}
}

type Client struct {
	issuer        string
	appID         string
	secret        string
	webhookSecret string
	http          *http.Client
	tokens        *accountverify.AccountTokenVerifier
	appCheck      *accountverify.AppCheckVerifier
}

func New(cfg Config, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	issuer := strings.TrimRight(cfg.Issuer, "/")
	if issuer == "" {
		issuer = accountverify.DefaultIssuer
	}
	appID := cfg.AppID
	if appID == "" {
		appID = "beacon"
	}
	vo := accountverify.Options{
		Issuer: issuer,
		AppID:  appID,
		Client: httpClient,
	}
	return &Client{
		issuer:        issuer,
		appID:         appID,
		secret:        cfg.AppSecret,
		webhookSecret: cfg.WebhookSecret,
		http:          httpClient,
		tokens:        accountverify.NewAccountTokenVerifier(vo),
		appCheck:      accountverify.NewAppCheckVerifier(vo),
	}
}

func (c *Client) Issuer() string    { return c.issuer }
func (c *Client) AppID() string     { return c.appID }
func (c *Client) AppSecret() string { return c.secret }

// VerifyToken 验平台 access token：签名 / 过期 / 发行方 / aud = beacon。
func (c *Client) VerifyToken(ctx context.Context, token string) (*accountverify.AccountToken, error) {
	t, err := c.tokens.Verify(ctx, token)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// VerifyWebhook 校验平台推来的事件通知 HMAC-SHA256 签名。
func (c *Client) VerifyWebhook(rawBody []byte, h http.Header) bool {
	return accountverify.VerifyWebhook(c.webhookSecret, rawBody, h)
}

// TokenResponse OAuth 2.0 PKCE 换票结果
type TokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
}

// ExchangeCode 用授权码换取平台 access token。
func (c *Client) ExchangeCode(ctx context.Context, code, codeVerifier, redirectURI string) (*TokenResponse, error) {
	body, _ := json.Marshal(map[string]string{
		"grant_type":    "authorization_code",
		"code":          code,
		"code_verifier": codeVerifier,
		"client_id":     c.appID,
		"redirect_uri":  redirectURI,
	})
	req, err := http.NewRequestWithContext(ctx, "POST", c.issuer+"/v1/oauth/token", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("token exchange failed (%d): %s", res.StatusCode, string(raw))
	}
	var resp struct {
		Code    int           `json:"code"`
		Reason  string        `json:"reason"`
		Message string        `json:"message"`
		Data    TokenResponse `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		// 尝试直接反序列化为 TokenResponse
		var tr TokenResponse
		if err2 := json.Unmarshal(raw, &tr); err2 == nil && tr.AccessToken != "" {
			return &tr, nil
		}
		return nil, err
	}
	if resp.Data.AccessToken != "" {
		return &resp.Data, nil
	}
	return nil, errors.New("missing access_token in platform response")
}

// APIError 表示云磁统一账号平台返回的业务错误（保留 HTTP 状态码、reason 与可读文案）。
type APIError struct {
	Status  int
	Reason  string
	Message string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Reason != "" {
		return e.Reason
	}
	return fmt.Sprintf("platform error (%d)", e.Status)
}

// SendLoginCode 通过云磁统一账号中心发送手机短信或邮箱验证码。
// kind 取 "phone" 或 "email"；clientIP 可选，透传给平台便于按用户限流。
func (c *Client) SendLoginCode(ctx context.Context, kind, account, clientIP string) (string, error) {
	path := "/v1/auth/sms/send"
	payload := map[string]string{"app_id": c.appID, "phone": account}
	if kind == "email" {
		path = "/v1/auth/email/send"
		payload = map[string]string{"app_id": c.appID, "email": account}
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, "POST", c.issuer+path, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if clientIP != "" {
		req.Header.Set("X-Forwarded-For", clientIP)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return "", err
	}
	var resp struct {
		Code    int    `json:"code"`
		Reason  string `json:"reason"`
		Message string `json:"message"`
		Data    struct {
			Code string `json:"code"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &resp)
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		msg := resp.Message
		if msg == "" {
			msg = fmt.Sprintf("发送验证码失败 (%d)", res.StatusCode)
		}
		return "", &APIError{Status: res.StatusCode, Reason: resp.Reason, Message: msg}
	}
	return resp.Data.Code, nil
}

// LoginWithCode 通过云磁统一账号中心验证手机或邮箱验证码，返回平台 access token。
// kind 取 "phone" 或 "email"。
func (c *Client) LoginWithCode(ctx context.Context, kind, account, code, userAgent, clientIP string) (*TokenResponse, error) {
	path := "/v1/auth/login/phone"
	payload := map[string]any{
		"app_id": c.appID,
		"phone":  account,
		"code":   code,
		"device": map[string]string{
			"device_id":   "beacon-web",
			"platform":    "web",
			"device_name": "Beacon Web",
		},
	}
	if kind == "email" {
		path = "/v1/auth/login/email"
		delete(payload, "phone")
		payload["email"] = account
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, "POST", c.issuer+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	if clientIP != "" {
		req.Header.Set("X-Forwarded-For", clientIP)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Code    int           `json:"code"`
		Reason  string        `json:"reason"`
		Message string        `json:"message"`
		Data    TokenResponse `json:"data"`
	}
	_ = json.Unmarshal(raw, &resp)
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		msg := resp.Message
		if msg == "" {
			msg = fmt.Sprintf("登录失败 (%d)", res.StatusCode)
		}
		return nil, &APIError{Status: res.StatusCode, Reason: resp.Reason, Message: msg}
	}
	if resp.Data.AccessToken == "" {
		return nil, errors.New("missing access_token in platform response")
	}
	return &resp.Data, nil
}

// UserProfile /v1/me 返回的个人资料
type UserProfile struct {
	UID       string `json:"uid"`
	Phone     string `json:"phone"`
	Nickname  string `json:"nickname"`
	AvatarURL string `json:"avatarUrl"`
}

// Me 获取用户在平台的资料
func (c *Client) Me(ctx context.Context, userToken string) (*UserProfile, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", c.issuer+"/v1/me", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+userToken)
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch me failed (%d): %s", res.StatusCode, string(raw))
	}
	var resp struct {
		Data struct {
			UID        string `json:"uid"`
			Nickname   string `json:"nickname"`
			AvatarURL  string `json:"avatarUrl"`
			Identities []struct {
				Provider string `json:"provider"`
				Subject  string `json:"subject"`
			} `json:"identities"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	up := &UserProfile{
		UID:       resp.Data.UID,
		Nickname:  resp.Data.Nickname,
		AvatarURL: resp.Data.AvatarURL,
	}
	for _, id := range resp.Data.Identities {
		if id.Provider == "phone" {
			up.Phone = id.Subject
			break
		}
	}
	return up, nil
}

// UserIdentity 是平台 GET /v1/apps/:app_id/users/:uid/identities 返回的用户绑定的真实身份
type UserIdentity struct {
	Provider string         `json:"provider"`
	Subject  string         `json:"subject"`
	Extra    map[string]any `json:"extra"`
}

// FetchUserIdentities 查询用户绑定的身份原值（手机号 / 微信 unionid+openids / Apple sub），仅用于老账号匹配关联
func (c *Client) FetchUserIdentities(ctx context.Context, uid string) ([]UserIdentity, error) {
	u := strings.TrimRight(c.issuer, "/") + "/v1/apps/" + url.PathEscape(c.appID) + "/users/" + url.PathEscape(uid) + "/identities"
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-App-Secret", c.secret)
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch identities failed (%d): %s", res.StatusCode, string(raw))
	}
	var resp struct {
		Data []UserIdentity `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

// ReportPaidUsage 上报用户使用不走 AI 网关的付费功能（用于平台退款时判断「用没用过」）
func (c *Client) ReportPaidUsage(ctx context.Context, uid string) error {
	if c == nil || c.secret == "" || uid == "" {
		return nil
	}
	u := strings.TrimRight(c.issuer, "/") + "/v1/pay/apps/" + url.PathEscape(c.appID) + "/usage"
	bodyBytes, _ := json.Marshal(map[string]any{"uid": uid})
	req, err := http.NewRequestWithContext(ctx, "POST", u, bytes.NewReader(bodyBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-App-Secret", c.secret)
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return nil
}

// SendTransactionalPush 向平台推送中心投递事务类设备推送（热点突发、选题提醒等）
func (c *Client) SendTransactionalPush(ctx context.Context, uid, title, body string, data map[string]any, dedupKey string) error {
	if c == nil || c.secret == "" || uid == "" {
		return nil
	}
	u := strings.TrimRight(c.issuer, "/") + "/v1/msg/apps/" + url.PathEscape(c.appID) + "/push"
	payload := map[string]any{
		"uid":   uid,
		"kind":  "transactional",
		"title": title,
		"body":  body,
		"data":  data,
	}
	if dedupKey != "" {
		payload["dedup_key"] = dedupKey
	}
	bodyBytes, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, "POST", u, bytes.NewReader(bodyBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-App-Secret", c.secret)
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return nil
}
