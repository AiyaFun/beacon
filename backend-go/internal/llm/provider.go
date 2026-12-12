package llm

// Provider 解析：对位 TS lib/llm/gateway.ts 的 resolveWithSource 可迁面。
// 顺序（与 TS 一致）：显式 providerId（只在该租户集合里找，找不到直接报错、
// 绝不静默换别家——2026-09-11 审计口径）→ 'platform' 伪 id 强制平台 →
// BYOK（routing[fn]/[preferFn] → isDefault）→ 平台渠道 → env 兜底 → 无可用。
// 差异标注：vendor=chatgpt 的 Responses 协议未迁（ErrChatGPTChannel）；平台渠道
// 的运营配置（platform-providers）以注入行表示，未注入即跳过；Mock 降级未迁，
// 无可用渠道如实报 ErrNoProvider，绝不假装示例内容是真实回复。

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

const PlatformProviderID = "platform"

var (
	ErrNoProvider        = errors.New("llm: no provider configured")
	ErrProviderNotFound  = errors.New("llm: specified provider not found")
	ErrChatGPTChannel    = errors.New("llm: chatgpt responses channel not migrated")
	ErrOverseasForbidden = errors.New("llm: overseas provider forbidden")
)

// ProviderRow 是一个已解密待用的渠道行（apiKey 只在内存流转，绝不打日志）。
type ProviderRow struct {
	ID, TenantID, Label, Vendor, BaseURL, Model, Region, Status string
	IsDefault                                                   bool
	Routing                                                     map[string]string // fn -> providerId
	APIKey                                                      string            // 已解密明文（仅服务端内存）
	Headers                                                     map[string]string // 自定义请求头（如平台网关认证）
}

func (p ProviderRow) active() bool { return p.Status != "failed" }

func (p ProviderRow) toClient() *OpenAIClient {
	name := p.Label
	if name == "" {
		name = p.Vendor
	}
	var headers map[string]string
	if len(p.Headers) > 0 {
		headers = make(map[string]string, len(p.Headers))
		for k, v := range p.Headers {
			headers[k] = v
		}
	}
	return &OpenAIClient{
		Name:         name,
		Model:        p.Model,
		BaseURL:      p.BaseURL,
		APIKey:       p.APIKey,
		UseResponses: p.Vendor == "chatgpt",
		Headers:      headers,
	}
}

// EnvConfig 是 env 兜底渠道（只读变量名对应的值，绝不外泄到日志/响应）。
type EnvConfig struct {
	BaseURL, APIKey, Model            string
	AgentBaseURL, AgentAPIKey, AgentM string
}

// EnvFromOS 读 TS 同名 env：BEACON_DEFAULT_LLM_* 与 fn=agent 专用的 BEACON_AGENT_LLM_*。
func EnvFromOS() EnvConfig {
	get := func(k, def string) string {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
		return def
	}
	return EnvConfig{
		BaseURL: get("BEACON_DEFAULT_LLM_BASE_URL", "https://api.deepseek.com/v1"),
		APIKey:  os.Getenv("BEACON_DEFAULT_LLM_API_KEY"),
		Model:   get("BEACON_DEFAULT_LLM_MODEL", "deepseek-chat"),
		// agent 三件各自独立回落（与 TS fromEnv 一致）
		AgentBaseURL: get("BEACON_AGENT_LLM_BASE_URL", get("BEACON_DEFAULT_LLM_BASE_URL", "https://api.deepseek.com/v1")),
		AgentAPIKey: func() string {
			if v := os.Getenv("BEACON_AGENT_LLM_API_KEY"); v != "" {
				return v
			}
			return os.Getenv("BEACON_DEFAULT_LLM_API_KEY")
		}(),
		AgentM: get("BEACON_AGENT_LLM_MODEL", get("BEACON_DEFAULT_LLM_MODEL", "deepseek-chat")),
	}
}

// Resolver 汇齐一个租户的选路输入。
type Resolver struct {
	Providers []ProviderRow // 该租户 BYOK 渠道（已解密）
	Platform  *ProviderRow  // 平台渠道（运营注入；nil = 无）
	Env       EnvConfig
	// OverseasAllowed 判定某渠道是否可用于当前租户（plan/edition 闸由调用方算好注入）。
	OverseasAllowed func(p ProviderRow) bool
}

func (r *Resolver) overseasOK(p ProviderRow) bool {
	if p.Region != "overseas" {
		return true
	}
	return r.OverseasAllowed != nil && r.OverseasAllowed(p)
}

// Resolve 选出本次调用的客户端与来源。fn/preferFn 与 TS fnOrder=[preferFn?, fn] 对位。
func (r *Resolver) Resolve(fn, preferFn, providerID string) (*OpenAIClient, string, error) {
	// 1) 显式指定：只在本租户集合找，找不到/失效/境外受限一律报错不换家。
	if providerID != "" && providerID != "auto" && providerID != PlatformProviderID {
		for _, p := range r.Providers {
			if p.ID == providerID {
				if !p.active() {
					return nil, "", fmt.Errorf("%w: 指定的模型渠道已停用", ErrProviderNotFound)
				}
				if !r.overseasOK(p) {
					return nil, "", fmt.Errorf("%w: 指定的境外渠道当前套餐不可用", ErrOverseasForbidden)
				}
				if p.APIKey == "" {
					return nil, "", fmt.Errorf("%w: 指定的模型渠道未配置密钥", ErrProviderNotFound)
				}
				return p.toClient(), "byok", nil
			}
		}
		return nil, "", fmt.Errorf("%w: 指定的模型渠道不存在或已失效", ErrProviderNotFound)
	}
	// 2) platform 伪 id：强制平台渠道。
	if providerID == PlatformProviderID {
		return r.resolvePlatform(fn)
	}
	// 3) BYOK：fnOrder 里 routing 命中的第一个 → isDefault。
	byID := map[string]ProviderRow{}
	for _, p := range r.Providers {
		byID[p.ID] = p
	}
	fnOrder := []string{}
	if preferFn != "" && preferFn != fn {
		fnOrder = append(fnOrder, preferFn)
	}
	fnOrder = append(fnOrder, fn)
	for _, f := range fnOrder {
		for _, p := range r.Providers {
			if targetID := p.Routing[f]; targetID != "" {
				if target, ok := byID[targetID]; ok && target.active() && r.overseasOK(target) && target.APIKey != "" {
					return target.toClient(), "byok", nil
				}
			}
		}
	}
	for _, p := range r.Providers {
		if p.IsDefault && p.active() && r.overseasOK(p) && p.APIKey != "" {
			return p.toClient(), "byok", nil
		}
	}
	// 4) 平台渠道。
	if r.Platform != nil {
		return r.resolvePlatform(fn)
	}
	// 5) env 兜底（fn=agent 用 agent 三件）。
	base, key, model := r.Env.BaseURL, r.Env.APIKey, r.Env.Model
	name := "env"
	if fn == "agent" {
		base, key, model = r.Env.AgentBaseURL, r.Env.AgentAPIKey, r.Env.AgentM
		name = "env-agent"
	}
	if strings.TrimSpace(key) != "" {
		return &OpenAIClient{Name: name, Model: model, BaseURL: base, APIKey: key}, "env", nil
	}
	return nil, "", ErrNoProvider
}

func (r *Resolver) resolvePlatform(fn string) (*OpenAIClient, string, error) {
	if r.Platform == nil {
		return nil, "", fmt.Errorf("%w: 平台渠道未配置", ErrNoProvider)
	}
	client := r.Platform.toClient()
	feature := "assistant"
	switch fn {
	case "analyze", "scoring", "advisor", "vision", "compliance":
		feature = "analyze"
	case "copilot", "generation", "agent", "studio":
		feature = "copilot"
	case "assistant", "chat", "bot":
		feature = "assistant"
	default:
		feature = "assistant"
	}
	h := make(map[string]string, len(client.Headers)+1)
	for k, v := range client.Headers {
		h[k] = v
	}
	h["X-AI-Feature"] = feature
	client.Headers = h
	return client, "platform", nil
}
