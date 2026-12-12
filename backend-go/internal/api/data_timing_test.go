package api

import (
	"strings"
	"testing"
	"time"
)

// 合成验证（轮13 组2-①）：发布时段阈值与无日期口径。
func TestTimingSynthetic(t *testing.T) {
	at := func(day, hourUTC int) *time.Time {
		t := time.Date(2026, 10, day, hourUTC, 0, 0, 0, time.UTC)
		return &t
	}
	// 晚间（北京 19 点 = UTC 11 点）3 条高播 → best；清晨 2 条更高也不达阈值不下结论性 best
	recs := []timingRec{
		{PublishedAt: at(10, 11), Views: 900}, {PublishedAt: at(11, 11), Views: 1000}, {PublishedAt: at(12, 11), Views: 1100},
		{PublishedAt: at(10, 0), Views: 5000}, {PublishedAt: at(11, 0), Views: 5000},
		{PublishedAt: nil, Views: 700},
		{PublishedAt: at(12, 3), Views: 0},
	}
	out := analyzeTiming(recs)
	if out["conclusive"] != true {
		t.Fatalf("应可下结论: %v", out)
	}
	best := out["best"].(*timingSlot)
	if best.Key != "evening" || best.Sample != 3 || best.AvgViews != 1000 {
		t.Fatalf("best 口径: %+v", best)
	}
	if out["undated"] != 1 || out["sampleTotal"] != 5 {
		t.Fatalf("undated/sample: %v", out)
	}
	// 全部不足阈值 → conclusive=false、best=nil
	out2 := analyzeTiming([]timingRec{{PublishedAt: at(10, 11), Views: 100}, {PublishedAt: at(11, 0), Views: 100}})
	if out2["conclusive"] != false || out2["best"].(*timingSlot) != nil {
		t.Fatalf("小样本不应下结论: %v", out2)
	}
	// 端点冒烟（合成账号 acc1 无记录 → 空态不充数）
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	r := do(a, "GET", "/api/app/data/timing?range=all", h, "")
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"sampleTotal":0`) || !strings.Contains(r.Body.String(), `"conclusive":false`) {
		t.Fatalf("timing 空态: %d %s", r.Code, r.Body.String())
	}
}
