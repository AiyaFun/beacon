package api

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/llm"
)

// 合成验证（轮15 组1）：语义复检命中/放行/解析失败/无渠道四态（假上游，不真连渠道）。
func TestComplianceSemanticSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	text := "这款产品亲测有效，包你满意，错过再等一年，快来看看"
	defer func() { llmUpstreamOverride = nil }()

	// 无渠道：semantic=null 如实（不假判），本地结论照常
	llmUpstreamOverride = nil
	r := do(a, "POST", "/api/app/compliance/check", h, `{"text":"`+text+`","platform":"douyin"}`)
	if !strings.Contains(r.Body.String(), `"semantic":null`) {
		t.Fatalf("无渠道应 semantic null: %s", r.Body.String()[:min(400, len(r.Body.String()))])
	}
	// 命中：warn 拉高风险
	llmUpstreamOverride = &llm.FakeUpstream{CompleteText: `[{"snippet":"包你满意","reason":"隐含虚假承诺","action":"warn","suggestion":"改为多数用户反馈不错"}]`}
	r = do(a, "POST", "/api/app/compliance/check", h, `{"text":"`+text+`","platform":"douyin"}`)
	body := r.Body.String()
	if !strings.Contains(body, "包你满意") || !strings.Contains(body, `"riskLevel":"warn"`) {
		t.Fatalf("语义命中应抬 warn: %s", body[:min(500, len(body))])
	}
	// 放行：[] → 无语义命中
	llmUpstreamOverride = &llm.FakeUpstream{CompleteText: `[]`}
	r = do(a, "POST", "/api/app/compliance/check", h, `{"text":"`+text+`","platform":"douyin"}`)
	if !strings.Contains(r.Body.String(), `"hits":[]`) && !strings.Contains(r.Body.String(), `"hits": []`) {
		// semantic.hits 应为空数组
		if strings.Contains(r.Body.String(), "包你满意") {
			t.Fatalf("放行不应有命中: %s", r.Body.String()[:min(400, len(r.Body.String()))])
		}
	}
	// 解析失败：乱码 → hits 空不崩
	llmUpstreamOverride = &llm.FakeUpstream{CompleteText: `这不是JSON`}
	r = do(a, "POST", "/api/app/compliance/check", h, `{"text":"`+text+`","platform":"douyin"}`)
	if r.Code != 200 || strings.Contains(r.Body.String(), "这不是JSON") {
		t.Fatalf("解析失败应吞掉给空: %d %s", r.Code, r.Body.String()[:min(300, len(r.Body.String()))])
	}
	// 短文案不送审（<10 字）：即使假上游有命中也不应出现
	llmUpstreamOverride = &llm.FakeUpstream{CompleteText: `[{"snippet":"x","reason":"y","action":"warn","suggestion":"z"}]`}
	r = do(a, "POST", "/api/app/compliance/check", h, `{"text":"好用","platform":"douyin"}`)
	if strings.Contains(r.Body.String(), `"snippet"`) {
		t.Fatalf("短文案不应送审: %s", r.Body.String())
	}
	// 改写：假上游产出 → rewritten + mocked 标
	llmUpstreamOverride = &llm.FakeUpstream{CompleteText: "这款产品用着不错，感兴趣可以看看"}
	r = do(a, "POST", "/api/app/compliance/rewrite", h, `{"text":"`+text+`","platform":"douyin"}`)
	if !strings.Contains(r.Body.String(), "用着不错") || !strings.Contains(r.Body.String(), `"mocked":true`) {
		t.Fatalf("改写: %s", r.Body.String()[:min(400, len(r.Body.String()))])
	}
	// 改写无渠道 → 501
	llmUpstreamOverride = nil
	r = do(a, "POST", "/api/app/compliance/rewrite", h, `{"text":"`+text+`","platform":"douyin"}`)
	if r.Code != 501 {
		t.Fatalf("改写无渠道应 501 得 %d", r.Code)
	}
}
