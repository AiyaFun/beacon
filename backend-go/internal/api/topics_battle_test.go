package api

import (
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/store"
)

// 合成验证（轮14-⑤）：作战卡同题/密度/锚点/轻量建议口径。
func TestBattleCardsSynthetic(t *testing.T) {
	now := time.Now()
	recent := now.Add(-24 * time.Hour)
	old := now.Add(-20 * 24 * time.Hour)
	posts := []store.BattlePostRow{
		{ID: "p1", CompetitorID: "c1", Platform: "douyin", Title: "新手如何快速涨粉实操", Metrics: `{"views":9000}`, PublishedAt: &recent},
		{ID: "p2", CompetitorID: "c1", Platform: "douyin", Title: "新手如何快速涨粉复盘", Metrics: `{"views":3000}`, PublishedAt: &old},
		{ID: "p3", CompetitorID: "c1", Platform: "douyin", Title: "完全无关的美食探店", Metrics: `{"views":99999}`, PublishedAt: &recent},
	}
	refs, rivals := matchReferences("新手如何快速涨粉指南", posts, now.Add(-72*time.Hour))
	if len(refs) != 2 || refs[0].Views != 9000 {
		t.Fatalf("同题参考口径: %+v", refs)
	}
	if rivals != 1 {
		t.Fatalf("72h 密度应 1 得 %d", rivals)
	}
	// benchmark：样本最多的平台，真实均播
	recs := []store.PublishRec{
		{Platform: "douyin", Metrics: `{"views":100}`},
		{Platform: "douyin", Metrics: `{"views":300}`},
		{Platform: "x", Metrics: `{"views":10000}`},
	}
	bm := pickBenchmark(recs)
	if bm == nil || bm["platform"] != "douyin" || bm["avgViews"] != 200 || bm["bestViews"] != 300.0 {
		t.Fatalf("锚点口径: %v", bm)
	}
	// 无播放 → null 不充数
	if pickBenchmark([]store.PublishRec{{Platform: "douyin", Metrics: `{}`}}) != nil {
		t.Fatalf("无播放应 null")
	}
	// 轻量建议：贵+废弃≥2 才给；占位分 55 不给
	c49, c55 := 49.0, 55.0
	if lightTrialAdvice(&c49, 2, []string{"xiaohongshu"}) == nil {
		t.Fatalf("双信号成立应给建议")
	}
	if lightTrialAdvice(&c55, 3, nil) != nil {
		t.Fatalf("占位分不应给建议")
	}
	if lightTrialAdvice(&c49, 1, nil) != nil {
		t.Fatalf("废弃<2 不应给建议")
	}
	// 端点空态
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	r := do(a, "GET", "/api/app/topics/battle-cards", h, "")
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"hasAny":false`) {
		t.Fatalf("battle-cards 空态: %d %s", r.Code, r.Body.String()[:min(300, len(r.Body.String()))])
	}
}
