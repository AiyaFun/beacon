package api

import (
	"strings"
	"testing"
)

func TestIngestCompetitorWriteGate(t *testing.T) {
	a, _ := testApp(t)
	h := map[string]string{ingestH: "bcn_testtoken123"}
	// 未建档 + autoSubscribe 缺省（zod 在 TS 会填 true，但直接调用按 fail-closed；HTTP 层插件会显式传 true）
	rec := do(a, "POST", "/api/ingest/competitor", h, `{"platform":"douyin","handle":"nobody","posts":[]}`)
	if rec.Code != 404 {
		t.Fatalf("未建档应404 not_found, 得%d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", "/api/ingest/competitor", h, `{"platform":"douyin","handle":"rival1","autoSubscribe":true,"profile":{"name":"对手一号"},"posts":[{"platformItemId":"v1","title":"爆款","metrics":{"views":1000,"likes":10}}]}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"posts":1`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	// 二次回传合并 metrics 不覆盖旧键
	rec = do(a, "POST", "/api/ingest/competitor", h, `{"platform":"douyin","handle":"rival1","posts":[{"platformItemId":"v1","title":"爆款","metrics":{"comments":3}}]}`)
	if rec.Code != 200 {
		t.Fatalf("二次入库 %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", "/api/ingest/competitor", h, `{"platform":"nosuch","handle":"x"}`)
	if rec.Code != 400 {
		t.Fatalf("未知平台应400 得%d", rec.Code)
	}
}
func TestBrowserTaskCompleteStateMachine(t *testing.T) {
	a, mem := testApp(t)
	h := map[string]string{ingestH: "bcn_testtoken123"}
	// 先领活
	rec := do(a, "GET", "/api/ingest/tasks", h, "")
	if rec.Code != 200 {
		t.Fatalf("领活%d", rec.Code)
	}
	// 成功交活
	rec = do(a, "POST", "/api/ingest/tasks", h, `{"taskId":"bt1","ok":true,"result":"读完了"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"status":"done"`) {
		t.Fatalf("交活 %d %s", rec.Code, rec.Body.String())
	}
	// 重复交活应 409
	rec = do(a, "POST", "/api/ingest/tasks", h, `{"taskId":"bt1","ok":true}`)
	if rec.Code != 409 {
		t.Fatalf("重复交活应409 得%d %s", rec.Code, rec.Body.String())
	}
	// 失败可重试：新任务领后失败应回 pending（attempts<3 且 kind 可重试）
	mem.Tasks["bt2"] = mem.Tasks["bt1"]
	v := mem.Tasks["bt2"]
	v.ID = "bt2"
	v.Status = "pending"
	mem.Tasks["bt2"] = v
	rec = do(a, "GET", "/api/ingest/tasks", h, "")
	_ = rec
	rec = do(a, "POST", "/api/ingest/tasks", h, `{"taskId":"bt2","ok":false,"error":"网络抖动"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"status":"pending"`) {
		t.Fatalf("可重试失败应回pending %d %s", rec.Code, rec.Body.String())
	}
	// need_login 明确未迁
	rec = do(a, "POST", "/api/ingest/tasks", h, `{"taskId":"bt2","action":"need_login"}`)
	if rec.Code != 501 {
		t.Fatalf("need_login 应501 得%d", rec.Code)
	}
	// 缺 taskId
	rec = do(a, "POST", "/api/ingest/tasks", h, `{"ok":true}`)
	if rec.Code != 400 {
		t.Fatalf("%d", rec.Code)
	}
}
func TestSelfAccountsCreate(t *testing.T) {
	a, _ := testApp(t)
	h := map[string]string{ingestH: "bcn_testtoken123"}
	rec := do(a, "POST", "/api/ingest/self/accounts", h, `{"name":"二号","platform":"douyin","handle":"me2"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"created":true`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", "/api/ingest/self/accounts", h, `{"name":"二号","platform":"douyin","handle":"me2"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"created":false`) {
		t.Fatalf("重复建号应去重 %d %s", rec.Code, rec.Body.String())
	}
}
