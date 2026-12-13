package bot

// 三平台主动发送客户端（对位 lib/bot/feishu.ts / dingtalk.ts / wecom.ts 的发送面）。
// 只完成请求构造、签名与错误映射；**真发送待联调**——生产接线默认仍用
// NotMigratedSender，只有显式组装了凭据与客户端时才走这里（测试以 httptest 验全链）。
// BaseURL 可注入：生产恒为各平台官方域名，测试指向 httptest 服务器。

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// SendResult 对位 TS SendResult。
type SendResult struct {
	OK        bool
	MessageID string
	Error     string
}

type httpDoer interface {
	Do(*http.Request) (*http.Response, error)
}

type baseClient struct {
	Base string
	HTTP httpDoer
}

func (c baseClient) doer() httpDoer {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func (c baseClient) postJSON(ctx context.Context, rawURL string, headers map[string]string, body any) (int, map[string]any, error) {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(b))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := c.doer().Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	out := map[string]any{}
	_ = json.Unmarshal(data, &out)
	return res.StatusCode, out, nil
}

func (c baseClient) getJSON(ctx context.Context, rawURL string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	res, err := c.doer().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	out := map[string]any{}
	_ = json.Unmarshal(data, &out)
	return out, nil
}

func strOf(m map[string]any, k string) string {
	if v, ok := m[k].(string); ok {
		return v
	}
	return ""
}
func numOf(m map[string]any, k string) float64 {
	if v, ok := m[k].(float64); ok {
		return v
	}
	return 0
}

// ── 飞书 ──

type FeishuClient struct{ baseClient }

func NewFeishuClient(base string, doer httpDoer) *FeishuClient {
	if base == "" {
		base = "https://open.feishu.cn"
	}
	return &FeishuClient{baseClient{Base: strings.TrimRight(base, "/"), HTTP: doer}}
}

// TenantAccessToken 取 tenant_access_token（失败带飞书原文 msg+code）。
func (c *FeishuClient) TenantAccessToken(ctx context.Context, appID, appSecret string) (string, string) {
	_, jsonBody, err := c.postJSON(ctx, c.Base+"/open-apis/auth/v3/tenant_access_token/internal", nil, map[string]any{
		"app_id": appID, "app_secret": appSecret,
	})
	if err != nil {
		return "", err.Error()
	}
	if tok := strOf(jsonBody, "tenant_access_token"); tok != "" {
		return tok, ""
	}
	if msg := strOf(jsonBody, "msg"); msg != "" {
		return "", fmt.Sprintf("%s（code %v）", msg, jsonBody["code"])
	}
	return "", "飞书未返回 token"
}

// ReplyText 回复文本到会话（msg_type=text、content 为转义后的 JSON 串，与 TS 一致）。
func (c *FeishuClient) ReplyText(ctx context.Context, token, chatID, text string) SendResult {
	content, _ := json.Marshal(map[string]string{"text": text})
	status, jsonBody, err := c.postJSON(ctx, c.Base+"/open-apis/im/v1/messages?receive_id_type=chat_id",
		map[string]string{"Authorization": "Bearer " + token},
		map[string]any{"receive_id": chatID, "msg_type": "text", "content": string(content)})
	if err != nil {
		return SendResult{Error: err.Error()}
	}
	if status == 200 && numOf(jsonBody, "code") == 0 {
		msgID := ""
		if data, ok := jsonBody["data"].(map[string]any); ok {
			msgID = strOf(data, "message_id")
		}
		return SendResult{OK: true, MessageID: msgID}
	}
	if msg := strOf(jsonBody, "msg"); msg != "" {
		return SendResult{Error: msg}
	}
	return SendResult{Error: fmt.Sprintf("HTTP %d", status)}
}

// ListChats 群列表（GET /open-apis/im/v1/chats，需 tenant token）。
func (c *FeishuClient) ListChats(ctx context.Context, token string) ([]map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Base+"/open-apis/im/v1/chats?page_size=50", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := c.doer().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var jsonBody map[string]any
	_ = json.Unmarshal(data, &jsonBody)
	if res.StatusCode != 200 || numOf(jsonBody, "code") != 0 {
		return nil, fmt.Errorf("feishu chats: %v", jsonBody["msg"])
	}
	dmap, _ := jsonBody["data"].(map[string]any)
	items, _ := dmap["items"].([]any)
	out := []map[string]any{}
	for _, it := range items {
		if m, ok := it.(map[string]any); ok {
			out = append(out, map[string]any{"chatId": m["chat_id"], "name": m["name"]})
		}
	}
	return out, nil
}

// FeishuWebhookSign 飞书自定义机器人加签：base64(hmac-sha256(key=timestamp+"\n"+secret, msg=""))。
// 与 TS feishuWebhookBody 的 sign 口径一致（string_to_sign 为空串、key 为 ts+换行+secret）。
func FeishuWebhookSign(timestamp int64, secret string) string {
	key := fmt.Sprintf("%d\n%s", timestamp, secret)
	mac := hmac.New(sha256.New, []byte(key))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// ── 钉钉 ──

type DingtalkClient struct{ baseClient }

func NewDingtalkClient(base, oapiBase string, doer httpDoer) *DingtalkClient {
	if base == "" {
		base = "https://api.dingtalk.com"
	}
	c := &DingtalkClient{baseClient{Base: strings.TrimRight(base, "/"), HTTP: doer}}
	if oapiBase != "" {
		c.Base = strings.TrimRight(base, "/")
		_ = oapiBase
	}
	return c
}

// AccessToken 旧版 gettoken（appkey/appsecret 走 query）。
func (c *DingtalkClient) AccessToken(ctx context.Context, appKey, appSecret string) (string, string) {
	u := "https://oapi.dingtalk.com/gettoken?appkey=" + url.QueryEscape(appKey) + "&appsecret=" + url.QueryEscape(appSecret)
	if strings.HasPrefix(c.Base, "http://") || strings.Contains(c.Base, "127.0.0.1") {
		u = c.Base + "/gettoken?appkey=" + url.QueryEscape(appKey) + "&appsecret=" + url.QueryEscape(appSecret)
	}
	data, err := c.getJSON(ctx, u)
	if err != nil {
		return "", err.Error()
	}
	if code := numOf(data, "errcode"); code != 0 {
		return "", strOf(data, "errmsg")
	}
	return strOf(data, "access_token"), ""
}

// SendToConversation 定点发会话：cid 前缀=群聊，其余=单聊（与 TS 一致）。
func (c *DingtalkClient) SendToConversation(ctx context.Context, accessToken, robotCode, chatID, text string) SendResult {
	isGroup := strings.HasPrefix(chatID, "cid")
	path := "/v1.0/robot/oToMessages/batchSend"
	msgParam, _ := json.Marshal(map[string]string{"content": text})
	var body map[string]any
	if isGroup {
		path = "/v1.0/robot/groupMessages/send"
		body = map[string]any{"robotCode": robotCode, "openConversationId": chatID, "msgKey": "sampleText", "msgParam": string(msgParam)}
	} else {
		body = map[string]any{"robotCode": robotCode, "userIds": []string{chatID}, "msgKey": "sampleText", "msgParam": string(msgParam)}
	}
	status, data, err := c.postJSON(ctx, c.Base+path, map[string]string{"x-acs-dingtalk-access-token": accessToken}, body)
	if err != nil {
		return SendResult{Error: err.Error()}
	}
	if status < 200 || status >= 300 {
		msg := fmt.Sprintf("钉钉机器人发送失败 HTTP %d", status)
		if code := strOf(data, "code"); code != "" {
			msg += " " + code
		}
		if m := strOf(data, "message"); m != "" {
			msg += ": " + m
		}
		return SendResult{Error: msg}
	}
	return SendResult{OK: true}
}

// ReplyViaSession sessionWebhook 回复（入站带回的临时 webhook）。
func (c *DingtalkClient) ReplyViaSession(ctx context.Context, sessionWebhook, text string) SendResult {
	if sessionWebhook == "" {
		return SendResult{Error: "无 sessionWebhook"}
	}
	status, _, err := c.postJSON(ctx, sessionWebhook, nil, map[string]any{
		"msgtype": "text", "text": map[string]string{"content": text},
	})
	if err != nil {
		return SendResult{Error: err.Error()}
	}
	if status != 200 {
		return SendResult{Error: fmt.Sprintf("HTTP %d", status)}
	}
	return SendResult{OK: true}
}

// DingtalkWebhookSignURL 钉钉自定义机器人加签 URL（timestamp+sign 拼 query）。
func DingtalkWebhookSignURL(rawURL, secret string, timestampMs int64) string {
	if secret == "" {
		return rawURL
	}
	stringToSign := fmt.Sprintf("%d\n%s", timestampMs, secret)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(stringToSign))
	sign := url.QueryEscape(base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	sep := "?"
	if strings.Contains(rawURL, "?") {
		sep = "&"
	}
	return fmt.Sprintf("%s%stimestamp=%d&sign=%s", rawURL, sep, timestampMs, sign)
}

// ── 企业微信 ──

type WecomClient struct{ baseClient }

func NewWecomClient(base string, doer httpDoer) *WecomClient {
	if base == "" {
		base = "https://qyapi.weixin.qq.com"
	}
	return &WecomClient{baseClient{Base: strings.TrimRight(base, "/"), HTTP: doer}}
}

// AccessToken 取企微 access_token。
func (c *WecomClient) AccessToken(ctx context.Context, corpID, secret string) (string, string) {
	u := c.Base + "/cgi-bin/gettoken?corpid=" + url.QueryEscape(corpID) + "&corpsecret=" + url.QueryEscape(secret)
	data, err := c.getJSON(ctx, u)
	if err != nil {
		return "", err.Error()
	}
	if code := numOf(data, "errcode"); code != 0 {
		return "", fmt.Sprintf("%v: %s", data["errcode"], strOf(data, "errmsg"))
	}
	return strOf(data, "access_token"), ""
}

// SendAppText 应用消息发文本（默认 touser=@all，定向回复请用 SendAppTextTo）。
func (c *WecomClient) SendAppText(ctx context.Context, token, agentID, text string) SendResult {
	return c.SendAppTextTo(ctx, token, agentID, "@all", text)
}

// SendAppTextTo 定向发给指定企微用户（toUser 为空时才兜底 @all，避免群发骚扰全公司）。
func (c *WecomClient) SendAppTextTo(ctx context.Context, token, agentID, toUser, text string) SendResult {
	target := strings.TrimSpace(toUser)
	if target == "" {
		target = "@all"
	}
	agent, _ := strconv.Atoi(agentID)
	status, data, err := c.postJSON(ctx, c.Base+"/cgi-bin/message/send?access_token="+url.QueryEscape(token), nil, map[string]any{
		"touser": target, "msgtype": "text", "agentid": agent,
		"text": map[string]string{"content": text},
	})
	if err != nil {
		return SendResult{Error: err.Error()}
	}
	if code := numOf(data, "errcode"); code != 0 {
		return SendResult{Error: fmt.Sprintf("企微应用消息失败 %v: %s", data["errcode"], strOf(data, "errmsg"))}
	}
	if status != 200 {
		return SendResult{Error: fmt.Sprintf("HTTP %d", status)}
	}
	return SendResult{OK: true}
}

// ── ReplySender 适配：按集成凭据选平台客户端发送 ─────────────────────────

// SendCredentials 一个集成的发送凭据（api 层从解密 secrets 组装）。
type SendCredentials struct {
	Provider, AppID, AppSecret, CorpID, AgentID, SessionWebhook string
}

// CredentialLookup 按 integrationID 取发送凭据；ok=false 表示未配置。
type CredentialLookup func(ctx context.Context, integrationID string) (SendCredentials, bool)

// PlatformSender 三平台发送适配：凭据未就位回 ErrSendNotMigrated（如实未迁），
// 真发送待真机联调；契约测试以 httptest BaseURL 验证请求构造。
type PlatformSender struct {
	Feishu   *FeishuClient
	Dingtalk *DingtalkClient
	Wecom    *WecomClient
	Lookup   CredentialLookup
}

func (s *PlatformSender) feishu() *FeishuClient {
	if s.Feishu != nil {
		return s.Feishu
	}
	return NewFeishuClient("", nil)
}
func (s *PlatformSender) dingtalk() *DingtalkClient {
	if s.Dingtalk != nil {
		return s.Dingtalk
	}
	return NewDingtalkClient("", "", nil)
}
func (s *PlatformSender) wecom() *WecomClient {
	if s.Wecom != nil {
		return s.Wecom
	}
	return NewWecomClient("", nil)
}

// Send 按 provider 发送一条文本。
func (s *PlatformSender) Send(ctx context.Context, key ChatKey, text string) error {
	if s.Lookup == nil {
		return ErrSendNotMigrated
	}
	creds, ok := s.Lookup(ctx, key.IntegrationID)
	if !ok {
		return ErrSendNotMigrated
	}
	switch creds.Provider {
	case "feishu":
		token, errText := s.feishu().TenantAccessToken(ctx, creds.AppID, creds.AppSecret)
		if errText != "" {
			return errors.New(errText)
		}
		res := s.feishu().ReplyText(ctx, token, key.ChatID, text)
		if !res.OK {
			return errors.New(res.Error)
		}
		return nil
	case "dingtalk":
		if creds.SessionWebhook != "" {
			res := s.dingtalk().ReplyViaSession(ctx, creds.SessionWebhook, text)
			if !res.OK {
				return errors.New(res.Error)
			}
			return nil
		}
		token, errText := s.dingtalk().AccessToken(ctx, creds.AppID, creds.AppSecret)
		if errText != "" {
			return errors.New(errText)
		}
		res := s.dingtalk().SendToConversation(ctx, token, creds.AppID, key.ChatID, text)
		if !res.OK {
			return errors.New(res.Error)
		}
		return nil
	case "wecom":
		token, errText := s.wecom().AccessToken(ctx, creds.CorpID, creds.AppSecret)
		if errText != "" {
			return errors.New(errText)
		}
		res := s.wecom().SendAppTextTo(ctx, token, creds.AgentID, key.ChatID, text)
		if !res.OK {
			return errors.New(res.Error)
		}
		return nil
	}
	return ErrSendNotMigrated
}
