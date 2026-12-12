// Package llm 是 LLM 网关的上游隔离层。
//
// 状态：真实上游已接（provider 解析/配额/多家兼容端点/Responses，见 Resolver/Gateway）；
// NotMigratedUpstream 只是无渠道时的哨兵默认（调用方回 501 并写明缺配置名，绝不假流），
// fake 上游只供契约测试验证 SSE 帧形状与断线处理。
package llm

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

var ErrNotMigrated = errors.New("llm upstream not migrated")

type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	Images     []string   `json:"images,omitempty"`     // data:image/ 内联图（视觉路）
	ToolCalls  []ToolCall `json:"toolCalls,omitempty"`  // assistant 的工具调用（agent 执行环用）
	ToolCallID string     `json:"toolCallId,omitempty"` // tool 回复对应的调用 id
}

type Request struct {
	Fn          string // chat | generation | ...（与 TS llmCompleteStream 的 fn 同名）
	Messages    []Message
	Temperature float64
	ProviderID  string // 用户选的 ModelProvider.id（空/'auto' = 不指定）
	RunID       string // 记账归因：属于哪次 AI 执行（空=非执行器，见 LlmCallLog.runId 注释）
	ByJob       string // 记账归因：定时任务代跑的 JobName（空=用户当场发起）
	JSON        bool   // json 模式：response_format 首选 + 围栏剥除（对位 TS complete 的 json 选项）
	Tools       []ToolDef
	TimeoutMS   int // 0 = 默认（complete 30s / stream 60s，与 TS AbortSignal.timeout 同口径）
}

type ToolDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type ToolCall struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type Usage struct {
	PromptTokens     int `json:"promptTokens"`
	CompletionTokens int `json:"completionTokens"`
}

// Result 是一次整段完成的结果（对位 TS LlmResult 的可迁子集）。
type Result struct {
	Text      string
	Provider  string
	Model     string
	Source    string // platform | byok | env | mock
	Mocked    bool
	Degraded  bool
	Usage     Usage
	ToolCalls []ToolCall
}

// FullUpstream 是能给出整段结果（含 usage/工具调用）的上游；Stream 仍走 Upstream。
type FullUpstream interface {
	CompleteFull(ctx context.Context, req Request) (Result, error)
}

// Upstream 是真实 LLM 通道的最小面：流式增量 + 整段完成（视觉路不流式）。
type Upstream interface {
	Stream(ctx context.Context, req Request) (<-chan string, error)
	Complete(ctx context.Context, req Request) (string, error)
}

// NotMigratedUpstream 无渠道哨兵：一切调用都明确报未配置，不假流。
type NotMigratedUpstream struct{}

func (NotMigratedUpstream) Stream(context.Context, Request) (<-chan string, error) {
	return nil, ErrNotMigrated
}
func (NotMigratedUpstream) Complete(context.Context, Request) (string, error) {
	return "", ErrNotMigrated
}

// FakeUpstream 契约测试用假上游：按 rune 切块推送，尊重 ctx 取消。
type FakeUpstream struct {
	Text         string
	Delay        time.Duration
	CompleteText string
}

func (f *FakeUpstream) Stream(ctx context.Context, _ Request) (<-chan string, error) {
	ch := make(chan string)
	go func() {
		defer close(ch)
		for _, r := range []rune(f.Text) {
			if f.Delay > 0 {
				select {
				case <-ctx.Done():
					return
				case <-time.After(f.Delay):
				}
			}
			select {
			case <-ctx.Done():
				return
			case ch <- string(r):
			}
		}
	}()
	return ch, nil
}

func (f *FakeUpstream) Complete(ctx context.Context, _ Request) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if f.CompleteText != "" {
		return f.CompleteText, nil
	}
	return f.Text, nil
}

// JoinMessages 把历史消息拼成纯文本（调试/日志用，不进线上 prompt 构造）。
func JoinMessages(ms []Message) string {
	parts := make([]string, len(ms))
	for i, m := range ms {
		parts[i] = m.Role + ": " + m.Content
	}
	return strings.Join(parts, "\n")
}
