package api

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/llm"
)

func TestSSEChatContract(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	// 未登录 401
	if code, _ := postJSON(a, nil, "/api/chat/stream", `{"question":"hi"}`); code != 401 {
		t.Fatalf("未登录应 401，得 %d", code)
	}
	// viewer 403
	hv := webSession(mem, "viewer")
	if code, _ := postJSON(a, hv, "/api/chat/stream", `{"question":"hi"}`); code != 403 {
		t.Fatalf("viewer 应 403，得 %d", code)
	}
	// 真上游未接 → 501（开流前，不假流）
	h = webSession(mem, "owner") // viewer 种子覆盖了 tok1，重新种 owner
	llmUpstreamOverride = nil
	if code, b := postJSON(a, h, "/api/chat/stream", `{"question":"hi"}`); code != 501 || !strings.Contains(b, "not_migrated") {
		t.Fatalf("未接上游应 501: %d %s", code, b)
	}
	// 空问题 400（fake 在场时才走到校验后；校验在上游闸前与 TS 同序：TS 先 400 再调网关）
	llmUpstreamOverride = &llm.FakeUpstream{Text: "你好世界"}
	defer func() { llmUpstreamOverride = nil }()
	if code, _ := postJSON(a, h, "/api/chat/stream", `{"question":"  "}`); code != 400 {
		t.Fatalf("空问题应 400，得 %d", code)
	}
	// fake 上游流式帧形状：data: "<字>" … + [DONE]
	rec := do(a, "POST", "/api/chat/stream", h, `{"question":"写一句"}`)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("SSE 头: %d %v", rec.Code, rec.Header())
	}
	if !strings.Contains(body, `data: "你"`) || !strings.Contains(body, "data: [DONE]") || strings.Count(body, "data:") != 5 {
		t.Fatalf("帧形状: %q", body)
	}
	// 带图走整段（vision 形状同流式）
	rec = do(a, "POST", "/api/chat/stream", h, `{"question":"","images":["data:image/png;base64,x","https://evil.example.com/a.png"]}`)
	if rec.Code != 200 || strings.Count(rec.Body.String(), "data:") != 2 {
		t.Fatalf("vision 形状: %d %s", rec.Code, rec.Body.String())
	}
}

func TestSSEChatDisconnect(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	llmUpstreamOverride = &llm.FakeUpstream{Text: strings.Repeat("字", 100), Delay: 5 * time.Millisecond}
	defer func() { llmUpstreamOverride = nil }()
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest("POST", "/api/chat/stream", strings.NewReader(`{"question":"长文"}`))
	req.Header.Set("Cookie", h["Cookie"])
	req = req.WithContext(ctx)
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { a.Router().ServeHTTP(rec, req); close(done) }()
	time.Sleep(30 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("断线后 handler 未收尾")
	}
	if strings.Contains(rec.Body.String(), "[DONE]") {
		t.Fatal("断线不应发 [DONE]")
	}
}

func TestSSEGates(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	llmUpstreamOverride = nil
	for _, p := range []string{"/api/studio/draft/stream", "/api/video/analyze"} {
		body := `{}`
		if p == "/api/cover/generate" {
			body = `{"draftId":"d1"}`
		}
		if p == "/api/video/analyze" {
			body = `{"url":"https://example.com/v.mp4"}`
		}
		if code, b := postJSON(a, h, p, body); code != 501 || !strings.Contains(b, "not_migrated") {
			t.Fatalf("%s 应 501: %d %s", p, code, b)
		}
	}
	// cover 草稿不存在 404（上下文装载已迁，查无草稿先于引擎闸门）；缺 draftId 400；video 缺 url 400
	if code, _ := postJSON(a, h, "/api/cover/generate", `{"draftId":"d1"}`); code != 404 {
		t.Fatalf("cover 草稿不存在应 404")
	}
	// cover 缺草稿 400；video 缺 url 400
	if code, _ := postJSON(a, h, "/api/cover/generate", `{}`); code != 400 {
		t.Fatalf("cover 缺草稿应 400")
	}
	if code, _ := postJSON(a, h, "/api/video/analyze", `{}`); code != 400 {
		t.Fatalf("video 缺 url 应 400")
	}
	// 未登录四条都 401
	for _, p := range []string{"/api/chat/stream", "/api/studio/draft/stream", "/api/cover/generate", "/api/video/analyze"} {
		if code, _ := postJSON(a, nil, p, `{}`); code != 401 {
			t.Fatalf("%s 未登录应 401，得 %d", p, code)
		}
	}
}
