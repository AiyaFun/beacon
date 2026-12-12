package api

import (
	"context"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
	"iyunci.cn/beacon/internal/workflow"
)

func TestWfStartWithFakeExecutor(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	tid := "t1"
	mem.WfTemplates = []store.WfTemplateRec{
		{ID: "wt9", Slug: "pipe9", Name: "流水线9", Mode: "pipeline", Enabled: true, TenantID: &tid,
			Steps: `[{"kind":"topic","count":2},{"kind":"notify"}]`},
	}
	workflowExecutorOverride = workflow.ExecutorFunc(func(_ context.Context, _ *store.WorkflowRunRow, s workflow.Step) (string, error) {
		return "fake 跑完", nil
	})
	defer func() { workflowExecutorOverride = nil }()
	rec := do(a, "POST", "/api/app/workflows/start", h, `{"templateId":"wt9"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"status":"done"`) {
		t.Fatalf("start 不对: %d %s", rec.Code, rec.Body.String())
	}
	if len(mem.WorkflowRuns) != 1 {
		t.Fatalf("运行行未落库: %v", mem.WorkflowRuns)
	}
	for _, run := range mem.WorkflowRuns {
		if run.Status != "done" || !strings.Contains(run.Log, "fake 跑完") {
			t.Fatalf("运行不对: %+v", run)
		}
	}
	// 模板不存在
	rec = do(a, "POST", "/api/app/workflows/start", h, `{"templateId":"nope"}`)
	if !strings.Contains(rec.Body.String(), "模板不存在") {
		t.Fatalf("应报模板不存在: %s", rec.Body.String())
	}
}

func TestStudioRunSkillWithFakeUpstream(t *testing.T) {
	a, mem := testApp(t)
	seedStudioCtx(mem)
	h := webSession(mem, "owner")
	mem.Drafts = []store.DraftRec{{ID: "d1", AccountID: "acc1", Title: "省电稿", Platform: "douyin", Status: "editing"}}
	mem.Versions = map[string][]store.VersionRec{"d1": {{Seq: 1, AuthorType: "human", Content: "正文写空调省电。"}}}
	mem.Skills = []store.ContentSkillRec{
		{ID: "sk1", Slug: "rewrite", Name: "口语改写", Enabled: true, IsBuiltin: true, PromptTemplate: "把{{content}}改口语", OutputKind: "markdown"},
	}
	mem.SkillInstalls = map[string]bool{"t1|sk1": true}
	// 未安装时先验闸：删安装应报未安装
	llmUpstreamOverride = &llm.FakeUpstream{CompleteText: "改好的口语版"}
	defer func() { llmUpstreamOverride = nil }()
	rec := do(a, "POST", "/api/app/studio/run-skill", h, `{"draftId":"d1","skillId":"sk1"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "改好的口语版") {
		t.Fatalf("run-skill 不对: %d %s", rec.Code, rec.Body.String())
	}
	delete(mem.SkillInstalls, "t1|sk1")
	rec = do(a, "POST", "/api/app/studio/run-skill", h, `{"draftId":"d1","skillId":"sk1"}`)
	if !strings.Contains(rec.Body.String(), "还没安装") {
		t.Fatalf("未安装闸不对: %s", rec.Body.String())
	}
	// 无渠道 → 501
	llmUpstreamOverride = nil
	mem.SkillInstalls["t1|sk1"] = true
	rec = do(a, "POST", "/api/app/studio/run-skill", h, `{"draftId":"d1","skillId":"sk1"}`)
	if rec.Code != 501 {
		t.Fatalf("无渠道应 501: %d %s", rec.Code, rec.Body.String())
	}
}
