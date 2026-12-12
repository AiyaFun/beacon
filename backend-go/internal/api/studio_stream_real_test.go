package api

import (
	"os"
	"strings"
	"testing"
)

// 真调用集成（env 门控）：BEACON_REAL_LLM_TEST=1 且 BEACON_DEFAULT_LLM_* 已注入时才跑；
// 平时跳过，不消耗用量。验证 draft/stream 真上游流式 + 版本落库 + 记账落库（内存计数）。
func TestStudioDraftStreamRealEnv(t *testing.T) {
	if os.Getenv("BEACON_REAL_LLM_TEST") != "1" {
		t.Skip("未开 BEACON_REAL_LLM_TEST，跳过真调用")
	}
	a, mem := testApp(t)
	seedStudioCtx(mem)
	h := webSession(mem, "owner")
	before := len(mem.LlmCalls)
	rec := do(a, "POST", "/api/studio/draft/stream", h, `{"topicId":"tp1"}`)
	body := rec.Body.String()
	if rec.Code != 200 {
		t.Fatalf("真调用应 200: %d %s", rec.Code, body)
	}
	for _, want := range []string{"event: meta", "event: delta", "event: done"} {
		if !strings.Contains(body, want) {
			t.Fatalf("缺 %s: %s", want, body)
		}
	}
	if len(mem.Versions) == 0 {
		t.Fatal("真调用后应落草稿版本")
	}
	if len(mem.LlmCalls) <= before {
		t.Fatalf("记账应落库: before=%d after=%d", before, len(mem.LlmCalls))
	}
	t.Logf("记账行数 %d -> %d, 首行 fn/provider/model 已记录（值不打印）", before, len(mem.LlmCalls))
}
