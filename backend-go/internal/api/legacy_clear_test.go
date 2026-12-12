package api

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

func TestLegacyClearFour(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	// deletion-preview：owner 且有其他成员 → 硬拦
	mem.Members = []store.MemberRecord{
		{ID: "m1", TenantID: "t1", Name: "甲", Role: "owner"},
		{ID: "m2", TenantID: "t1", Name: "乙", Role: "editor"},
	}
	rec := do(a, "POST", "/api/app/settings/account/deletion-preview", h, `{}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"blocked"`) || !strings.Contains(rec.Body.String(), "还有 1 位其他成员") {
		t.Fatalf("应硬拦: %d %s", rec.Code, rec.Body.String())
	}
	// 只剩自己 → 36 项清单
	mem.Members = mem.Members[:1]
	mem.Drafts = []store.DraftRec{{ID: "d1", AccountID: "acc1", Title: "稿"}}
	rec = do(a, "POST", "/api/app/settings/account/deletion-preview", h, `{}`)
	body := rec.Body.String()
	if !strings.Contains(body, `"scope":"tenant"`) || !strings.Contains(body, `"key":"drafts"`) || !strings.Contains(body, `"blocked":null`) {
		t.Fatalf("清单不对: %s", body)
	}
	// read-run
	mem.WorkflowRuns = map[string]store.WorkflowRunRow{
		"wr1": {ID: "wr1", WorkspaceID: "ws1", Status: "done", StepIndex: 2, Log: `[{"kind":"llm","ok":true}]`},
	}
	rec = do(a, "POST", "/api/app/workflows/read-run", h, `{"runId":"wr1"}`)
	if !strings.Contains(rec.Body.String(), `"status":"done"`) {
		t.Fatalf("read-run 不对: %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/workflows/read-run", h, `{"runId":"nope"}`)
	if !strings.Contains(rec.Body.String(), "运行记录不存在") {
		t.Fatalf("应报不存在: %s", rec.Body.String())
	}
	// capability probe：model:route 无渠道 → 落 Mock 文案；channel → 如实闸门文案
	rec = do(a, "POST", "/api/app/skills/capability/probe", h, `{"id":"model:route"}`)
	if !strings.Contains(rec.Body.String(), "选路落在 Mock") {
		t.Fatalf("model:route 不对: %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/skills/capability/probe", h, `{"id":"channel:feishu"}`)
	if !strings.Contains(rec.Body.String(), "BEACON_BOT_TEST_SEND") {
		t.Fatalf("channel 探针应如实回: %s", rec.Body.String())
	}
	// bots/reveal：不存在 → error；viewer 无 byok.manage → 拒绝
	rec = do(a, "POST", "/api/app/settings/bots/reveal", h, `{"id":"nope"}`)
	if !strings.Contains(rec.Body.String(), "集成不存在") {
		t.Fatalf("reveal 不对: %s", rec.Body.String())
	}
	hv := webSession(mem, "viewer")
	rec = do(a, "POST", "/api/app/settings/bots/reveal", hv, `{"id":"nope"}`)
	if strings.Contains(rec.Body.String(), `"secrets"`) {
		t.Fatalf("viewer 不应拿到 secrets: %s", rec.Body.String())
	}
}
