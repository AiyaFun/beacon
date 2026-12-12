package api

// 完整粗排 coarseRank（轮23-2）：对位 lib/topic/scoring.ts coarseRank + saturation.ts + bluesea.ts + hot/lifecycle.ts。
// 公式逐字：coarse = heat*0.30 + fit*0.40 + satFactor*0.15 + timeFactor*0.15 + 平台亲和*0.08；
// fit=max(词形,语义)（轮22-1 已接）；satFactor=1-|sat-center(demand)|*0.6（倒U，demand 把中心 0.5→0 推）；
// timeFactor 仅 lifecycle+firstSeenAt 齐备时按平台窗口衰减、否则 1；缺数据一律回 TS 缺省（sat 0、demand 0、heat 按批内 max 归一）。
// 不新造 TS 没有的因子。

import (
	"context"
	"math"
	"sort"
	"time"

	"iyunci.cn/beacon/internal/store"
)

type coarseCandidate struct {
	Title       string
	Heat        float64 // 归一后 0-1
	SourceType  string
	Lifecycle   string
	FirstSeenAt *time.Time
	Platform    string
	Demand      float64 // demandProxy（仅热榜项有）
}

const platformAffinityBonus = 0.08

// platformWindowHoursMap 复用 worker_channels.go 既有 platformWindowHours 表（与 TS PLATFORM_WINDOW_HOURS 同值）。
func platformWindowHoursFor(source string) float64 {
	if h, ok := platformWindowHours[source]; ok {
		return h
	}
	return 48
}

// timeDecayFactorGo 对位 timeDecayFactor：faded 0.1 / cooling 0.4 / 其余按新鲜度 0.3+0.7*freshness。
func timeDecayFactorGo(lifecycle string, firstSeenAt time.Time, source string, now time.Time) float64 {
	ageHours := now.Sub(firstSeenAt).Hours()
	window := platformWindowHoursFor(source)
	if lifecycle == "faded" {
		return 0.1
	}
	if lifecycle == "cooling" {
		return 0.4
	}
	freshness := math.Max(0, 1-ageHours/(window*1.5))
	return 0.3 + 0.7*freshness
}

// saturationCenter 对位 bluesea.saturationCenter：需求越强中心越靠 0。
func saturationCenter(demand float64) float64 {
	d := math.Min(1, math.Max(0, demand))
	return 0.5 - 0.5*d
}

// demandProxy 对位 bluesea.demandProxy：持续性（48h 拉满）与扩散（4 源拉满）各半；单源扩散为 0。
func demandProxy(hoursOnList float64, sourceCount int) float64 {
	persist := math.Min(1, math.Max(0, hoursOnList)/48)
	spread := math.Min(1, math.Max(0, float64(sourceCount-1)/3))
	return persist*0.5 + spread*0.5
}

// saturationFromTitles 对位 saturation.ts 纯函数：共享 ≥2 个 2-gram 计 1，计数 5 封顶 /5。
func saturationFromTitles(candidateTitles, postTitles []string) map[string]float64 {
	posts := make([]map[string]bool, len(postTitles))
	for i, t := range postTitles {
		posts[i] = textShingles(t)
	}
	out := map[string]float64{}
	for _, title := range candidateTitles {
		grams := textShingles(title)
		count := 0
		for _, p := range posts {
			overlap := 0
			for g := range grams {
				if p[g] {
					overlap++
					if overlap >= 2 {
						break
					}
				}
			}
			if overlap >= 2 {
				count++
			}
		}
		if count > 5 {
			count = 5
		}
		out[title] = float64(count) / 5
	}
	return out
}

// filterNichePosts 对位 P2-4 赛道过滤：同赛道样本 <8 条退回全局。
func filterNichePosts(postTitles []string, card personaCard) []string {
	broad := personaShinglesSet(card)
	core := textShingles(card.Niche)
	if len(broad) == 0 && len(core) == 0 {
		return postTitles
	}
	var kept []string
	for _, t := range postTitles {
		grams := textShingles(t)
		ok := false
		overlap := 0
		for g := range grams {
			if core[g] {
				ok = true
				break
			}
			if broad[g] {
				overlap++
				if overlap >= 2 {
					ok = true
					break
				}
			}
		}
		if ok {
			kept = append(kept, t)
		}
	}
	if len(kept) >= 8 {
		return kept
	}
	return postTitles
}

// coarseRankCandidates 完整粗排，返回候选下标序（分数降序，稳定）。
func coarseRankCandidates(cands []coarseCandidate, card personaCard, saturation, semantic map[string]float64, now time.Time) []int {
	shingles := personaShinglesSet(card)
	scores := make([]float64, len(cands))
	for i, c := range cands {
		sat := saturation[c.Title]
		satFactor := 1 - math.Abs(sat-saturationCenter(c.Demand))*0.6
		timeFactor := 1.0
		if c.Lifecycle != "" && c.FirstSeenAt != nil {
			timeFactor = timeDecayFactorGo(c.Lifecycle, *c.FirstSeenAt, c.SourceType, now)
		}
		fit := titleMatchScoreGo(c.Title, shingles)
		if sv, ok := semantic[c.Title]; ok && sv > fit {
			fit = sv
		}
		affinity := 0.0
		if c.Platform != "" {
			for _, p := range card.Platforms {
				if p == c.Platform {
					affinity = 1
					break
				}
			}
		}
		scores[i] = c.Heat*0.30 + fit*0.40 + satFactor*0.15 + timeFactor*0.15 + affinity*platformAffinityBonus
	}
	order := make([]int, len(cands))
	for i := range cands {
		order[i] = i
	}
	sort.SliceStable(order, func(x, y int) bool { return scores[order[x]] > scores[order[y]] })
	return order
}

// coarseSaturation 取近 72h 竞对标题算饱和度；取数失败/无数据回空表（sat 缺省 0，同 TS）。
func (a *App) coarseSaturation(ctx context.Context, titles []string, card personaCard) map[string]float64 {
	cs, ok := a.Store.(store.CoarseDataStore)
	if !ok || len(titles) == 0 {
		return map[string]float64{}
	}
	posts, err := cs.RecentCrawledTitles(ctx, time.Now().Add(-72*time.Hour))
	if err != nil || len(posts) == 0 {
		return map[string]float64{}
	}
	return saturationFromTitles(titles, filterNichePosts(posts, card))
}

// normalizeHeat 批内 max 归一（TS：Math.max(1, ...heat) 为除数）。
func normalizeHeat(raw []float64) []float64 {
	maxH := 1.0
	for _, h := range raw {
		if h > maxH {
			maxH = h
		}
	}
	out := make([]float64, len(raw))
	for i, h := range raw {
		out[i] = h / maxH
	}
	return out
}
