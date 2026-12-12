package api

import (
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/store"
)

func TestPublishOverviewSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	now := time.Now()
	mem.PublishPlans = []store.PublishPlanFull{
		{ID: "pl1", DraftID: "d1", DraftTitle: "稿一", Status: "open", CreatedAt: now, Tasks: []store.PublishTaskFull{
			{ID: "pt1", Platform: "douyin", Channel: "extension", Status: "ready", Title: "稿一", Extra: `{"tags":["a"]}`},
			{ID: "pt2", Platform: "wechat", Channel: "api", Status: "filled", Title: "稿一"},
		}},
		{ID: "pl2", DraftID: "d9", DraftTitle: "旧稿", Status: "done", CreatedAt: now.Add(-time.Hour), Tasks: []store.PublishTaskFull{
			{ID: "pt3", Platform: "x", Channel: "manual", Status: "published", Title: "旧稿"},
		}},
	}
	twoDaysAgo := now.Add(-2 * 24 * time.Hour)
	title := "作品甲"
	mem.DataRecords = []store.PublishRec{
		{ID: "pr1", AccountID: "acc1", Platform: "douyin", Title: &title, PublishedAt: &twoDaysAgo, Metrics: `{"views":10}`},
		{ID: "pr2", AccountID: "acc1", Platform: "douyin", Title: &title, PublishedAt: &twoDaysAgo, NeedsBackfill: true},
	}
	mem.WXCStatus = map[string]struct{ Status, LastError string }{"acc1": {Status: "ok"}}
	rec := do(a, "GET", "/api/app/publish/overview", h, "")
	if rec.Code != 200 {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{"稿一", "已填进后台，等你点发布", `"missingLink":1`, `"syncState":"synced"`, `"syncState":"missing-url"`, `"configured":true`, "接口直发", `"calibrated":false`} {
		if !strings.Contains(body, want) {
			t.Fatalf("publish 缺 %s: %s", want, body)
		}
	}
	// 回执记账：Memory 落库面是 mem.Publish（与 PG 的 PublishTask 表同契约），种一条 ready 任务验往返
	mem.Publish = append(mem.Publish, store.PublishTask{ID: "pt9", Platform: "douyin", Status: "ready", Title: "稿一"})
	rec = do(a, "POST", "/api/app/publish/task-receipt", h, `{"taskId":"pt9","status":"published","url":"https://example.com/v1"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("receipt: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/publish/task-receipt", h, `{"taskId":"pt9","status":"bogus"}`)
	if rec.Code != 400 {
		t.Fatalf("非法状态应 400: %d", rec.Code)
	}
	rec = do(a, "GET", "/app-spa/publish", nil, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "publish/overview") {
		t.Fatalf("spa publish: %d", rec.Code)
	}
}
