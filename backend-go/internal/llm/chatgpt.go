package llm

// ChatGPT 订阅渠道执行层（轮20-3）：对位 TS lib/llm/chatgpt/{channel,auth,provider}.ts。
// 渠道行 apiKey 里放的不是 Key，是信封加密后的 {v:1,tokens,effort}；调用走 Codex Responses
// （stream:true + store:false、chatgpt-account-id 头、input_image 图片输入），令牌过期先刷新、
// 401 刷新一次再试，刷新后经 OnTokens 回写。绝不把订阅令牌当普通 API Key 用。
// 本文件只做协议与解析：端点可注入（测试用假服务器），生产调用方负责解密与闸门。

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	ChatGPTClientID     = "app_EMoamEEZ73f0CkXaXp7hrann"
	ChatGPTAuthBase     = "https://auth.openai.com"
	ChatGPTCodexBase    = "https://chatgpt.com/backend-api/codex"
	DefaultChatGPTModel = "gpt-6-astra"
	chatgptJSONNudge    = "只输出合法的 JSON 本身，不要用 markdown 代码块（```）包裹，也不要任何解释性文字。"
)

// ChatGPTTokens 对位 TS ChatgptTokens（时间皆为毫秒）。
type ChatGPTTokens struct {
	Access      string `json:"access"`
	Refresh     string `json:"refresh"`
	IDToken     string `json:"idToken,omitempty"`
	AccountID   string `json:"accountId"`
	Email       string `json:"email,omitempty"`
	Plan        string `json:"plan,omitempty"`
	ExpiresAt   int64  `json:"expiresAt"`
	LastRefresh int64  `json:"lastRefresh"`
}

// ChatGPTSecret 对位 channel.ts Secret 信封。
type ChatGPTSecret struct {
	V      int           `json:"v"`
	Tokens ChatGPTTokens `json:"tokens"`
	Effort string        `json:"effort,omitempty"`
}

// ParseChatGPTSecret 解析解密后的信封原文；形状不对即报错（调用方如实提示重新登录，不拿它硬调）。
func ParseChatGPTSecret(decrypted string) (*ChatGPTSecret, error) {
	var s ChatGPTSecret
	if err := json.Unmarshal([]byte(decrypted), &s); err != nil {
		return nil, fmt.Errorf("chatgpt secret: 信封解析失败")
	}
	if s.V != 1 || s.Tokens.Access == "" || s.Tokens.Refresh == "" || s.Tokens.AccountID == "" {
		return nil, fmt.Errorf("chatgpt secret: 信封缺字段（需重新登录）")
	}
	if s.Effort == "" {
		s.Effort = "medium"
	}
	return &s, nil
}

// ChatGPTTokensNeedRefresh 对位 chatgptTokensNeedRefresh：到期前 5 分钟，或未知到期且 8 天未刷。
func ChatGPTTokensNeedRefresh(t ChatGPTTokens, nowMs int64) bool {
	if t.ExpiresAt > 0 {
		return t.ExpiresAt-nowMs < 5*60_000
	}
	return nowMs-t.LastRefresh > 8*24*3_600_000
}

// ChatGPTAuthError 终态错误（登录失效，须重新登录），对位 TS ChatgptAuthError.terminal。
type ChatGPTAuthError struct {
	Msg      string
	Terminal bool
}

func (e *ChatGPTAuthError) Error() string { return e.Msg }

// ChatGPTClient 订阅执行客户端。AuthBase/CodexBase 可注入假服务器；OnTokens 刷新后回调回写。
type ChatGPTClient struct {
	Model     string
	Effort    string
	Tokens    ChatGPTTokens
	AuthBase  string
	CodexBase string
	HTTP      *http.Client
	OnTokens  func(ChatGPTTokens)
}

func (c *ChatGPTClient) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 120 * time.Second}
}

func (c *ChatGPTClient) authBase() string {
	if c.AuthBase != "" {
		return strings.TrimRight(c.AuthBase, "/")
	}
	return ChatGPTAuthBase
}

func (c *ChatGPTClient) codexBase() string {
	if c.CodexBase != "" {
		return strings.TrimRight(c.CodexBase, "/")
	}
	return ChatGPTCodexBase
}

// Refresh 用 refresh token 换新令牌（JSON 口径照 Codex CLI）；4xx 为终态失效。
func (c *ChatGPTClient) Refresh(ctx context.Context) error {
	body, _ := json.Marshal(map[string]any{
		"client_id": ChatGPTClientID, "grant_type": "refresh_token",
		"refresh_token": c.Tokens.Refresh, "scope": "openid profile email",
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.authBase()+"/oauth/token", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail := strings.TrimSpace(string(data))
		if len([]rune(detail)) > 160 {
			detail = string([]rune(detail)[:160])
		}
		if resp.StatusCode >= 400 && resp.StatusCode < 500 {
			return &ChatGPTAuthError{Msg: "ChatGPT 登录已失效（" + detail + "），请到「接入与密钥」重新登录", Terminal: true}
		}
		return &ChatGPTAuthError{Msg: fmt.Sprintf("刷新 ChatGPT 登录失败（HTTP %d）：%s", resp.StatusCode, detail)}
	}
	var raw struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(data, &raw); err != nil || raw.AccessToken == "" {
		return &ChatGPTAuthError{Msg: "ChatGPT 刷新响应无 access token"}
	}
	now := time.Now().UnixMilli()
	c.Tokens.Access = raw.AccessToken
	if raw.RefreshToken != "" {
		c.Tokens.Refresh = raw.RefreshToken
	}
	if raw.ExpiresIn > 0 {
		c.Tokens.ExpiresAt = now + raw.ExpiresIn*1000
	}
	c.Tokens.LastRefresh = now
	if c.OnTokens != nil {
		c.OnTokens(c.Tokens)
	}
	return nil
}

func (c *ChatGPTClient) headers() map[string]string {
	return map[string]string{
		"Authorization":      "Bearer " + c.Tokens.Access,
		"chatgpt-account-id": c.Tokens.AccountID,
		"OpenAI-Beta":        "responses=experimental",
		"originator":         "beacon",
		"Accept":             "text/event-stream",
		"Content-Type":       "application/json",
	}
}

// CompleteVision 看图一次：system 进 instructions，用户文本+图片进 input（input_image）。
// jsonMode 时追加 JSON 约束句（对位 toResponsesInput 的 JSON_NUDGE）。
func (c *ChatGPTClient) CompleteVision(ctx context.Context, system, userText, imageDataURI string, jsonMode bool) (Result, error) {
	if ChatGPTTokensNeedRefresh(c.Tokens, time.Now().UnixMilli()) {
		if err := c.Refresh(ctx); err != nil {
			if ae, ok := err.(*ChatGPTAuthError); ok && ae.Terminal {
				return Result{}, err
			}
			// 非终态刷新失败：拿旧令牌试一次（TS 同口径）
		}
	}
	instructions := strings.TrimSpace(system)
	if jsonMode {
		instructions += "\n\n" + chatgptJSONNudge
	}
	if instructions == "" {
		instructions = "你是一个乐于助人的助手。"
	}
	content := []map[string]any{{"type": "input_text", "text": userText}}
	if imageDataURI != "" {
		content = append(content, map[string]any{"type": "input_image", "image_url": imageDataURI, "detail": "auto"})
	}
	effort := c.Effort
	if effort == "" {
		effort = "medium"
	}
	model := c.Model
	if model == "" {
		model = DefaultChatGPTModel
	}
	body := map[string]any{
		"model": model, "instructions": instructions,
		"input":     []map[string]any{{"type": "message", "role": "user", "content": content}},
		"reasoning": map[string]any{"effort": effort, "summary": "auto"},
		"store":     false, "stream": true,
		"include": []string{"reasoning.encrypted_content"},
	}
	text, usage, usedModel, err := c.sendResponses(ctx, body)
	if err != nil {
		if he, ok := err.(*HTTPError); ok && he.Status == 401 {
			if rerr := c.Refresh(ctx); rerr != nil {
				return Result{}, rerr
			}
			text, usage, usedModel, err = c.sendResponses(ctx, body)
		}
	}
	if err != nil {
		return Result{}, err
	}
	if usedModel == "" {
		usedModel = model
	}
	return Result{Text: text, Provider: "chatgpt-subscription", Model: usedModel, Usage: usage}, nil
}

func (c *ChatGPTClient) sendResponses(ctx context.Context, body map[string]any) (string, Usage, string, error) {
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.codexBase()+"/responses", bytes.NewReader(raw))
	if err != nil {
		return "", Usage{}, "", err
	}
	for k, v := range c.headers() {
		req.Header.Set(k, v)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return "", Usage{}, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail := readErrDetail(resp)
		if resp.StatusCode == 401 {
			return "", Usage{}, "", &HTTPError{Status: 401, Detail: detail}
		}
		if resp.StatusCode == 429 || strings.Contains(strings.ToLower(detail), "usage_limit") || strings.Contains(strings.ToLower(detail), "rate_limit") {
			return "", Usage{}, "", fmt.Errorf("ChatGPT 订阅的用量额度用完了（%s）——等额度恢复，或在「接入与密钥」换一条渠道", detail)
		}
		return "", Usage{}, "", &HTTPError{Status: resp.StatusCode, Detail: detail}
	}
	// SSE 累积（对位 provider.ts feedResponsesEvent 的文本路径）。
	var text strings.Builder
	var fromDelta strings.Builder
	usage := Usage{}
	model := ""
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var ev map[string]any
		if json.Unmarshal([]byte(payload), &ev) != nil {
			continue
		}
		switch ev["type"] {
		case "response.output_text.delta":
			if d, ok := ev["delta"].(string); ok {
				fromDelta.WriteString(d)
			}
		case "response.output_item.done":
			if fromDelta.Len() == 0 {
				if item, ok := ev["item"].(map[string]any); ok && item["type"] == "message" {
					if contents, ok := item["content"].([]any); ok {
						for _, cv := range contents {
							if cm, ok := cv.(map[string]any); ok && cm["type"] == "output_text" {
								if t, ok := cm["text"].(string); ok {
									text.WriteString(t)
								}
							}
						}
					}
				}
			}
		case "response.completed", "response.done", "response.incomplete":
			if r, ok := ev["response"].(map[string]any); ok {
				if m, ok := r["model"].(string); ok {
					model = m
				}
				if u, ok := r["usage"].(map[string]any); ok {
					if v, ok := u["input_tokens"].(float64); ok {
						usage.PromptTokens = int(v)
					}
					if v, ok := u["output_tokens"].(float64); ok {
						usage.CompletionTokens = int(v)
					}
				}
			}
		}
	}
	out := fromDelta.String()
	if out == "" {
		out = text.String()
	}
	out = strings.TrimSpace(out)
	if out == "" {
		return "", usage, model, fmt.Errorf("chatgpt responses: 空回复")
	}
	return out, usage, model, nil
}
