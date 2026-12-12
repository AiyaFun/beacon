package api

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
)

// 批1：studio LLM 类成功路（fake 上游）与结构化解析、无渠道闸门。
func TestStudioLLMRoutesWithFake(t *testing.T) {
	a, mem := testApp(t)
	seedStudioCtx(mem)
	h := webSession(mem, "owner")
	mem.Drafts = append(mem.Drafts, store.DraftRec{ID: "d1", AccountID: "acc1", Title: "省电稿", Platform: "douyin", Status: "editing"})
	mem.Versions = map[string][]store.VersionRec{"d1": {{Seq: 1, AuthorType: "human", Content: "原正文讲省电。"}}}
	llmUpstreamOverride = &llm.FakeUpstream{Text: "改写后的正文"}
	defer func() { llmUpstreamOverride = nil }()
	for _, tc := range []struct{ path, body, want string }{
		{"/api/app/studio/rewrite", `{"text":"原正文","platform":"douyin"}`, `"rewritten"`},
		{"/api/app/studio/deflavor", `{"text":"原正文"}`, `"text"`},
		{"/api/app/studio/coach/optimize", `{"text":"原正文","platform":"douyin"}`, `"optimized"`},
		{"/api/app/studio/derive", `{"text":"原正文","platform":"xiaohongshu"}`, `"derived"`},
		{"/api/app/studio/revise-by-advice", `{"text":"原正文","advice":"更短"}`, `"revised"`},
	} {
		rec := do(a, "POST", tc.path, h, tc.body)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), tc.want) {
			t.Fatalf("%s 应200含%s 得%d %s", tc.path, tc.want, rec.Code, rec.Body.String())
		}
	}
	// 结构化：title-matrix
	llmUpstreamOverride = &llm.FakeUpstream{Text: "```json\n{\"titles\":[{\"title\":\"题一\",\"angle\":\"对比\"}]}\n```"}
	rec := do(a, "POST", "/api/app/studio/title-matrix", h, `{"text":"正文","platform":"douyin"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "题一") {
		t.Fatalf("title-matrix %d %s", rec.Code, rec.Body.String())
	}
	// draft 落版本
	llmUpstreamOverride = &llm.FakeUpstream{Text: "新初稿正文"}
	before := len(mem.Versions["d1"])
	rec = do(a, "POST", "/api/app/studio/draft", h, `{"draftId":"d1","idea":"省电"}`)
	if rec.Code != 200 || len(mem.Versions["d1"]) != before+1 {
		t.Fatalf("draft 落库 %d %s versions=%v", rec.Code, rec.Body.String(), mem.Versions)
	}
	// export docx 本地渲染（不需 LLM）
	rec = do(a, "POST", "/api/app/studio/export-deliverable", h, `{"draftId":"d1","format":"docx"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"dataBase64"`) {
		t.Fatalf("export docx %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/studio/export-cards", h, `{"draftId":"d1"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"cards"`) {
		t.Fatalf("export cards %d %s", rec.Code, rec.Body.String())
	}
	// topics generate 落库
	llmUpstreamOverride = &llm.FakeUpstream{Text: `{"topics":[{"title":"新选题","angle":"对比","totalScore":80}]}`}
	nTopic := len(mem.AgentData.Topics)
	rec = do(a, "POST", "/api/app/topics/generate", h, `{}`)
	if rec.Code != 200 || len(mem.AgentData.Topics) != nTopic+1 {
		t.Fatalf("topics generate %d %s topics=%d", rec.Code, rec.Body.String(), len(mem.AgentData.Topics))
	}
	// data review 结构化
	llmUpstreamOverride = &llm.FakeUpstream{Text: `{"summary":"还行","strengths":["钩子"],"weaknesses":[],"nextActions":["继续"]}`}
	rec = do(a, "POST", "/api/app/data/generate-review", h, `{"text":"播放1000"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "还行") {
		t.Fatalf("review %d %s", rec.Code, rec.Body.String())
	}
}
