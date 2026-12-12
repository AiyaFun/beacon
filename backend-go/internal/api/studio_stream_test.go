package api

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
	"iyunci.cn/beacon/internal/studio"
)

func seedStudioCtx(mem *store.Memory) {
	mem.AgentData = &store.AgentDataState{
		StudioAccounts: map[string]store.StudioAccountRow{
			"acc1": {ID: "acc1", PersonaCard: `{"name":"小艾"}`, StyleFingerprint: `{"voice":["直白"],"topic":["本地生活"]}`},
		},
		StudioTopics: []store.StudioTopicRow{
			{ID: "tp1", Title: "夏日省电指南", Angle: "讲电费账单", State: "accepted", TotalScore: 88, Rationale: "天热窗口期"},
		},
	}
}

func TestDraftStreamWithFakeUpstream(t *testing.T) {
	a, mem := testApp(t)
	seedStudioCtx(mem)
	h := webSession(mem, "owner")
	llmUpstreamOverride = &llm.FakeUpstream{Text: "# 夏日省电\n\n**空调**开 26 度最省电。"}
	defer func() { llmUpstreamOverride = nil }()
	rec := do(a, "POST", "/api/studio/draft/stream", h, `{"topicId":"tp1"}`)
	body := rec.Body.String()
	if rec.Code != 200 {
		t.Fatalf("应 200: %d %s", rec.Code, body)
	}
	for _, want := range []string{"event: meta", "event: delta", "event: done", `"seq":1`} {
		if !strings.Contains(body, want) {
			t.Fatalf("缺 %s: %s", want, body)
		}
	}
	// 版本已落库（tidy 后无 # 与 **）
	if len(mem.Versions) != 1 {
		t.Fatalf("应生成 1 份草稿版本: %v", mem.Versions)
	}
	for _, vs := range mem.Versions {
		if len(vs) != 1 || strings.Contains(vs[0].Content, "**") || vs[0].AuthorType != "ai" {
			t.Fatalf("版本不对: %+v", vs)
		}
	}
	// 选题已置 drafting
	found := false
	for _, tp := range mem.AgentData.StudioTopics {
		if tp.ID == "tp1" && tp.State == "drafting" {
			found = true
		}
	}
	if !found {
		t.Fatal("选题应置 drafting")
	}
	// 无渠道 → 501
	llmUpstreamOverride = nil
	rec = do(a, "POST", "/api/studio/draft/stream", h, `{"topicId":"tp1"}`)
	if rec.Code != 501 {
		t.Fatalf("无渠道应 501: %d", rec.Code)
	}
	// 无选题 → 400
	mem.AgentData.StudioTopics = nil
	llmUpstreamOverride = &llm.FakeUpstream{Text: "x"}
	rec = do(a, "POST", "/api/studio/draft/stream", h, `{}`)
	if rec.Code != 400 {
		t.Fatalf("无选题应 400: %d %s", rec.Code, rec.Body.String())
	}
	llmUpstreamOverride = nil
}

type fakeCoverEngine struct{}

func (fakeCoverEngine) Generate(_ interface{ Deadline() (interface{}, bool) }, _ string, _ studio.CoverSpec) ([]byte, string, error) {
	return nil, "", nil
}

func TestCoverVideoGatesAndFakes(t *testing.T) {
	a, mem := testApp(t)
	seedStudioCtx(mem)
	h := webSession(mem, "owner")
	mem.Drafts = []store.DraftRec{{ID: "d1", AccountID: "acc1", Title: "省电稿", Platform: "xiaohongshu", Status: "editing"}}
	mem.Versions = map[string][]store.VersionRec{"d1": {{Seq: 1, AuthorType: "human", Content: "正文写空调省电。"}}}
	// 无引擎 → 501（上下文闸门已过）
	rec := do(a, "POST", "/api/cover/generate", h, `{"draftId":"d1"}`)
	if rec.Code != 501 {
		t.Fatalf("无出图引擎应 501: %d %s", rec.Code, rec.Body.String())
	}
	// 草稿不存在 → 404
	rec = do(a, "POST", "/api/cover/generate", h, `{"draftId":"nope"}`)
	if rec.Code != 404 {
		t.Fatalf("应 404: %d", rec.Code)
	}
	// video：坏 URL → 400；无分析器 → 501
	rec = do(a, "POST", "/api/video/analyze", h, `{"url":"not a url"}`)
	if rec.Code != 400 {
		t.Fatalf("坏 URL 应 400: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", "/api/video/analyze", h, `{"url":"https://cdn.example.com/a.mp4"}`)
	if rec.Code != 501 {
		t.Fatalf("无分析器应 501: %d", rec.Code)
	}
}
