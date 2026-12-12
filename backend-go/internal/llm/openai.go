package llm

// OpenAI 兼容客户端：对位 TS lib/llm/openai-compatible.ts 的可迁面。
// 协议要点（逐条对位）：POST {base}/chat/completions（base 已带后缀不重复拼）；
// Authorization: Bearer <key>；json 模式 response_format 首选，400 且报文明确提
// response_format 才去字段重试一次、成功才把端点记入 noNativeJson（防毒化）；
// 降级路补 JSON_NUDGE 系统提示；stripThinking 剥成对 think 标签、stripJsonFences
// 剥代码围栏；工具调用丢无名条目；complete 默认 30s、stream 默认 60s 超时。
// 本文件只实现协议，不持有任何真实密钥——key 由 resolver 注入。

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

const JSONNudge = "只输出合法的 JSON 本身，不要用 markdown 代码块（```）包裹，也不要任何解释性文字。"

// HTTPError 是上游非 2xx 的结构化错误（对位 TS `LLM 调用失败 <status>: <detail 前200>`）。
type HTTPError struct {
	Status int
	Detail string
}

func (e *HTTPError) Error() string { return fmt.Sprintf("LLM 调用失败 %d: %s", e.Status, e.Detail) }

var (
	noNativeJSONMu sync.Mutex
	noNativeJSON   = map[string]bool{}
)

// OpenAIClient 是一个 OpenAI 兼容端点（baseURL/apiKey/model 三元组）。
type OpenAIClient struct {
	Name    string // provider 展示名（回填 Result.Provider）
	Model   string
	BaseURL string
	APIKey  string
	HTTP    *http.Client // nil = http.DefaultClient
	// UseResponses 表示 vendor=chatgpt 渠道：走 /responses 而非 /chat/completions。
	UseResponses bool
	// Headers 包含自定义请求头（例如平台网关要求的 X-App-Id, X-App-Secret, X-AI-Feature, X-Uid 等）。
	Headers map[string]string
}

func (c *OpenAIClient) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func (c *OpenAIClient) endpoint() string {
	b := strings.TrimRight(c.BaseURL, "/")
	if strings.HasSuffix(b, "/chat/completions") {
		return b
	}
	return b + "/chat/completions"
}

type wireMessage struct {
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content,omitempty"`
	ToolCallID string          `json:"tool_call_id,omitempty"`
	ToolCalls  []wireToolCall  `json:"tool_calls,omitempty"`
}

type wireToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// ToWire 把内部消息转线格式：带图 user 消息拼 text+image_url 分片，同时保留 tool_calls 与 tool_call_id。
func ToWire(ms []Message) []wireMessage {
	out := make([]wireMessage, 0, len(ms))
	for _, m := range ms {
		w := wireMessage{Role: m.Role, ToolCallID: m.ToolCallID}
		if len(m.ToolCalls) > 0 {
			w.ToolCalls = make([]wireToolCall, 0, len(m.ToolCalls))
			for _, tc := range m.ToolCalls {
				var wt wireToolCall
				wt.ID = tc.ID
				wt.Type = "function"
				wt.Function.Name = tc.Name
				wt.Function.Arguments = tc.Arguments
				w.ToolCalls = append(w.ToolCalls, wt)
			}
		}
		if len(m.Images) > 0 {
			parts := []any{map[string]any{"type": "text", "text": m.Content}}
			for _, img := range m.Images {
				parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": img}})
			}
			b, _ := json.Marshal(parts)
			w.Content = b
		} else if !(m.Role == "assistant" && len(m.ToolCalls) > 0 && m.Content == "") {
			b, _ := json.Marshal(m.Content)
			w.Content = b
		}
		out = append(out, w)
	}
	return out
}

func (c *OpenAIClient) post(ctx context.Context, msgs []Message, temp float64, nativeJSON, stream bool, tools []ToolDef, timeout time.Duration) (*http.Response, error) {
	if timeout <= 0 {
		if stream {
			timeout = 60 * time.Second
		} else {
			timeout = 30 * time.Second
		}
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	_ = cancel // 响应体读完前不能 cancel；由调用方读毕关闭。超时由 ctx 传播到 body 读取。
	body := map[string]any{
		"model":    c.Model,
		"messages": ToWire(msgs),
		"stream":   stream,
	}
	if temp != 0 {
		body["temperature"] = temp
	}
	if nativeJSON {
		body["response_format"] = map[string]any{"type": "json_object"}
	}
	if len(tools) > 0 {
		ts := make([]any, 0, len(tools))
		for _, t := range tools {
			params := t.Parameters
			if len(params) == 0 {
				params = json.RawMessage(`{"type":"object","properties":{}}`)
			}
			ts = append(ts, map[string]any{"type": "function", "function": map[string]any{
				"name": t.Name, "description": t.Description, "parameters": params,
			}})
		}
		body["tools"] = ts
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(cctx, http.MethodPost, c.endpoint(), bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	for k, v := range c.Headers {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	return c.httpClient().Do(req)
}

func readErrDetail(resp *http.Response) string {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	d := strings.TrimSpace(string(b))
	if len(d) > 200 {
		d = d[:200]
	}
	return d
}

// Complete 满足 Upstream（只要文本）。
func (c *OpenAIClient) Complete(ctx context.Context, req Request) (string, error) {
	r, err := c.CompleteFull(ctx, req)
	if err != nil {
		return "", err
	}
	return r.Text, nil
}

// CompleteFull 整段完成：对位 TS complete 的 response_format 降级重试与结果整形。
func (c *OpenAIClient) CompleteFull(ctx context.Context, req Request) (Result, error) {
	if c.UseResponses {
		r, err := c.completeResponses(ctx, req)
		if err == nil {
			r.Provider = c.Name
		}
		return r, err
	}
	temp := req.Temperature
	capKey := c.BaseURL + "::" + c.Model
	noNativeJSONMu.Lock()
	knownNoNative := noNativeJSON[capKey]
	noNativeJSONMu.Unlock()
	useNative := req.JSON && !knownNoNative

	// 降级路消息 = 原消息前补一条 JSON_NUDGE 系统提示（与 TS degradedMessages 一致）。
	degradedMsgs := req.Messages
	if req.JSON {
		degradedMsgs = make([]Message, 0, len(req.Messages)+1)
		degradedMsgs = append(degradedMsgs, Message{Role: "system", Content: JSONNudge})
		degradedMsgs = append(degradedMsgs, req.Messages...)
	}
	firstMsgs := req.Messages
	if req.JSON && !useNative {
		firstMsgs = degradedMsgs
	}
	timeout := time.Duration(req.TimeoutMS) * time.Millisecond
	resp, err := c.post(ctx, firstMsgs, temp, useNative, false, req.Tools, timeout)
	if err != nil {
		return Result{}, err
	}
	if !respOK(resp) && useNative && resp.StatusCode == 400 {
		detail := readErrDetail(resp)
		resp.Body.Close()
		if regexp.MustCompile(`(?i)response_format`).MatchString(detail) {
			retry, rerr := c.post(ctx, degradedMsgs, temp, false, false, req.Tools, timeout)
			if rerr != nil {
				return Result{}, rerr
			}
			if respOK(retry) {
				noNativeJSONMu.Lock()
				noNativeJSON[capKey] = true // 仅重试成功才记忆（防毒化，与 TS 一致）
				noNativeJSONMu.Unlock()
				resp = retry
			} else {
				d2 := readErrDetail(retry)
				retry.Body.Close()
				_ = d2
				return Result{}, &HTTPError{Status: 400, Detail: detail}
			}
		} else {
			return Result{}, &HTTPError{Status: 400, Detail: detail}
		}
	}
	if !respOK(resp) {
		detail := readErrDetail(resp)
		resp.Body.Close()
		return Result{}, &HTTPError{Status: resp.StatusCode, Detail: detail}
	}
	defer resp.Body.Close()
	var data struct {
		Choices []struct {
			Message struct {
				Content   string `json:"content"`
				ToolCalls []struct {
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return Result{}, fmt.Errorf("LLM 响应解析失败: %w", err)
	}
	res := Result{Provider: c.Name, Model: c.Model, Usage: Usage{
		PromptTokens: data.Usage.PromptTokens, CompletionTokens: data.Usage.CompletionTokens,
	}}
	if len(data.Choices) > 0 {
		m := data.Choices[0].Message
		text := StripThinking(m.Content)
		if req.JSON {
			text = StripJSONFences(text)
		}
		res.Text = text
		for i, tc := range m.ToolCalls {
			if tc.Function.Name == "" {
				continue // 无名调用丢弃（与 TS 一致）
			}
			id := tc.ID
			if id == "" {
				id = fmt.Sprintf("call_%d", i)
			}
			args := tc.Function.Arguments
			if args == "" {
				args = "{}"
			}
			res.ToolCalls = append(res.ToolCalls, ToolCall{ID: id, Name: tc.Function.Name, Arguments: args})
		}
	}
	return res, nil
}

func respOK(r *http.Response) bool { return r.StatusCode >= 200 && r.StatusCode < 300 }

// Stream 流式增量：逐行解析 data: 帧，[DONE] 收尾，坏行跳过，ctx 取消即止。
func (c *OpenAIClient) Stream(ctx context.Context, req Request) (<-chan string, error) {
	if c.UseResponses {
		return c.streamResponses(ctx, req)
	}
	timeout := time.Duration(req.TimeoutMS) * time.Millisecond
	resp, err := c.post(ctx, req.Messages, req.Temperature, false, true, req.Tools, timeout)
	if err != nil {
		return nil, err
	}
	if !respOK(resp) {
		detail := readErrDetail(resp)
		resp.Body.Close()
		return nil, &HTTPError{Status: resp.StatusCode, Detail: detail}
	}
	ch := make(chan string)
	go func() {
		defer close(ch)
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if payload == "[DONE]" {
				return
			}
			var chunk struct {
				Choices []struct {
					Delta struct {
						Content string `json:"content"`
					} `json:"delta"`
				} `json:"choices"`
			}
			if json.Unmarshal([]byte(payload), &chunk) != nil {
				continue // 坏行跳过（与 TS 一致）
			}
			if len(chunk.Choices) == 0 || chunk.Choices[0].Delta.Content == "" {
				continue
			}
			select {
			case <-ctx.Done():
				return
			case ch <- chunk.Choices[0].Delta.Content:
			}
		}
	}()
	return ch, nil
}

var thinkPairRe = regexp.MustCompile(`(?s)<think>.*?</think>`)

// StripThinking 剥成对 think 标签；全剥空回原文本 trim（落单开标签不动，与 TS 一致）。
func StripThinking(s string) string {
	out := strings.TrimSpace(thinkPairRe.ReplaceAllString(s, ""))
	if out == "" {
		return strings.TrimSpace(s)
	}
	return out
}

// StripJSONFences 剥 ```json / ``` 围栏（与 TS stripJsonFences 同口径）。
func StripJSONFences(s string) string {
	t := strings.TrimSpace(s)
	if strings.HasPrefix(t, "```") {
		if i := strings.Index(t, "\n"); i >= 0 {
			t = t[i+1:]
		}
		t = strings.TrimSuffix(strings.TrimSpace(t), "```")
	}
	return strings.TrimSpace(t)
}
