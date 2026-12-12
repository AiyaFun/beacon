package api

// 完整粗排合成验证（轮23-2）：因子逐个生效、缺数据回 TS 缺省、不新造因子。

import (
	"math"
	"testing"
	"time"
)

func TestCoarseRankFactorsSynthetic(t *testing.T) {
	now := time.Date(2026, 10, 19, 9, 0, 0, 0, time.Local)
	card := personaCard{Niche: "健身", Identity: "健身教练", ValueProp: "增肌", CanDo: []string{"健身教程"}, Platforms: []string{"douyin"}}
	fresh := now.Add(-2 * time.Hour)
	old := now.Add(-200 * time.Hour)
	cands := []coarseCandidate{
		{Title: "路人甲的日常vlog记录", Heat: 0.2, SourceType: "weibo", Lifecycle: "faded", FirstSeenAt: &old, Platform: "weibo"},
		{Title: "健身增肌教程大全", Heat: 0.2, SourceType: "douyin", Lifecycle: "rising", FirstSeenAt: &fresh, Platform: "douyin"},
	}
	order := coarseRankCandidates(cands, card, map[string]float64{}, map[string]float64{}, now)
	if order[0] != 1 {
		t.Fatalf("fit+时效+平台亲和应把健身条抬到第一: %v", order)
	}
	// heat 因子：同等条件下高 heat 胜
	cands2 := []coarseCandidate{
		{Title: "健身甲", Heat: 0.1, SourceType: "douyin"},
		{Title: "健身乙", Heat: 0.9, SourceType: "douyin"},
	}
	if o := coarseRankCandidates(cands2, card, nil, nil, now); o[0] != 1 {
		t.Fatalf("heat 因子未生效: %v", o)
	}
	// 饱和倒U：sat=0.5（中心）在 demand=0 时最优；sat=1 红海降分
	cands3 := []coarseCandidate{
		{Title: "健身红海题", Heat: 0.5, SourceType: "douyin"},
		{Title: "健身适中题", Heat: 0.5, SourceType: "douyin"},
	}
	sat := map[string]float64{"健身红海题": 1, "健身适中题": 0.5}
	if o := coarseRankCandidates(cands3, card, sat, nil, now); o[0] != 1 {
		t.Fatalf("饱和倒U未生效: %v", o)
	}
	// demand 把中心推向 0：demand 拉满时 sat=0 反而最优
	cands4 := []coarseCandidate{
		{Title: "健身红海题", Heat: 0.5, SourceType: "douyin", Demand: 1},
		{Title: "健身空白题", Heat: 0.5, SourceType: "douyin", Demand: 1},
	}
	sat4 := map[string]float64{"健身红海题": 1, "健身空白题": 0}
	if o := coarseRankCandidates(cands4, card, sat4, nil, now); o[0] != 1 {
		t.Fatalf("demand 推中心未生效: %v", o)
	}
	// 缺数据回落：无 lifecycle/heat 时不崩、fit 仍主导
	cands5 := []coarseCandidate{{Title: "无关条目"}, {Title: "健身增肌教程大全"}}
	if o := coarseRankCandidates(cands5, card, nil, nil, now); o[0] != 1 {
		t.Fatalf("缺数据回落异常: %v", o)
	}
	// 子函数口径
	if got := saturationFromTitles([]string{"健身增肌教程"}, []string{"健身增肌教程分享", "健身增肌教程二", "无关"}); math.Abs(got["健身增肌教程"]-0.4) > 1e-9 {
		t.Fatalf("saturation: %v", got)
	}
	if d := demandProxy(48, 4); d != 1 {
		t.Fatalf("demand 拉满应为 1: %v", d)
	}
	if d := demandProxy(0, 1); d != 0 {
		t.Fatalf("demand 缺省应为 0: %v", d)
	}
	if f := timeDecayFactorGo("faded", old, "douyin", now); f != 0.1 {
		t.Fatalf("faded 时效: %v", f)
	}
	if n := normalizeHeat([]float64{50, 100}); n[1] != 1 || n[0] != 0.5 {
		t.Fatalf("heat 归一: %v", n)
	}
}
