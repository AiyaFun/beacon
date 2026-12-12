package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/llm"
)

// ── SSE/LLM 网关骨架 ──
// 四条路由的契约、鉴权、流式写出与断线处理已落；LLM 真上游未接（llm.NotMigratedUpstream），
// 未接前一律在开流前回 501 not_migrated（绝不假流）。契约测试以 llm.FakeUpstream 注入验证帧形状。
// 未迁旁路：chat 的 persona/memory 上下文注入、draft 的 draft-core（定位/上下文/落库）、
// cover 的出图引擎、video 的方舟分析引擎——各自的引擎点仍为闸门，见各 handler 注释。

// llmUpstreamOverride 供契约测试注入 fake 上游；生产恒 nil → NotMigratedUpstream。
var llmUpstreamOverride llm.Upstream

func (a *App) upstream() llm.Upstream {
	if llmUpstreamOverride != nil {
		return llmUpstreamOverride
	}
	return llm.NotMigratedUpstream{}
}

func llmReady() bool { return llmUpstreamOverride != nil }

type sseWriter struct {
	mu      sync.Mutex
	w       http.ResponseWriter
	fl      http.Flusher
	started bool
}

func newSSEWriter(w http.ResponseWriter) (*sseWriter, bool) {
	fl, ok := w.(http.Flusher)
	if !ok {
		return nil, false
	}
	return &sseWriter{w: w, fl: fl}, true
}

func (s *sseWriter) open() {
	h := s.w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	s.w.WriteHeader(200)
	s.started = true
}

// event 发送 `event: <name>\ndata: <json>\n\n`（draft/cover/video 形状）。
func (s *sseWriter) event(name string, data any) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.started {
		s.open()
	}
	b, _ := json.Marshal(data)
	if _, err := fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", name, b); err != nil {
		return false
	}
	s.fl.Flush()
	return true
}

// data 发送 `data: <json>\n\n`（chat 形状，增量为 JSON 字符串）。
func (s *sseWriter) data(v any) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.started {
		s.open()
	}
	b, _ := json.Marshal(v)
	if _, err := fmt.Fprintf(s.w, "data: %s\n\n", b); err != nil {
		return false
	}
	s.fl.Flush()
	return true
}

func (s *sseWriter) done() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.started {
		s.open()
	}
	_, _ = fmt.Fprint(s.w, "data: [DONE]\n\n")
	s.fl.Flush()
}

func sseJSONErr(w http.ResponseWriter, status int, msg string) {
	httpx.JSON(w, status, map[string]any{"error": msg})
}

func quotaStatus(msg string) int {
	if strings.Contains(msg, "配额") || strings.Contains(msg, "quota") {
		return 429
	}
	return 500
}

// streamToSSE 把上游增量转发为 chat 形状帧；客户端断线即取消上游 ctx 并收尾（不发 [DONE]）。
func streamToSSE(ctx context.Context, sw *sseWriter, chunks <-chan string) {
	for {
		select {
		case <-ctx.Done():
			return
		case v, ok := <-chunks:
			if !ok {
				sw.done()
				return
			}
			if !sw.data(v) {
				return
			}
		}
	}
}

const chatSystemBase = "你是「烽火台」内容创作 SaaS 里的 AI 运营助手。\n你服务于一位内容创作者，帮他做选题、写文案、优化运营与变现。\n回答要具体、可落地、说人话，别给放之四海皆准的空话。\n输出用中文，条理清晰，必要时用短列表；控制在合理长度，别啰嗦。\n【重要】你在这个对话里没有任何工具，看不到他系统里的实时数据。他问到这些时如实说查不到，绝不许编造具体数据、条目或「记忆依据」。"

// POST /api/chat/stream —— 与 TS 路由同契约：401/403 纯文本、空问题 400、帧 `data: <json串>` + [DONE]。
// persona/memory 注入未迁（见文件头），system 仅基线 + 防编造纪律。
func (a *App) chatStream(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		// TS 此路由未登录回纯文本 401（requireSession 已写 JSON 401；此处保持状态码语义，形状差异已在方案标注）
		return
	}
	if !canRole(s.Role, "content.create") {
		http.Error(w, "Forbidden", 403)
		return
	}
	var body struct {
		Question string `json:"question"`
		History  []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"history"`
		Images  []string `json:"images"`
		ModelID string   `json:"modelId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	q := strings.TrimSpace(body.Question)
	images := []string{}
	for _, u := range body.Images {
		if strings.HasPrefix(u, "data:image/") && len(images) < 3 {
			images = append(images, u)
		}
	}
	if q == "" && len(images) == 0 {
		http.Error(w, "Empty question", 400)
		return
	}
	up, ready := a.llmGatewayFor(r.Context(), s)
	if !ready {
		notMigrated(w, "chat/stream LLM 网关（无可用模型渠道）")
		return
	}
	messages := []llm.Message{{Role: "system", Content: chatSystemBase}}
	hist := body.History
	if len(hist) > 10 {
		hist = hist[len(hist)-10:]
	}
	for _, t := range hist {
		messages = append(messages, llm.Message{Role: t.Role, Content: t.Content})
	}
	userContent := q
	if userContent == "" {
		userContent = "看看这张图，结合我的账号说说能怎么用。"
	}
	messages = append(messages, llm.Message{Role: "user", Content: userContent, Images: images})
	providerID := body.ModelID
	if providerID == "auto" {
		providerID = ""
	}
	sw, ok := newSSEWriter(w)
	if !ok {
		sseJSONErr(w, 500, "streaming unsupported")
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	if len(images) > 0 {
		// 视觉路不流式：整段返回再包成同一 SSE 形状（同 TS）。
		text, err := up.Complete(ctx, llm.Request{Fn: "chat", Messages: messages, Temperature: 0.5, ProviderID: providerID})
		if err != nil {
			if errors.Is(err, llm.ErrNotMigrated) {
				notMigrated(w, "chat vision LLM 网关")
				return
			}
			sseJSONErr(w, quotaStatus(err.Error()), err.Error())
			return
		}
		sw.data(text)
		sw.done()
		return
	}
	chunks, err := up.Stream(ctx, llm.Request{Fn: "chat", Messages: messages, Temperature: 0.7, ProviderID: providerID})
	if err != nil {
		if errors.Is(err, llm.ErrNotMigrated) {
			notMigrated(w, "chat/stream LLM 网关（真上游未接）")
			return
		}
		sseJSONErr(w, quotaStatus(err.Error()), err.Error())
		return
	}
	streamToSSE(ctx, sw, chunks)
}

var _ = time.Now
