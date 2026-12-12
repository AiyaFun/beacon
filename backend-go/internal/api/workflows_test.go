package api

import (
	"os"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

func TestWorkflowsDomain(t *testing.T) {
	os.Setenv("BEACON_QUEUE", "local")
	defer os.Unsetenv("BEACON_QUEUE")
	a, mem := testApp(t)
	h := webSession(mem, "editor")
	tid := "t1"
	cfg := `{"systemPrompt":"人设","tools":["search"],"routines":[{"title":"日报","goal":"写日报","atHour":8,"weekdays":[1,2]}]}`
	mem.WfTemplates = []store.WfTemplateRec{
		{ID: "wt1", Slug: "bot-a", Name: "职能bot", Mode: "autonomous", IsBuiltin: true, Enabled: true, AgentConfig: &cfg},
		{ID: "wt2", Slug: "pipe", Name: "流水线", Mode: "pipeline", Enabled: true, TenantID: &tid, Steps: `[{"kind":"topic","count":6}]`, Persona: "写选题时派"},
	}
	// 安装/卸载
	rec := do(a, "POST", "/api/app/workflows/install", h, `{"templateId":"wt1"}`)
	if rec.Code != 200 || !mem.WfInstalls["t1|wt1"] {
		t.Fatalf("install %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/workflows/install", h, `{"templateId":"nope"}`)
	if !strings.Contains(rec.Body.String(), "模板不存在") {
		t.Fatalf("install 闸 %s", rec.Body.String())
	}
	// 建议定时：装后开启，建卡+定时；重复开启幂等
	rec = do(a, "POST", "/api/app/workflows/enable-routine", h, `{"templateId":"wt1","index":0}`)
	if rec.Code != 200 || len(mem.Presets) != 1 || len(mem.Schedules) != 1 {
		t.Fatalf("routine %s presets=%d sched=%d", rec.Body.String(), len(mem.Presets), len(mem.Schedules))
	}
	if mem.Schedules[0].AtHour != 8 || mem.Schedules[0].TargetKind != "task" {
		t.Fatalf("routine 定时 %+v", mem.Schedules[0])
	}
	rec = do(a, "POST", "/api/app/workflows/enable-routine", h, `{"templateId":"wt1","index":0}`)
	if len(mem.Presets) != 1 || len(mem.Schedules) != 1 {
		t.Fatalf("routine 幂等 presets=%d sched=%d", len(mem.Presets), len(mem.Schedules))
	}
	// 台账
	rec = do(a, "POST", "/api/app/workflows/ledger/write", h, `{"slug":"bot-a","key":"k1","value":"v1"}`)
	if rec.Code != 200 || len(mem.Ledger) != 1 {
		t.Fatalf("ledger %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/workflows/ledger/write", h, `{"slug":"nope","key":"k","value":"v"}`)
	if !strings.Contains(rec.Body.String(), "这个智能体不存在") {
		t.Fatalf("ledger slug闸 %s", rec.Body.String())
	}
	do(a, "POST", "/api/app/workflows/ledger/write", h, `{"slug":"bot-a","key":"k1","value":""}`)
	if len(mem.Ledger) != 0 {
		t.Fatal("ledger 写空应删")
	}
	mem.Ledger = append(mem.Ledger, store.LedgerRec{WorkspaceID: "ws1", BotSlug: "bot-a", Kind: "seen", Key: "u1"})
	rec = do(a, "POST", "/api/app/workflows/ledger/clear-seen", h, `{"slug":"bot-a"}`)
	if !strings.Contains(rec.Body.String(), `"cleared":1`) {
		t.Fatalf("clearSeen %s", rec.Body.String())
	}
	// 创建模板：职责闸 + steps 归一（缺省 count=6 已在导出可见）+ slug 撞名
	rec = do(a, "POST", "/api/app/workflows/create", h, `{"name":"新bot","steps":[{"kind":"topic"}]}`)
	if !strings.Contains(rec.Body.String(), "职责说明") {
		t.Fatalf("persona 闸 %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/workflows/create", h, `{"name":"新bot","persona":"写稿时派","steps":[{"kind":"topic"}]}`)
	if rec.Code != 200 || len(mem.WfTemplates) != 3 {
		t.Fatalf("create %s", rec.Body.String())
	}
	created := mem.WfTemplates[2]
	if !strings.Contains(created.Steps, `"count":6`) || !strings.HasPrefix(created.Slug, "t-t1-") {
		t.Fatalf("create 归一 steps=%s slug=%s", created.Steps, created.Slug)
	}
	rec = do(a, "POST", "/api/app/workflows/create", h, `{"name":"新bot","persona":"派","steps":[{"kind":"topic"}]}`)
	if len(mem.WfTemplates) != 4 || mem.WfTemplates[3].Slug != created.Slug+"-2" {
		t.Fatalf("slug 撞名 %+v", mem.WfTemplates[3])
	}
	// persona：内置不可改
	rec = do(a, "POST", "/api/app/workflows/persona", h, `{"templateId":"wt1","persona":"x"}`)
	if !strings.Contains(rec.Body.String(), "内置智能体的职责由平台维护") {
		t.Fatalf("persona 内置闸 %s", rec.Body.String())
	}
	// 导出/导入
	rec = do(a, "POST", "/api/app/workflows/export", h, `{"templateId":"wt2"}`)
	if !strings.Contains(rec.Body.String(), "beaconWorkflow") || !strings.Contains(rec.Body.String(), `\"count\": 6`) {
		t.Fatalf("export %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/workflows/import", h, `{"json":"{\"beaconWorkflow\":2,\"name\":\"导入的\",\"steps\":[{\"kind\":\"draft\"}]}"}`)
	if rec.Code != 200 || len(mem.WfTemplates) != 5 {
		t.Fatalf("import %s", rec.Body.String())
	}
	// preset：save/改/开关/删 + provider 闸
	rec = do(a, "POST", "/api/app/workflows/presets/save", h, `{"title":"卡1","goal":"做事","authMode":"preauthorized","preauthorizedTools":["a","a","b"]}`)
	if rec.Code != 200 || len(mem.Presets) != 2 || mem.Presets[1].PreauthorizedTools != `["a","b"]` {
		t.Fatalf("preset save %s presets=%+v", rec.Body.String(), mem.Presets)
	}
	pid := mem.Presets[1].ID
	rec = do(a, "POST", "/api/app/workflows/presets/save", h, `{"id":"`+pid+`","title":"卡1改","goal":"做事2"}`)
	if mem.Presets[1].Title != "卡1改" {
		t.Fatalf("preset update %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/workflows/presets/save", h, `{"title":"x","goal":"y","providerId":"missing"}`)
	if !strings.Contains(rec.Body.String(), "选的模型渠道不存在") {
		t.Fatalf("provider 闸 %s", rec.Body.String())
	}
	// schedule：整十分归一 + 上限 + skip-today
	rec = do(a, "POST", "/api/app/workflows/schedules/create", h, `{"templateId":"wt2","atHour":9,"atMinute":7,"weekdays":[1,1,9]}`)
	if rec.Code != 200 || len(mem.Schedules) != 2 {
		t.Fatalf("schedule create %s", rec.Body.String())
	}
	sc := mem.Schedules[1]
	if sc.AtMinute != 10 || sc.Weekdays != "[1]" {
		t.Fatalf("schedule 归一 %+v", sc)
	}
	rec = do(a, "POST", "/api/app/workflows/schedules/skip-today", h, `{"id":"`+sc.ID+`"}`)
	if rec.Code != 200 || mem.Schedules[1].LastStatus == nil || *mem.Schedules[1].LastStatus != "skipped_manual" {
		t.Fatalf("skip %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/workflows/schedules/skip-today", h, `{"id":"`+sc.ID+`"}`)
	if !strings.Contains(rec.Body.String(), "今天已经跑过或跳过了") {
		t.Fatalf("skip 重复闸 %s", rec.Body.String())
	}
	// 知识绑定：类型闸 + 标签闸 + upsert
	rec = do(a, "POST", "/api/app/workflows/knowledge/bind", h, `{"templateId":"wt1","sourceType":"bad","sourceId":"x"}`)
	if !strings.Contains(rec.Body.String(), "来源类型不合法") {
		t.Fatalf("knowledge 类型闸 %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/workflows/knowledge/bind", h, `{"templateId":"wt1","sourceType":"library_tag","sourceId":"a b"}`)
	if !strings.Contains(rec.Body.String(), "标签不能含逗号或空格") {
		t.Fatalf("knowledge 标签闸 %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/workflows/knowledge/bind", h, `{"templateId":"wt1","sourceType":"memory","sourceId":"*"}`)
	if rec.Code != 200 || len(mem.Knowledge) != 1 {
		t.Fatalf("knowledge bind %s", rec.Body.String())
	}
	kid := mem.Knowledge[0].ID
	do(a, "POST", "/api/app/workflows/knowledge/set-enabled", h, `{"id":"`+kid+`","enabled":false}`)
	if mem.Knowledge[0].Enabled {
		t.Fatal("knowledge 停用未落")
	}
	// 批6：export-support 已真导出（脱敏诊断包），带会话应 200 且含 json
	rec = do(a, "POST", "/api/app/workflows/health/export-support", h, `{}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"json"`) {
		t.Fatalf("export-support 应真导出, 得%d %s", rec.Code, rec.Body.String())
	}
	// viewer 越权
	webSession(mem, "viewer")
	rec = do(a, "POST", "/api/app/workflows/install", h, `{"templateId":"wt1"}`)
	if rec.Code != 403 {
		t.Fatalf("viewer 应403 得%d", rec.Code)
	}
}
