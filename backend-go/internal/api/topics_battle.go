package api

import (
	"encoding/json"
	"net/http"
	"sort"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── topics 作战卡（轮14-⑤）：对位 lib/topic/battlecard.ts buildBattleCards ──
// 只放事实不放预测：references（订阅竞对同题作品，共享 ≥2 个 2-gram 为同题，
// 近 30 天、按播放降序前 3）/ rivals（同题近 72h 条数=竞争密度）/
// bestSlot（自家历史最佳时段，复用轮13 时段分析、样本不足为 null）/
// benchmark（主力平台真实均播/最好/样本，无播放记录为 null）/
// lightTrial（制作成本分 <50 且废弃稿 ≥2 才给，措辞同 TS）。
// 任何一块无数据整块缺席（null/空），绝不填占位值。
// 与轮8 battle 的同题口径同源：textShingles + BattleRivalPosts 取数复用。
// 已知差：Go BattleRivalPosts 只取 publishedAt 在窗内的作品，
// TS 还含「无发布时间但 crawledAt 在窗内」的兜底，那批在 Go 侧不进参考（已注记）。

var lightPlatformSet = map[string]bool{"xiaohongshu": true, "wechat": true, "x": true, "weibo": true, "zhihu": true, "toutiao": true, "baijiahao": true}

func shingleOverlap(a, b map[string]bool) int {
	n := 0
	for g := range a {
		if b[g] {
			n++
		}
	}
	return n
}

type battleRef struct {
	Title    string  `json:"title"`
	URL      *string `json:"url"`
	Views    float64 `json:"views"`
	Platform string  `json:"platform"`
}

func matchReferences(title string, posts []store.BattlePostRow, rivalSince time.Time) ([]battleRef, int) {
	grams := textShingles(title)
	type hit struct {
		row   store.BattlePostRow
		views float64
	}
	var hits []hit
	rivals := 0
	for _, p := range posts {
		if shingleOverlap(grams, textShingles(p.Title)) < 2 {
			continue
		}
		v, _ := bViews(bParseMetrics(p.Metrics))
		hits = append(hits, hit{p, v})
		if p.PublishedAt != nil && !p.PublishedAt.Before(rivalSince) {
			rivals++
		}
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].views > hits[j].views })
	refs := []battleRef{}
	for i, h := range hits {
		if i >= 3 {
			break
		}
		refs = append(refs, battleRef{Title: h.row.Title, URL: h.row.URL, Views: h.views, Platform: h.row.Platform})
	}
	return refs, rivals
}

func pickBenchmark(recs []store.PublishRec) map[string]any {
	byPlatform := map[string][]float64{}
	for _, r := range recs {
		v := parseMetricsLite(r.Metrics).Views
		if v <= 0 {
			continue
		}
		byPlatform[r.Platform] = append(byPlatform[r.Platform], v)
	}
	var best map[string]any
	bestSample := -1
	for platform, views := range byPlatform {
		sum, mx := 0.0, 0.0
		for _, v := range views {
			sum += v
			if v > mx {
				mx = v
			}
		}
		if len(views) > bestSample {
			bestSample = len(views)
			best = map[string]any{"platform": platform, "avgViews": int(sum/float64(len(views)) + 0.5), "bestViews": mx, "sample": len(views)}
		}
	}
	return best
}

func lightTrialAdvice(cost *float64, abandoned int, lightPlatforms []string) any {
	if cost == nil || *cost >= 50 || abandoned < 2 {
		return nil
	}
	where := "先用图文或短文形态出一版试水"
	if len(lightPlatforms) > 0 {
		names := []string{}
		for _, p := range lightPlatforms {
			names = append(names, platformNameOf(p))
		}
		where = "先在" + joinSlash(names) + "发一版图文试水"
	}
	return "这条的制作成本评分只有 " + itoa(int(*cost+0.5)) + "，而你有 " + itoa(abandoned) + " 次「起了初稿没做完」的记录。建议" + where + "，数据达标再上重形态——把一次大投入拆成一次小下注。"
}

func joinSlash(parts []string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += " / "
		}
		out += p
	}
	return out
}

func (a *App) topicsBattleCards(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.view") {
		return
	}
	ctx := r.Context()
	ts, ok := a.Store.(store.TopicsReadStore)
	if !ok {
		notMigrated(w, "topics read store")
		return
	}
	sr, ok := a.Store.(store.SmallReadStore)
	if !ok {
		notMigrated(w, "battle read store")
		return
	}
	bs, ok := a.Store.(store.TopicsBattleStore)
	if !ok {
		notMigrated(w, "topics battle store")
		return
	}
	ws, ok := a.webAppStore(w)
	if !ok {
		return
	}
	topics, err := ts.TopicsFullByAccount(ctx, s.AccountID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	now := time.Now()
	watch, _ := sr.BattleWatch(ctx, s.WorkspaceID)
	var compIDs []string
	for _, wr := range watch {
		compIDs = append(compIDs, wr.CompetitorID)
	}
	posts, _ := sr.BattleRivalPosts(ctx, compIDs, now.Add(-30*24*time.Hour), 400)
	records, _ := ws.DataListRecords(ctx, s.AccountID)
	abandoned, _ := bs.AbandonedDraftCount(ctx, s.AccountID)

	trecs := []timingRec{}
	for _, rec := range records {
		trecs = append(trecs, timingRec{PublishedAt: rec.PublishedAt, Views: parseMetricsLite(rec.Metrics).Views})
	}
	timing := analyzeTiming(trecs)
	var bestSlot any
	if timing["conclusive"] == true {
		b := timing["best"].(*timingSlot)
		bestSlot = map[string]any{"label": b.Label, "avgViews": b.AvgViews, "sample": b.Sample}
	}
	benchmark := pickBenchmark(records)

	lightPlatforms := []string{}
	if ps, yes := a.Store.(store.PersonaReadStore); yes && s.AccountID != "" {
		rawCard, _, _ := ps.AccountPersonaRaw(ctx, s.AccountID)
		card := parsePersonaCard(rawCard)
		for _, p := range card.Platforms {
			if lightPlatformSet[p] {
				lightPlatforms = append(lightPlatforms, p)
			}
		}
	}

	cards := map[string]any{}
	hasAny := false
	for _, t := range topics {
		refs, rivals := matchReferences(t.Title, posts, now.Add(-72*time.Hour))
		var cost *float64
		var scores map[string]float64
		if json.Unmarshal([]byte(t.Scores), &scores) == nil {
			if c, ok := scores["cost"]; ok {
				cc := c
				cost = &cc
			}
		}
		card := map[string]any{"references": refs, "bestSlot": bestSlot, "rivals": rivals, "benchmark": benchmark,
			"lightTrial": lightTrialAdvice(cost, abandoned, lightPlatforms)}
		if len(refs) > 0 || bestSlot != nil || rivals > 0 || benchmark != nil || card["lightTrial"] != nil {
			hasAny = true
		}
		cards[t.ID] = card
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "cards": cards, "hasAny": hasAny,
		"note": "作战卡只放事实锚点不放预测；无发布时间的竞对作品在 Go 侧不进参考样本（TS 含 crawledAt 兜底）"})
}
