package api

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

func TestSkillsDomain(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "editor")
	tid := "t1"
	mem.Skills = []store.ContentSkillRec{
		{ID: "sk1", Slug: "builtin-a", Name: "内置", Enabled: true, IsBuiltin: true, Version: "1", PromptTemplate: "x {{content}}", OutputKind: "markdown"},
		{ID: "sk2", Slug: "custom-abc", Name: "自建", Enabled: true, TenantID: &tid, Version: "1.0.0", PromptTemplate: "y", OutputKind: "text"},
		{ID: "sk3", Slug: "other", Name: "别人的", Enabled: true, TenantID: strPtr("tX")},
		{ID: "sk4", Slug: "off", Name: "下架", Enabled: false, IsBuiltin: true},
	}
	// 安装与越权安装
	rec := do(a, "POST", "/api/app/skills/install", h, `{"skillId":"sk1"}`)
	if rec.Code != 200 || !mem.SkillInstalls["t1|sk1"] {
		t.Fatalf("install %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/skills/install", h, `{"skillId":"sk3"}`)
	if !strings.Contains(rec.Body.String(), "不能安装其他团队") {
		t.Fatalf("跨租户 %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/skills/install", h, `{"skillId":"sk4"}`)
	if !strings.Contains(rec.Body.String(), "不存在或已下架") {
		t.Fatalf("下架 %s", rec.Body.String())
	}
	do(a, "POST", "/api/app/skills/uninstall", h, `{"skillId":"sk1"}`)
	if mem.SkillInstalls["t1|sk1"] {
		t.Fatal("卸载未落")
	}
	// 创建：占位符闸 + 落库即安装
	rec = do(a, "POST", "/api/app/skills/create", h, `{"name":"n","description":"d","promptTemplate":"无占位","outputKind":"markdown"}`)
	if !strings.Contains(rec.Body.String(), "{{content}}") {
		t.Fatalf("占位符闸 %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/skills/create", h, `{"name":"新技能","description":"d","promptTemplate":"处理 {{content}}","outputKind":"text"}`)
	if rec.Code != 200 || len(mem.Skills) != 5 || !strings.HasPrefix(mem.Skills[4].Slug, "custom-c") {
		t.Fatalf("create %s skills=%v", rec.Body.String(), mem.Skills)
	}
	// 导出：剥前缀 + 版本补段
	rec = do(a, "POST", "/api/app/skills/export", h, `{"skillId":"sk2"}`)
	if !strings.Contains(rec.Body.String(), `\"slug\": \"abc\"`) || !strings.Contains(rec.Body.String(), "beaconPack") {
		t.Fatalf("export %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/skills/export", h, `{"skillId":"sk3"}`)
	if !strings.Contains(rec.Body.String(), "技能不存在") {
		t.Fatalf("export 越权 %s", rec.Body.String())
	}
	// ai-tools / procedure / recipe 删除
	mem.AiTools = []store.AiToolRec{{ID: "at1", WorkspaceID: "ws1", Status: "draft"}}
	mem.Procedures = []store.ProcedureRec{{ID: "p1", WorkspaceID: "ws1"}}
	mem.ScrapeRecipes = []store.ScrapeRecipeRow{{ID: "r1", WorkspaceID: "ws1"}}
	rec = do(a, "POST", "/api/app/skills/ai-tools/status", h, `{"id":"at1","status":"bogus"}`)
	if !strings.Contains(rec.Body.String(), "状态不合法") {
		t.Fatalf("status 闸 %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/skills/ai-tools/status", h, `{"id":"at1","status":"disabled"}`)
	if rec.Code != 200 || mem.AiTools[0].Status != "disabled" {
		t.Fatalf("status %s", rec.Body.String())
	}
	// saas 形态 enabled 报版本文案
	a.Cfg.Edition = "saas"
	rec = do(a, "POST", "/api/app/skills/ai-tools/status", h, `{"id":"at1","status":"enabled"}`)
	if !strings.Contains(rec.Body.String(), "这个版本不提供 AI 自写工具") {
		t.Fatalf("edition 闸 %s", rec.Body.String())
	}
	a.Cfg.Edition = "appliance"
	do(a, "POST", "/api/app/skills/procedures/delete", h, `{"id":"p1"}`)
	do(a, "POST", "/api/app/skills/recipes/delete", h, `{"id":"r1"}`)
	if len(mem.Procedures) != 0 || len(mem.ScrapeRecipes) != 0 {
		t.Fatal("删除未落")
	}
	// 批4后：import-url 无 URL 业务报错、market 无配置 501、procedures/run 无步骤业务报错、recipes/run-now 执行体闸门 501。
	for _, p := range []string{"/api/app/skills/market/fetch", "/api/app/skills/recipes/run-now"} {
		rec = do(a, "POST", p, h, `{}`)
		if rec.Code != 501 || !strings.Contains(rec.Body.String(), "not_migrated") {
			t.Fatalf("闸门 %s 得 %d %s", p, rec.Code, rec.Body.String())
		}
	}
	rec = do(a, "POST", "/api/app/skills/import-url", h, `{}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "URL 不合法") {
		t.Fatalf("import-url 无 URL 应业务报错: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/skills/procedures/run", h, `{}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "没有步骤") {
		t.Fatalf("procedures/run 无步骤应业务报错: %d %s", rec.Code, rec.Body.String())
	}
	// viewer 越权
	webSession(mem, "viewer")
	rec = do(a, "POST", "/api/app/skills/install", h, `{"skillId":"sk1"}`)
	if rec.Code != 403 {
		t.Fatalf("viewer 应403 得%d", rec.Code)
	}
}
