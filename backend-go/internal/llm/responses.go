package llm

// ChatGPT vendor=chatgpt 的 Responses 渠道：对位 TS lib/llm/chatgpt 渠道口径。
// 协议：POST {base}/responses，Authorization Bearer（OAuth/订阅令牌由渠道行注入，绝不打日志），
// body={model,input:[{role,content}],temperature}；响应取 output_text 或 output[].content[].text。
// 无测试账号时上层闸门不会组装此渠道；本客户端只做协议与解析，fake 服务器可验。

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

func (c *OpenAIClient) responsesEndpoint() string {
	b := strings.TrimRight(c.BaseURL, "/")
	if strings.HasSuffix(b, "/responses") {
		return b
	}
	return b + "/responses"
}

func (c *OpenAIClient) completeResponses(ctx context.Context, req Request) (Result, error) {
	input := make([]map[string]any, 0, len(req.Messages))
	for _, m := range req.Messages {
		input = append(input, map[string]any{"role": m.Role, "content": m.Content})
	}
	body := map[string]any{"model": c.Model, "input": input}
	if req.Temperature != 0 {
		body["temperature"] = req.Temperature
	}
	raw, _ := json.Marshal(body)
	timeout := 60 * time.Second
	if req.TimeoutMS > 0 {
		timeout = time.Duration(req.TimeoutMS) * time.Millisecond
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	hreq, err := http.NewRequestWithContext(cctx, http.MethodPost, c.responsesEndpoint(), bytes.NewReader(raw))
	if err != nil {
		return Result{}, err
	}
	hreq.Header.Set("Content-Type", "application/json")
	hreq.Header.Set("Authorization", "Bearer "+c.APIKey)
	resp, err := c.httpClient().Do(hreq)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Result{}, &HTTPError{Status: resp.StatusCode, Detail: readErrDetail(resp)}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return Result{}, err
	}
	var out struct {
		OutputText string `json:"output_text"`
		Output     []struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
		Usage struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
		Model string `json:"model"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return Result{}, fmt.Errorf("llm responses: 解析失败 %w", err)
	}
	text := strings.TrimSpace(out.OutputText)
	if text == "" {
		var parts []string
		for _, o := range out.Output {
			for _, c := range o.Content {
				if c.Text != "" {
					parts = append(parts, c.Text)
				}
			}
		}
		text = strings.TrimSpace(strings.Join(parts, "\n"))
	}
	if text == "" {
		return Result{}, fmt.Errorf("llm responses: 空回复")
	}
	model := out.Model
	if model == "" {
		model = c.Model
	}
	return Result{Text: text, Provider: c.Name, Model: model, Usage: Usage{PromptTokens: out.Usage.InputTokens, CompletionTokens: out.Usage.OutputTokens}}, nil
}

func (c *OpenAIClient) streamResponses(ctx context.Context, req Request) (<-chan string, error) {
	// Responses 流式事件形状与 chat SSE 不同；一期以整段完成后按 rune 切块走同一 Upstream 契约，
	// 记账/断线语义与 Gateway.Stream 一致（绝不假装逐 token 真流）。
	res, err := c.completeResponses(ctx, req)
	if err != nil {
		return nil, err
	}
	ch := make(chan string)
	go func() {
		defer close(ch)
		for _, r := range []rune(res.Text) {
			select {
			case <-ctx.Done():
				return
			case ch <- string(r):
			}
		}
	}()
	return ch, nil
}
