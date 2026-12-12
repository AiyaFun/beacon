package api

import (
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/store"
)

func TestDataOverviewParitySynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	now := time.Now()
	old := now.Add(-40 * 24 * time.Hour)
	// r1: 记录 metrics 是手填小值，快照里官方同日大值——权威口径应取快照
	src := "tikhub"
	t1, t2, t3, t4 := "甲", "乙", "丙", "别人的"
	mem.DataRecords = []store.PublishRec{
		{ID: "r1", AccountID: "acc1", Platform: "douyin", Title: &t1, PublishedAt: &now, Metrics: `{"views":10}`, FromRecommend: true,
			Snapshots: []store.SnapshotRec{{TakenAt: now, Metrics: `{"views":5000,"likes":100}`, Source: &src}}},
		{ID: "r2", AccountID: "acc1", Platform: "douyin", Title: &t2, PublishedAt: &old, Metrics: `{"views":1000}`},
		{ID: "r3", AccountID: "acc1", Platform: "bilibili", Title: &t3, Metrics: `{"views":7}`},
		{ID: "r4", AccountID: "other1", Platform: "douyin", Title: &t4, PublishedAt: &now, Metrics: `{"views":1}`},
	}
	mem.Accounts["ws1"] = []store.Account{{ID: "acc1", Name: "主号", Platform: "douyin", Status: "active"}, {ID: "other1", Name: "副号", Platform: "douyin", Status: "active"}}
	rec := do(a, "GET", "/api/app/data/overview?range=30d&platform=all", h, "")
	if rec.Code != 200 {
		t.Fatalf("overview: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	// 30d 窗口:只有 r1（r2 在 40 天前、r3 无发布时间）
	for _, want := range []string{`"totalViews":5000`, `"publishCount":1`, `"adoptedPublished":1`, `"undatedOutsideRange":1`, `"totalRecords":3`, "副号"} {
		if !strings.Contains(body, want) {
			t.Fatalf("overview 缺 %s: %s", want, body)
		}
	}
	// 全部窗口:三条都进
	rec = do(a, "GET", "/api/app/data/overview?range=all", h, "")
	if !strings.Contains(rec.Body.String(), `"publishCount":3`) || !strings.Contains(rec.Body.String(), `"totalViews":6007`) {
		t.Fatalf("all 窗口: %s", rec.Body.String())
	}
	// 平台筛选
	rec = do(a, "GET", "/api/app/data/overview?range=all&platform=bilibili", h, "")
	if !strings.Contains(rec.Body.String(), `"publishCount":1`) {
		t.Fatalf("platform 筛选: %s", rec.Body.String())
	}
	// SPA 壳
	rec = do(a, "GET", "/app-spa/data", nil, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "来源优先级") {
		t.Fatalf("spa data: %d", rec.Code)
	}
}
