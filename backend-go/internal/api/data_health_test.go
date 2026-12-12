package api

import (
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/store"
)

// 合成验证（轮13 组2-②）：数据体检四类口径。
func TestHealthSynthetic(t *testing.T) {
	now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
	daysAgo := func(n int) *time.Time {
		t := now.Add(-time.Duration(n) * 24 * time.Hour)
		return &t
	}
	title := func(s string) *string { return &s }
	recs := []store.PublishRec{
		{ID: "h1", Platform: "douyin", Title: title("缺链作品标题"), PublishedAt: daysAgo(5), NeedsBackfill: true, Metrics: `{"views":10}`},
		{ID: "h2", Platform: "douyin", Title: title("重复标题作品甲"), PublishedAt: daysAgo(5), Metrics: `{"views":10}`},
		{ID: "h3", Platform: "douyin", Title: title("重复标题作品甲"), PublishedAt: daysAgo(5), Metrics: `{"views":20}`},
		{ID: "h4", Platform: "douyin", Title: title("回退作品标题乙"), PublishedAt: daysAgo(9), Metrics: `{"views":100}`, Snapshots: []store.SnapshotRec{
			{TakenAt: now.Add(-48 * time.Hour), Metrics: `{"views":1000}`},
			{TakenAt: now.Add(-24 * time.Hour), Metrics: `{"views":800}`},
		}},
		{ID: "h5", Platform: "douyin", Title: title("僵尸作品标题丙"), PublishedAt: daysAgo(40), Metrics: `{}`},
		{ID: "h6", Platform: "douyin", Title: title("正常作品标题丁"), PublishedAt: daysAgo(2), Metrics: `{"views":50}`},
	}
	issues := checkDataHealth(recs, now)
	byKind := map[string]healthIssue{}
	for _, is := range issues {
		byKind[is.Kind] = is
	}
	if len(issues) != 4 {
		t.Fatalf("应四类齐: %+v", issues)
	}
	if byKind["missing_link"].RefIDs[0] != "h1" || byKind["duplicate"].Title == "" || len(byKind["duplicate"].RefIDs) != 2 {
		t.Fatalf("缺链/重复: %+v", byKind)
	}
	if len(byKind["anomaly"].RefIDs) != 1 || byKind["anomaly"].RefIDs[0] != "h4" {
		t.Fatalf("回退: %+v", byKind["anomaly"])
	}
	if len(byKind["stale"].RefIDs) != 1 || byKind["stale"].RefIDs[0] != "h5" {
		t.Fatalf("僵尸: %+v", byKind["stale"])
	}
	// 短标题不参与重复判定
	short := []store.PublishRec{
		{ID: "s1", Platform: "douyin", Title: title("更新"), PublishedAt: daysAgo(1), Metrics: `{"views":1}`},
		{ID: "s2", Platform: "douyin", Title: title("更新"), PublishedAt: daysAgo(1), Metrics: `{"views":1}`},
	}
	for _, is := range checkDataHealth(short, now) {
		if is.Kind == "duplicate" {
			t.Fatalf("短标题误报重复")
		}
	}
	// 端点冒烟：空账号空态
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	r := do(a, "GET", "/api/app/data/health", h, "")
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"issues":[]`) {
		t.Fatalf("health 空态: %d %s", r.Code, r.Body.String())
	}
}
