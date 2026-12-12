package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fake 上游：只用占位 key 值，断言请求头/路径/请求体形状与响应整形。
func TestOpenAICompleteContract(t *testing.T) {
	var gotAuth, gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotPath = r.Header.Get("Authorization"), r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		payload, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{
			"content":    "<think>想</think>```json\n{\"a\":1}\n```",
			"tool_calls": []any{map[string]any{"function": map[string]any{"name": ""}}, map[string]any{"id": "c1", "function": map[string]any{"name": "search", "arguments": "{}"}}},
		}}}, "usage": map[string]any{"prompt_tokens": 11, "completion_tokens": 7}})
		_, _ = w.Write(payload)
	}))
	defer srv.Close()
	c := &OpenAIClient{Name: "fake", Model: "m1", BaseURL: srv.URL + "/v1", APIKey: "TESTKEY_PLACEHOLDER"}
	res, err := c.CompleteFull(context.Background(), Request{Fn: "chat", JSON: true, Messages: []Message{{Role: "user", Content: "hi"}}})
	if err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer TESTKEY_PLACEHOLDER" || gotPath != "/v1/chat/completions" {
		t.Fatalf("auth/path: %q %q", gotAuth, gotPath)
	}
	if gotBody["response_format"] == nil {
		t.Fatal("json 模式应带 response_format")
	}
	if res.Text != `{"a":1}` {
		t.Fatalf("think+围栏剥除后: %q", res.Text)
	}
	if res.Usage.PromptTokens != 11 || res.Usage.CompletionTokens != 7 {
		t.Fatalf("usage: %+v", res.Usage)
	}
	if len(res.ToolCalls) != 1 || res.ToolCalls[0].Name != "search" {
		t.Fatalf("无名工具调用应丢弃: %+v", res.ToolCalls)
	}
}

func TestOpenAIResponseFormatRetry(t *testing.T) {
	calls := 0
	var secondHasRF, secondHasNudge bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		if calls == 1 {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":{"message":"unknown response_format type"}}`))
			return
		}
		_, secondHasRF = body["response_format"]
		msgs, _ := body["messages"].([]any)
		if len(msgs) > 0 {
			first, _ := msgs[0].(map[string]any)
			secondHasNudge = strings.Contains(first["content"].(string), "只输出合法的 JSON")
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"ok\":true}"}}]}`))
	}))
	defer srv.Close()
	c := &OpenAIClient{Name: "fake", Model: "m-retry", BaseURL: srv.URL, APIKey: "K"}
	res, err := c.CompleteFull(context.Background(), Request{Fn: "chat", JSON: true, Messages: []Message{{Role: "user", Content: "x"}}})
	if err != nil || res.Text != `{"ok":true}` || calls != 2 {
		t.Fatalf("retry: %v %q calls=%d", err, res.Text, calls)
	}
	if secondHasRF || !secondHasNudge {
		t.Fatalf("重试应去 response_format 并补 nudge: rf=%v nudge=%v", secondHasRF, secondHasNudge)
	}
}

func TestOpenAIUnrelated400NoRetry(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`bad param temperature`))
	}))
	defer srv.Close()
	c := &OpenAIClient{Name: "fake", Model: "m-400", BaseURL: srv.URL, APIKey: "K"}
	_, err := c.CompleteFull(context.Background(), Request{Fn: "chat", JSON: true, Messages: []Message{{Role: "user", Content: "x"}}})
	he, ok := err.(*HTTPError)
	if !ok || he.Status != 400 || calls != 1 {
		t.Fatalf("无关 400 不重试: %v calls=%d", err, calls)
	}
}

func TestOpenAIStreamChunks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"你\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: not-json\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"好\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()
	c := &OpenAIClient{Name: "fake", Model: "m1", BaseURL: srv.URL, APIKey: "K"}
	ch, err := c.Stream(context.Background(), Request{Fn: "chat", Messages: []Message{{Role: "user", Content: "x"}}})
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	for d := range ch {
		sb.WriteString(d)
	}
	if sb.String() != "你好" {
		t.Fatalf("流拼接: %q", sb.String())
	}
}

func TestOpenAIStreamHTTPErrorAndTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(502)
		_, _ = w.Write([]byte("upstream down"))
	}))
	defer srv.Close()
	c := &OpenAIClient{Name: "fake", Model: "m1", BaseURL: srv.URL, APIKey: "K"}
	_, err := c.Stream(context.Background(), Request{Fn: "chat"})
	if he, ok := err.(*HTTPError); !ok || he.Status != 502 {
		t.Fatalf("流错误映射: %v", err)
	}
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"late"}}]}`))
	}))
	defer slow.Close()
	c2 := &OpenAIClient{Name: "fake", Model: "m1", BaseURL: slow.URL, APIKey: "K"}
	_, err = c2.CompleteFull(context.Background(), Request{Fn: "chat", TimeoutMS: 50, Messages: []Message{{Role: "user", Content: "x"}}})
	if err == nil {
		t.Fatal("超时应报错")
	}
}

func TestStripHelpers(t *testing.T) {
	if StripThinking("<think>a</think>正文") != "正文" || StripThinking("<think>只有思考") != "<think>只有思考" {
		t.Fatal("stripThinking 口径错")
	}
	if StripJSONFences("```json\n{\"a\":1}\n```") != "{\"a\":1}" {
		t.Fatal("stripJsonFences 口径错")
	}
}

// TestOpenAIStreamWithoutDoneEOF 真联调发现（2026-10-18，MiniMax 类上游）：
// 流式以 EOF 收尾、不发 [DONE]。Stream 必须以 channel 关闭正常结束，不能挂起或丢内容。
func TestOpenAIStreamWithoutDoneEOF(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"连\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"通\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n"))
		// 无 [DONE]，直接关连接（EOF）
	}))
	defer srv.Close()
	c := &OpenAIClient{Name: "fake", Model: "m", BaseURL: srv.URL, APIKey: "k"}
	ch, err := c.Stream(context.Background(), Request{Messages: []Message{{Role: "user", Content: "hi"}}})
	if err != nil {
		t.Fatal(err)
	}
	var got string
	timeout := time.After(5 * time.Second)
	for {
		select {
		case s, ok := <-ch:
			if !ok {
				if got != "连通" {
					t.Fatalf("内容=%q", got)
				}
				return
			}
			got += s
		case <-timeout:
			t.Fatalf("无 DONE 时流式挂起, 已收 %q", got)
		}
	}
}
