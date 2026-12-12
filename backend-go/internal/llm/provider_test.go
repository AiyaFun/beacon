package llm

import (
	"errors"
	"testing"
)

func row(id, vendor, region string, def bool, routing map[string]string) ProviderRow {
	return ProviderRow{ID: id, Vendor: vendor, Region: region, IsDefault: def, Routing: routing,
		BaseURL: "https://example.invalid/v1", Model: "m", APIKey: "K", Status: "active", Label: id}
}

func TestResolveExplicitStrict(t *testing.T) {
	r := &Resolver{Providers: []ProviderRow{row("p1", "deepseek", "domestic", true, nil)}}
	if _, src, err := r.Resolve("chat", "", "p1"); err != nil || src != "byok" {
		t.Fatalf("显式命中: %v %s", err, src)
	}
	if _, _, err := r.Resolve("chat", "", "别人家的id"); !errors.Is(err, ErrProviderNotFound) {
		t.Fatalf("跨租户/不存在应严格报错不换家: %v", err)
	}
	r2 := &Resolver{Providers: []ProviderRow{row("px", "deepseek", "overseas", false, nil)}}
	if _, _, err := r2.Resolve("chat", "", "px"); !errors.Is(err, ErrOverseasForbidden) {
		t.Fatalf("境外受限: %v", err)
	}
	r3 := &Resolver{Providers: []ProviderRow{row("pc", "chatgpt", "domestic", false, nil)}}
	cc, _, err := r3.Resolve("chat", "", "pc")
	if err != nil || cc == nil || !cc.UseResponses {
		t.Fatalf("chatgpt 渠道应走 Responses 客户端: %v %+v", err, cc)
	}
}

func TestResolveOrderRoutingDefaultEnv(t *testing.T) {
	r := &Resolver{Providers: []ProviderRow{
		row("pd", "deepseek", "domestic", true, nil),
		row("pr", "deepseek", "domestic", false, map[string]string{"generation": "pr"}),
	}}
	c, src, err := r.Resolve("generation", "", "")
	if err != nil || c.Name != "pr" || src != "byok" {
		t.Fatalf("routing 优先于默认: %v %+v", err, c)
	}
	c, _, _ = r.Resolve("chat", "", "")
	if c.Name != "pd" {
		t.Fatalf("默认兜底: %s", c.Name)
	}
	// preferFn 优先于 fn（记账 fn 不变）
	r.Providers[1].Routing = map[string]string{"agent": "pr"}
	c, _, _ = r.Resolve("chat", "agent", "")
	if c.Name != "pr" {
		t.Fatalf("preferFn: %s", c.Name)
	}
	// env 兜底与 agent 三件
	r2 := &Resolver{Env: EnvConfig{BaseURL: "https://a/v1", APIKey: "EK", Model: "base-m", AgentBaseURL: "https://b/v1", AgentAPIKey: "AK", AgentM: "agent-m"}}
	c, src, err = r2.Resolve("agent", "", "")
	if err != nil || src != "env" || c.Model != "agent-m" {
		t.Fatalf("env agent: %v %+v %s", err, c, src)
	}
	r3 := &Resolver{}
	if _, _, err := r3.Resolve("chat", "", ""); !errors.Is(err, ErrNoProvider) {
		t.Fatalf("无渠道: %v", err)
	}
	// platform 伪 id
	r4 := &Resolver{Platform: &ProviderRow{Label: "平台", BaseURL: "https://p/v1", Model: "pm", APIKey: "PK"}}
	c, src, err = r4.Resolve("chat", "", PlatformProviderID)
	if err != nil || src != "platform" || c.Model != "pm" {
		t.Fatalf("platform 伪 id: %v %s", err, src)
	}
}

func TestResolvePlatformHeadersAndFeature(t *testing.T) {
	r := &Resolver{
		Platform: &ProviderRow{
			Label:   "云磁平台 AI 网关",
			BaseURL: "https://id.iyunci.cn/v1/ai",
			Model:   "chat-fast",
			Headers: map[string]string{
				"X-App-Id":     "beacon",
				"X-App-Secret": "secret-test",
				"X-Uid":        "user-123",
			},
		},
	}
	// Fallback to platform when no BYOK providers
	c, src, err := r.Resolve("analyze", "", "")
	if err != nil || src != "platform" {
		t.Fatalf("平台兜底失败: %v, src: %s", err, src)
	}
	if c.Headers["X-App-Id"] != "beacon" || c.Headers["X-App-Secret"] != "secret-test" || c.Headers["X-Uid"] != "user-123" {
		t.Fatalf("平台认证头缺失: %+v", c.Headers)
	}
	if c.Headers["X-AI-Feature"] != "analyze" {
		t.Fatalf("AI 特征头错误: %s", c.Headers["X-AI-Feature"])
	}

	// Explicit platform ID
	c2, src2, err2 := r.Resolve("copilot", "", PlatformProviderID)
	if err2 != nil || src2 != "platform" {
		t.Fatalf("显式平台指定失败: %v, src: %s", err2, src2)
	}
	if c2.Headers["X-AI-Feature"] != "copilot" {
		t.Fatalf("copilot 特征头错误: %s", c2.Headers["X-AI-Feature"])
	}

	// Function mappings: chat -> assistant, generation -> copilot, scoring -> analyze, default -> assistant
	cChat, _, _ := r.Resolve("chat", "", "")
	if cChat.Headers["X-AI-Feature"] != "assistant" {
		t.Fatalf("chat 应映射为 assistant: %s", cChat.Headers["X-AI-Feature"])
	}
	cGen, _, _ := r.Resolve("generation", "", "")
	if cGen.Headers["X-AI-Feature"] != "copilot" {
		t.Fatalf("generation 应映射为 copilot: %s", cGen.Headers["X-AI-Feature"])
	}
	cScoring, _, _ := r.Resolve("scoring", "", "")
	if cScoring.Headers["X-AI-Feature"] != "analyze" {
		t.Fatalf("scoring 应映射为 analyze: %s", cScoring.Headers["X-AI-Feature"])
	}
	cUnknown, _, _ := r.Resolve("unknown_fn", "", "")
	if cUnknown.Headers["X-AI-Feature"] != "assistant" {
		t.Fatalf("未知 fn 应兜底映射为 assistant: %s", cUnknown.Headers["X-AI-Feature"])
	}
}
