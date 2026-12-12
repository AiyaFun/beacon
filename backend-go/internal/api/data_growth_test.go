package api

import (
	"strings"
	"testing"
	"time"
)

// 合成验证（轮13 组2-③）：增长三纪律（两端观测/基准前置/负增长不钳）。
func TestGrowthSynthetic(t *testing.T) {
	now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
	from := now.Add(-7 * 24 * time.Hour)
	obs := []observation{
		{At: now.Add(-10 * 24 * time.Hour), Metrics: map[string]float64{"followers": 1000, "views": 5000}},
		{At: now.Add(-3 * 24 * time.Hour), Metrics: map[string]float64{"followers": 900}},
		{At: now.Add(-1 * 24 * time.Hour), Metrics: map[string]float64{"followers": 950, "views": 7000}},
	}
	g := growthOverWindow(obs, from, now, "followers")
	if g.Status != "ok" {
		t.Fatalf("status: %s", g.Status)
	}
	// 基准是窗口前 1000（carry-forward），净增 -50 如实（不钳 0）
	if g.Delta["followers"] != -50 {
		t.Fatalf("负增长口径: %v", g.Delta)
	}
	if g.Partial {
		t.Fatalf("有窗口前基准不应 partial")
	}
	// views 两端都有（5000→7000）应有数；若一端缺席进 unavailable
	if g.Delta["views"] != 2000 {
		t.Fatalf("views delta: %v unavail=%v", g.Delta, g.Unavail)
	}
	// 只有窗口内单点 → single-point 不是增长 0
	g2 := growthOverWindow([]observation{{At: now.Add(-time.Hour), Metrics: map[string]float64{"views": 10}}}, from, now, "views")
	if g2.Status != "single-point" || len(g2.Delta) != 0 {
		t.Fatalf("单点口径: %s %v", g2.Status, g2.Delta)
	}
	// 无数据 → no-data
	g3 := growthOverWindow(nil, from, now, "views")
	if g3.Status != "no-data" {
		t.Fatalf("空应 no-data: %s", g3.Status)
	}
	// 缺席键：基准有 likes、最新没 likes → unavailable 含 likes 且 delta 无 likes
	g4 := growthOverWindow([]observation{
		{At: now.Add(-10 * 24 * time.Hour), Metrics: map[string]float64{"likes": 5}},
		{At: now.Add(-time.Hour), Metrics: map[string]float64{"views": 3}},
	}, from, now, "views")
	found := false
	for _, k := range g4.Unavail {
		if k == "likes" {
			found = true
		}
	}
	if !found {
		t.Fatalf("缺席键应进 unavailable: %v", g4.Unavail)
	}
	if _, ok := g4.Delta["likes"]; ok {
		t.Fatalf("缺席键不应产数字")
	}
	// 端点空态
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	r := do(a, "GET", "/api/app/data/growth?window=7d", h, "")
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"hasAny":false`) {
		t.Fatalf("growth 空态: %d %s", r.Code, r.Body.String())
	}
}
