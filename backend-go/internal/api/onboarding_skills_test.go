package api

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

func TestOnboardingSkillsSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	tid := "t1"
	mem.Skills = []store.ContentSkillRec{
		{ID: "sk1", Slug: "hook", Name: "钩子工坊", Description: "写开头", Emoji: "🪝", Platform: "douyin", Category: "写作", OutputKind: "draft", IsBuiltin: true, Enabled: true},
		{ID: "sk2", Slug: "mine", Name: "我的技能", Description: "自教的活", IsBuiltin: false, Enabled: true, TenantID: &tid},
		{ID: "sk3", Slug: "off", Name: "已下架", Enabled: false, IsBuiltin: true},
	}
	mem.SkillInstalls = map[string]bool{"t1|sk1": true}
	mem.ProceduresSeed = []struct {
		WorkspaceID string
		Row         store.ProcedureFull
	}{{WorkspaceID: "ws1", Row: store.ProcedureFull{ID: "p1", Name: "晨间流程", Description: "每天早上", UsedCount: 3, Steps: []map[string]string{{"tool": "read_hotlists", "why": "先看榜"}}}}}
	mem.RecipesSeed = []struct {
		WorkspaceID string
		Row         store.RecipeFull
	}{{WorkspaceID: "ws1", Row: store.RecipeFull{ID: "rc1", Name: "竞品抓取", Status: "active", Fields: []string{"标题"}, Total: 0}}}
	mem.AiToolsSeed = []struct {
		WorkspaceID string
		Row         store.AiToolFull
	}{{WorkspaceID: "ws1", Row: store.AiToolFull{ID: "tl1", Name: "t", Label: "自写甲", Code: "return 1", Status: "pending"}}}
	rec := do(a, "GET", "/api/app/skills/overview", h, "")
	if rec.Code != 200 {
		t.Fatalf("skills: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{"钩子工坊", `"installed":true`, "晨间流程", "read_hotlists", "竞品抓取", "自写甲", "return 1", `"total":2`, `"custom":1`} {
		if !strings.Contains(body, want) {
			t.Fatalf("skills 缺 %s: %s", want, body)
		}
	}
	if strings.Contains(body, "已下架") {
		t.Fatalf("停用技能不应出现: %s", body)
	}
	// 安装往返（既有端点）
	rec = do(a, "POST", "/api/app/skills/install", h, `{"skillId":"sk2"}`)
	if rec.Code != 200 || !mem.SkillInstalls["t1|sk2"] {
		t.Fatalf("install: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "GET", "/api/app/onboarding/overview", h, "")
	body = rec.Body.String()
	for _, want := range []string{"职场成长", "小红书", `"maxPlatforms":5`, `"demo":false`} {
		if !strings.Contains(body, want) {
			t.Fatalf("onboarding 缺 %s: %s", want, body)
		}
	}
	for _, spa := range []string{"/app-spa/onboarding", "/app-spa/skills"} {
		if rec = do(a, "GET", spa, nil, ""); rec.Code != 200 {
			t.Fatalf("spa %s: %d", spa, rec.Code)
		}
	}
}
