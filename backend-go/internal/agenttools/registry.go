// Package agenttools 是 agent 真实工具注册表：对位 TS lib/agent/tools*.ts 的 53 个工具。
// 能在 Go 独立实现的（读写接已迁 store）逐个移植；依赖未迁引擎/外部/本机执行器的
// 注册为明确不可用：调用即回 {ok:false,error:"tool_unavailable: …"}，绝不静默假成功。
package agenttools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"iyunci.cn/beacon/internal/agent"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
)

// Context 对位 ToolContext（工具能看到的全部身份面）。
type Context struct {
	TenantID    string
	WorkspaceID string
	AccountID   string
	MemberID    string
	Role        string
	BotSlug     string // 空 = 通用助手（台账 slug 兜底 assistant）
	RunID       string
	ParentRunID string
}

// Result 对位 ToolResult。
type Result struct {
	OK        bool
	Data      any
	Error     string
	Summary   string
	WaitFor   string
	Artifacts []Artifact
	Citations []Citation
}

type Artifact struct {
	Kind  string `json:"kind"`
	RefID string `json:"refId"`
	Label string `json:"label"`
}

type Citation struct {
	RefID string `json:"refId"`
	Title string `json:"title"`
}

// ModelJSON 对位 resultForModel：成功压 6000 字、失败 2000 字（按 rune 近似 JS length）。
func (r Result) ModelJSON() string {
	if !r.OK {
		msg := r.Error
		if msg == "" {
			msg = r.Summary
		}
		b, _ := json.Marshal(map[string]any{"ok": false, "error": msg})
		return trunc(string(b), 2000)
	}
	m := map[string]any{"ok": true, "summary": r.Summary}
	if r.Data != nil {
		m["data"] = r.Data
	}
	if len(r.Artifacts) > 0 {
		m["artifacts"] = r.Artifacts
	}
	if len(r.Citations) > 0 {
		m["citations"] = r.Citations
	}
	b, _ := json.Marshal(m)
	return trunc(string(b), 6000)
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// Spec 对位 AgentTool。
type Spec struct {
	Name      string
	Label     string
	Action    string
	Write     bool
	Costly    bool
	Contract  bool
	TimeoutMs int
	Def       llm.ToolDef
	Run       func(ctx context.Context, tc Context, args map[string]any) (Result, error)
}

// Unavailable 明确不可用：注册在表里（模型能看见、确认闸口径不变），调用即回错误契约。
func Unavailable(name, label, action string, write, costly, contract bool, timeoutMs int, desc, reason string) Spec {
	return Spec{
		Name: name, Label: label, Action: action, Write: write, Costly: costly, Contract: contract, TimeoutMs: timeoutMs,
		Def: llm.ToolDef{Name: name, Description: desc, Parameters: json.RawMessage(`{"type":"object","properties":{}}`)},
		Run: func(context.Context, Context, map[string]any) (Result, error) {
			return Result{OK: false, Error: "tool_unavailable: " + reason, Summary: "这个工具在 Go 侧尚未迁入，已如实报错"}, nil
		},
	}
}

// Registry 工具注册表（保序，模型看到的顺序影响选工具，与 TS 保持同组顺序）。
type Registry struct {
	order []string
	specs map[string]Spec
}

func NewRegistry() *Registry { return &Registry{specs: map[string]Spec{}} }

func (r *Registry) Register(s Spec) {
	if _, dup := r.specs[s.Name]; dup {
		panic("重复注册工具 " + s.Name)
	}
	r.specs[s.Name] = s
	r.order = append(r.order, s.Name)
}

func (r *Registry) Get(name string) (Spec, bool) { s, ok := r.specs[name]; return s, ok }
func (r *Registry) Names() []string              { return append([]string{}, r.order...) }
func (r *Registry) Len() int                     { return len(r.order) }

// RoleCan 对位 lib/rbac.ts MATRIX 的工具相关子集。
func RoleCan(role, action string) bool {
	switch action {
	case "content.view":
		return role == "owner" || role == "admin" || role == "editor" || role == "viewer"
	case "content.create", "content.publish", "topic.manage", "competitor.manage", "persona.edit":
		return role == "owner" || role == "admin" || role == "editor"
	}
	return false
}

// ToolsFor 按 RBAC + 白名单收窄成本轮可调工具集（对位 toolsForRun）；转成执行环 Tool。
func (r *Registry) ToolsFor(tc Context, allowlist []string) map[string]agent.Tool {
	allow := map[string]bool{}
	for _, n := range allowlist {
		allow[n] = true
	}
	out := map[string]agent.Tool{}
	for _, name := range r.order {
		s := r.specs[name]
		if len(allowlist) > 0 && !allow[name] {
			continue
		}
		if !RoleCan(tc.Role, s.Action) {
			continue
		}
		spec := s
		out[name] = agent.ToolFunc{
			D: spec.Def, Write: spec.Write, Costly: spec.Costly, Contract: spec.Contract,
			Run: func(ctx context.Context, argsJSON string) (string, error) {
				var args map[string]any
				_ = json.Unmarshal([]byte(argsJSON), &args)
				if args == nil {
					args = map[string]any{}
				}
				res, err := spec.Run(ctx, tc, args)
				if err != nil {
					return "", err
				}
				if res.WaitFor != "" {
					// 挂起令牌经 Waiter 面给执行环：用包一层带 Wait 的 ToolFunc 不可行（已在执行中），
					// 改由结果 JSON 透传，Runner 侧不解析——本批已迁工具无 waitFor 产出（dispatch 未迁）。
					_ = res.WaitFor
				}
				return res.ModelJSON(), nil
			},
		}
	}
	return out
}

// ── 参数收紧（对位 tool-types 的 str/num/clamp）────────────────────────────

func Str(args map[string]any, key string) string {
	if v, ok := args[key].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func Num(args map[string]any, key string, def float64) float64 {
	switch v := args[key].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case json.Number:
		f, err := v.Float64()
		if err == nil {
			return f
		}
	}
	return def
}

func Clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func IntArg(args map[string]any, key string, def, lo, hi int) int {
	return int(Clamp(Num(args, key, float64(def)), float64(lo), float64(hi)))
}

func fail(format string, a ...any) Result {
	msg := fmt.Sprintf(format, a...)
	return Result{OK: false, Error: msg, Summary: msg}
}

// Def 组装工具定义（parameters 为 JSON Schema 原文）。
func Def(name, desc, params string) llm.ToolDef {
	if params == "" {
		params = `{"type":"object","properties":{}}`
	}
	return llm.ToolDef{Name: name, Description: desc, Parameters: json.RawMessage(params)}
}

var _ = store.StrPtr
