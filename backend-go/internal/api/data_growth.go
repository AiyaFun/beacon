package api

import (
	"encoding/json"
	"net/http"
	"sort"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── 增长/粉丝曲线（轮13 组2-③）：对位 lib/insight/growth.ts growthOverWindow +
// growth-rows.ts loadSelfGrowth + ingest/own-account.ts followerSeries ──
// 纪律同源：①两端都观测到才算增长，缺席键进 unavailable 不产数字；②基准取窗口前
// 最近观测（carry-forward），落在窗口内标 partial（下界）；③负增长如实不钳 0；
// 单点 status=single-point 不冒充「增长 0」；无数据给空行不充数。
// 窗口 24h/7d/30d（默认 7d），往前多取 60 天找基准。

var growthKeys = []string{"views", "likes", "comments", "shares", "collects", "danmaku", "coins", "impressions", "followers"}

type observation struct {
	At      time.Time
	Metrics map[string]float64
}

func parseMetricsMap(raw string) map[string]float64 {
	out := map[string]float64{}
	var m map[string]any
	if json.Unmarshal([]byte(raw), &m) != nil {
		return out
	}
	for _, k := range growthKeys {
		if v, ok := m[k].(float64); ok {
			out[k] = v
		}
	}
	return out
}

func diffObservations(prev, cur map[string]float64) (map[string]float64, []string) {
	delta := map[string]float64{}
	unavailable := []string{}
	for _, k := range growthKeys {
		a, aok := prev[k]
		b, bok := cur[k]
		if !aok || !bok {
			if aok || bok {
				unavailable = append(unavailable, k)
			}
			continue
		}
		delta[k] = b - a
	}
	return delta, unavailable
}

type growthSummary struct {
	Status   string
	Baseline *observation
	Latest   *observation
	Delta    map[string]float64
	Unavail  []string
	Partial  bool
	Points   []growthPoint
}

type growthPoint struct {
	At    time.Time
	Value *float64
	Delta map[string]float64
}

func growthOverWindow(obs []observation, from, to time.Time, primaryKey string) growthSummary {
	sorted := append([]observation{}, obs...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].At.Before(sorted[j].At) })
	var inWindow, before []observation
	for _, o := range sorted {
		if o.At.Before(from) {
			before = append(before, o)
		} else if !o.At.After(to) {
			inWindow = append(inWindow, o)
		}
	}
	var carried, baseline, latest *observation
	if len(before) > 0 {
		carried = &before[len(before)-1]
	}
	if carried != nil {
		baseline = carried
	} else if len(inWindow) > 0 {
		baseline = &inWindow[0]
	}
	if len(inWindow) > 0 {
		latest = &inWindow[len(inWindow)-1]
	}
	partial := carried == nil && len(inWindow) > 0
	points := []growthPoint{}
	prev := carried
	for _, o := range inWindow {
		cp := o
		p := growthPoint{At: o.At}
		if v, ok := o.Metrics[primaryKey]; ok {
			vv := v
			p.Value = &vv
		}
		if prev != nil {
			p.Delta, _ = diffObservations(prev.Metrics, o.Metrics)
		}
		points = append(points, p)
		_ = cp
		prev = &o
	}
	if baseline == nil || latest == nil {
		return growthSummary{Status: "no-data", Delta: map[string]float64{}, Unavail: []string{}, Partial: partial, Points: points, Baseline: baseline, Latest: latest}
	}
	if baseline == latest {
		return growthSummary{Status: "single-point", Delta: map[string]float64{}, Unavail: []string{}, Partial: partial, Points: points, Baseline: baseline, Latest: latest}
	}
	delta, unavail := diffObservations(baseline.Metrics, latest.Metrics)
	return growthSummary{Status: "ok", Delta: delta, Unavail: unavail, Partial: partial, Points: points, Baseline: baseline, Latest: latest}
}

var roundedPlatforms = map[string]bool{"bilibili": true, "douyin": true, "xiaohongshu": true, "wechat": true, "shipinhao": true, "tiktok": true}

func isApproximate(platform string, values []float64) bool {
	if !roundedPlatforms[platform] {
		return false
	}
	for _, v := range values {
		if v >= 10000 || v <= -10000 {
			return true
		}
	}
	return false
}

func growthWindowRange(key string, now time.Time) (time.Time, time.Time) {
	hours := 24 * 7
	switch key {
	case "24h":
		hours = 24
	case "30d":
		hours = 24 * 30
	}
	return now.Add(-time.Duration(hours) * time.Hour), now
}

func (a *App) dataGrowth(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.view") {
		return
	}
	ws, ok := a.webAppStore(w)
	if !ok {
		return
	}
	gs, ok := a.Store.(store.DataGrowthStore)
	if !ok {
		notMigrated(w, "data growth store")
		return
	}
	ctx := r.Context()
	q := r.URL.Query()
	windowKey := q.Get("window")
	if windowKey != "24h" && windowKey != "30d" {
		windowKey = "7d"
	}
	now := time.Now()
	from, to := growthWindowRange(windowKey, now)
	lookback := from.Add(-60 * 24 * time.Hour)
	loc, _ := time.LoadLocation("Asia/Shanghai")
	if loc == nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	lookbackKey := lookback.In(loc).Format("2006-01-02")

	rows := []map[string]any{}
	hasAny := false
	emit := func(id, name, platform string, obs []observation, forceFollowers bool) {
		// 主轴：有播放看播放，没有看点赞；账号级有粉丝时固定看粉丝
		primary := "likes"
		for _, o := range obs {
			if _, ok := o.Metrics["views"]; ok {
				primary = "views"
				break
			}
		}
		primaryLabel := map[string]string{"views": "播放", "likes": "点赞", "followers": "粉丝"}[primary]
		if forceFollowers {
			hasF := false
			for _, o := range obs {
				if _, ok := o.Metrics["followers"]; ok {
					hasF = true
				}
			}
			if hasF {
				primary, primaryLabel = "followers", "粉丝"
			}
		}
		g := growthOverWindow(obs, from, to, primary)
		if g.Status != "no-data" {
			hasAny = true
		}
		vals := []float64{}
		for _, o := range obs {
			if v, ok := o.Metrics[primary]; ok {
				vals = append(vals, v)
			}
		}
		pts := []map[string]any{}
		for _, p := range g.Points {
			pts = append(pts, map[string]any{"at": p.At, "value": p.Value})
		}
		var baseline any
		if g.Baseline != nil {
			baseline = g.Baseline.Metrics
		}
		rows = append(rows, map[string]any{
			"id": id, "name": name, "platform": platform, "scope": "self",
			"status": g.Status, "partial": g.Partial, "unavailable": g.Unavail,
			"delta": g.Delta, "baseline": baseline, "points": pts,
			"primaryKey": primary, "primaryLabel": primaryLabel,
			"approximate": isApproximate(platform, vals),
		})
	}

	// 账号级（涨粉在前，按平台分行）
	stats, _ := gs.AccountDailyStats(ctx, s.AccountID, lookbackKey)
	byPlatform := map[string][]observation{}
	platformOrder := []string{}
	for _, st := range stats {
		if _, seen := byPlatform[st.Platform]; !seen {
			platformOrder = append(platformOrder, st.Platform)
		}
		day, err := time.Parse("2006-01-02", st.Date)
		if err != nil {
			continue
		}
		at := time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, loc)
		m := map[string]float64{}
		if st.Followers != nil {
			m["followers"] = float64(*st.Followers)
		}
		if st.Views != nil {
			m["views"] = float64(*st.Views)
		}
		byPlatform[st.Platform] = append(byPlatform[st.Platform], observation{At: at, Metrics: m})
	}
	for _, platform := range platformOrder {
		emit("self-acc-"+platform, "我的账号", platform, byPlatform[platform], true)
	}

	// 作品级（有快照才成行，no-data 不进列同 TS）
	records, _ := ws.DataListRecords(ctx, s.AccountID)
	for _, rec := range records {
		if len(rec.Snapshots) == 0 {
			continue
		}
		obs := []observation{}
		for _, sn := range rec.Snapshots {
			obs = append(obs, observation{At: sn.TakenAt, Metrics: parseMetricsMap(sn.Metrics)})
		}
		before := len(rows)
		name := "(无标题)"
		if rec.Title != nil && *rec.Title != "" {
			name = *rec.Title
		}
		emit(rec.ID, name, rec.Platform, obs, false)
		if len(rows) > before && rows[len(rows)-1]["status"] == "no-data" {
			rows = rows[:len(rows)-1]
		}
		if len(rows) == before {
			// emit 恒追加，上面的裁剪已处理 no-data
		}
	}

	// 粉丝曲线：平台取 ?platform=，否则账号级第一平台（TS 跟随筛选/主平台，样板简化为此并标注）
	platform := q.Get("platform")
	if platform == "" && len(platformOrder) > 0 {
		platform = platformOrder[0]
	}
	series := []map[string]any{}
	if platform != "" {
		if pts, err := gs.FollowerSeries(ctx, s.AccountID, platform, 90); err == nil {
			for _, p := range pts {
				item := map[string]any{"date": p.Date, "followers": p.Followers, "delta": p.FollowerDelta}
				series = append(series, item)
			}
		}
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "window": windowKey, "rows": rows, "hasAny": hasAny,
		"followers": map[string]any{"platform": platform, "points": series},
		"note":      "粉丝曲线平台未给时取账号日统计的第一个平台（TS 跟随页面筛选/发得最多的平台，样板以此为准）"})
}
