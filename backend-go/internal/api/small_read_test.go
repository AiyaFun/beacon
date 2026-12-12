package api

import (
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/store"
)

func TestBattleOverviewSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	now := time.Now()
	twoDaysAgo := now.Add(-2 * 24 * time.Hour)
	nineDaysAgo := now.Add(-9 * 24 * time.Hour)
	title1, title2 := "作品甲", "作品乙"
	mem.DataRecords = []store.PublishRec{
		{ID: "pr1", AccountID: "acc1", Platform: "douyin", Title: &title1, PublishedAt: &twoDaysAgo, Metrics: `{"views":5000,"completion":0.3,"likes":100,"comments":10,"shares":5,"collects":5}`},
		{ID: "pr2", AccountID: "acc1", Platform: "douyin", Title: &title2, PublishedAt: &nineDaysAgo, Metrics: `{"views":1000}`},
		{ID: "pr3", AccountID: "acc1", Platform: "douyin", Title: &title1, PublishedAt: nil, Metrics: `{"views":99999}`},
	}
	mem.TopicFulls = []store.TopicFull{
		{ID: "tp1", AccountID: "acc1", Title: "高潜题", Angle: "角度", Queue: "main", State: "recommended", TotalScore: 9, Scores: `{"personaFit":0.8}`},
		{ID: "tp2", AccountID: "acc1", Title: "草稿题", Queue: "main", State: "drafting", TotalScore: 10},
	}
	mem.AgentData = &store.AgentDataState{Watch: []store.AgentWatchRow{
		{WorkspaceID: "ws1", AgentCompetitorRow: store.AgentCompetitorRow{CompetitorID: "c1", Platform: "douyin", Name: "竞对甲"}},
	}}
	url := "https://example.com/p1"
	mem.BattlePosts = []store.BattlePostRow{
		{CompetitorID: "c1", Platform: "douyin", Title: "对标爆款", URL: &url, PublishedAt: &twoDaysAgo, Metrics: `{"views":88000}`},
	}
	rec := do(a, "GET", "/api/app/battle/overview", h, "")
	if rec.Code != 200 {
		t.Fatalf("battle: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{"高潜题", "对标爆款", "竞对甲", `"ownWorks7d":1`, `"watchedRivals":1`, `"hasRecommendations":true`, "近7天播放"} {
		if !strings.Contains(body, want) {
			t.Fatalf("battle 缺 %s: %s", want, body)
		}
	}
	// 无发布时间的 99999 不得进近7天播放（5000），也不得算进作品数
	if strings.Contains(body, "99999") || strings.Contains(body, "104999") {
		t.Fatalf("无发布时间记录泄漏进窗口: %s", body)
	}
	// 完播 0.3 < 0.4 → 低表现修复应出现作品甲
	if !strings.Contains(body, "完播率偏低") {
		t.Fatalf("低表现诊断缺失: %s", body)
	}
	rec = do(a, "GET", "/app-spa/battle", nil, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "battle/overview") {
		t.Fatalf("spa battle: %d", rec.Code)
	}
}

func TestRunsOverviewSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	now := time.Now()
	mem.AgentRuns = map[string]store.AgentRunRecord{
		"run1": {ID: "run1", WorkspaceID: "ws1", AccountID: "acc1", MemberID: "m1", Goal: "写一篇口播", Status: "done", Steps: 3, CreatedAt: now, UpdatedAt: now},
		"run2": {ID: "run2", WorkspaceID: "ws1", AccountID: "acc1", MemberID: "m1", Goal: "查数据", Status: "failed", CreatedAt: now, UpdatedAt: now},
	}
	mem.AgentSteps = map[string][]store.AgentStepRecord{
		"run1": {{Seq: 1, RunID: "run1", Kind: "tool_call", Tool: "search", OK: true}},
	}
	rec := do(a, "GET", "/api/app/runs/overview?run=run1", h, "")
	if rec.Code != 200 {
		t.Fatalf("runs: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{"写一篇口播", `"done":1`, `"failed":1`, `"tool":"search"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("runs 缺 %s: %s", want, body)
		}
	}
	rec = do(a, "GET", "/app-spa/runs", nil, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "runs/overview") {
		t.Fatalf("spa runs: %d", rec.Code)
	}
}

func TestWorkflowsOverviewSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	now := time.Now()
	mem.WfTemplates = []store.WfTemplateRec{
		{ID: "wt1", Slug: "daily", Name: "日更助手", Description: "每天出稿", Emoji: "🧩", Category: "general", IsBuiltin: true, Enabled: true},
	}
	mem.WfInstalls = map[string]bool{"t1|wt1": true}
	mem.Presets = []store.PresetRec{
		{ID: "ps1", TenantID: "t1", WorkspaceID: "ws1", Title: "一键选题", Goal: "给我选题", AuthMode: "confirm_each", Enabled: true},
	}
	errText := "模型超时"
	mem.Schedules = []store.ScheduleRec{
		{ID: "sc1", WorkspaceID: "ws1", AccountID: "acc1", TargetKind: "preset", AtHour: 9, AtMinute: 30, Weekdays: "1,2,3,4,5", Enabled: true, FailStreak: 3, LastError: &errText, CreatedBy: "m1"},
	}
	mem.WorkflowRuns = map[string]store.WorkflowRunRow{
		"wr1": {ID: "wr1", WorkspaceID: "ws1", Status: "done", TemplateID: "wt1", UpdatedAt: now},
	}
	mem.Knowledge = []store.KnowledgeRec{
		{ID: "kb1", WorkspaceID: "ws1", TemplateID: "wt1", SourceType: "material", SourceID: "s1", Purpose: "风格", Priority: 1, Enabled: true, CreatedBy: "m1"},
	}
	rec := do(a, "GET", "/api/app/workflows/overview", h, "")
	if rec.Code != 200 {
		t.Fatalf("workflows: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{"日更助手", `"installed":true`, "一键选题", "schedule_fail_streak", "模型超时", `"failStreak":3`} {
		if !strings.Contains(body, want) {
			t.Fatalf("workflows 缺 %s: %s", want, body)
		}
	}
	// 写面合成验证：卸载→再安装（既有端点，不触发外部渠道）
	rec = do(a, "POST", "/api/app/workflows/uninstall", h, `{"templateId":"wt1"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("uninstall: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "GET", "/api/app/workflows/overview", h, "")
	if !strings.Contains(rec.Body.String(), `"installed":false`) {
		t.Fatalf("卸载后 installed 未变: %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/workflows/schedules/toggle", h, `{"id":"sc1","enabled":false}`)
	if rec.Code != 200 {
		t.Fatalf("schedule toggle: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "GET", "/app-spa/workflows", nil, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "workflows/overview") {
		t.Fatalf("spa workflows: %d", rec.Code)
	}
}
