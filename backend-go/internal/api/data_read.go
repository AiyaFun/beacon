package api

// data 域读面（轮7）：对位 TS data/page.tsx 的核心口径——
// 时间窗（无发布时间不进有界窗口）/平台筛选/来源优先级权威指标/环比/北极星/基线/分页 50。
// 未随迁子块（读者提问与原声、自有增长曲线、决策质量、两条安全线、粉丝曲线与受众画像、
// 数据体检、时段分析）逐项列卡点，不在读面里假造数字。

import (
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

type metricsLite struct {
	Views      float64            `json:"views"`
	Likes      float64            `json:"likes"`
	Comments   float64            `json:"comments"`
	Shares     float64            `json:"shares"`
	Collects   float64            `json:"collects"`
	Sources    map[string]float64 `json:"sources"`
	HasNumeric bool               `json:"-"`
}

func parseMetricsLite(raw string) metricsLite {
	var m metricsLite
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &m)
	}
	m.HasNumeric = m.Views != 0 || m.Likes != 0 || m.Comments != 0 || m.Shares != 0 || m.Collects != 0 || len(m.Sources) > 0
	return m
}

// authoritativeMetrics 对位 lib/insight/source-priority.ts：最新逻辑日 → 同日可信度最高 → 同档最新。
func authoritativeMetrics(rec store.PublishRec) metricsLite {
	var best *store.SnapshotRec
	bestDay := math.Inf(-1)
	for i := range rec.Snapshots {
		s := rec.Snapshots[i]
		if !parseMetricsLite(s.Metrics).HasNumeric {
			continue
		}
		day := float64(0)
		if d := logicalDay(rec.PublishedAt, s.TakenAt, s.Milestone); d != nil {
			day = float64(*d)
		}
		if best == nil || day > bestDay {
			cp := s
			best, bestDay = &cp, day
			continue
		}
		if day < bestDay {
			continue
		}
		cmp := sourceRank(s.Source) - sourceRank(best.Source)
		if cmp > 0 || (cmp == 0 && !s.TakenAt.Before(best.TakenAt)) {
			cp := s
			best = &cp
		}
	}
	if best != nil {
		return parseMetricsLite(best.Metrics)
	}
	return parseMetricsLite(rec.Metrics)
}

func parseRangeKey(v string) string {
	if v == "7d" || v == "30d" || v == "all" {
		return v
	}
	return "30d"
}

func inRange(t *time.Time, rangeKey string, now time.Time) bool {
	if rangeKey == "all" {
		return true
	}
	if t == nil {
		return false
	}
	days := 30.0
	if rangeKey == "7d" {
		days = 7
	}
	return !t.Before(now.Add(-time.Duration(days * float64(24*time.Hour))))
}

func (a *App) dataOverview(w http.ResponseWriter, r *http.Request, _ map[string]string) {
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
	ds, ok := a.Store.(store.DataReadStore)
	if !ok {
		notMigrated(w, "data read store")
		return
	}
	ctx := r.Context()
	q := r.URL.Query()
	rangeKey := parseRangeKey(q.Get("range"))
	platform := q.Get("platform")
	if platform == "" {
		platform = "all"
	}
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}
	now := time.Now()
	records, err := ws.DataListRecords(ctx, s.AccountID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	// 权威指标先算（全量），再按 range/platform 切 scoped 与上一周期
	type rowT struct {
		rec store.PublishRec
		m   metricsLite
	}
	all := make([]rowT, 0, len(records))
	platformSet := []string{}
	seenPlat := map[string]bool{}
	for _, rec := range records {
		all = append(all, rowT{rec, authoritativeMetrics(rec)})
		if !seenPlat[rec.Platform] {
			seenPlat[rec.Platform] = true
			platformSet = append(platformSet, rec.Platform)
		}
	}
	filter := func(list []rowT, rng string, prev bool) []rowT {
		var out []rowT
		for _, it := range all {
			if platform != "all" && it.rec.Platform != platform {
				continue
			}
			if prev {
				if rng == "all" || it.rec.PublishedAt == nil {
					continue
				}
				days := 30.0
				if rng == "7d" {
					days = 7
				}
				cur := now.Add(-time.Duration(days * float64(24*time.Hour)))
				prevStart := cur.Add(-time.Duration(days * float64(24*time.Hour)))
				if it.rec.PublishedAt.Before(prevStart) || !it.rec.PublishedAt.Before(cur) {
					continue
				}
			} else if !inRange(it.rec.PublishedAt, rng, now) {
				continue
			}
			out = append(out, it)
		}
		return out
	}
	scoped := filter(all, rangeKey, false)
	prevScoped := filter(all, rangeKey, true)

	sumViews := func(list []rowT) float64 {
		t := 0.0
		for _, it := range list {
			t += it.m.Views
		}
		return t
	}
	totalViews := sumViews(scoped)
	totalInteractions := 0.0
	adopted := 0
	for _, it := range scoped {
		totalInteractions += it.m.Likes + it.m.Comments + it.m.Shares + it.m.Collects
		if it.rec.FromRecommend {
			adopted++
		}
	}
	prevViews := sumViews(prevScoped)
	var viewsDelta any
	if prevViews > 0 {
		viewsDelta = math.Round((totalViews - prevViews) / prevViews * 100)
	}
	activeAccounts, _ := ds.ActiveAccountsCount(ctx, s.WorkspaceID)
	if activeAccounts < 1 {
		activeAccounts = 1
	}
	ownCount, ownViews, _ := ds.OwnPostStats(ctx, s.AccountID)
	baseline := 0.0
	if ownCount > 0 {
		baseline = ownViews / float64(ownCount)
	} else if len(scoped) > 0 {
		baseline = totalViews / float64(len(scoped))
	}
	above := 0
	recSum, selfSum, recN, selfN := 0.0, 0.0, 0, 0
	for _, it := range scoped {
		if it.m.Views > baseline {
			above++
		}
		if it.rec.FromRecommend {
			recSum += it.m.Views
			recN++
		} else {
			selfSum += it.m.Views
			selfN++
		}
	}
	abovePct := 0.0
	if len(scoped) > 0 {
		abovePct = math.Round(float64(above) / float64(len(scoped)) * 100)
	}
	var recAvg, selfAvg float64
	if recN > 0 {
		recAvg = math.Round(recSum / float64(recN))
	}
	if selfN > 0 {
		selfAvg = math.Round(selfSum / float64(selfN))
	}
	var lift any
	if recN > 0 && selfN > 0 && selfAvg > 0 {
		lift = math.Round((recAvg - selfAvg) / selfAvg * 100)
	}

	undated := 0
	if rangeKey != "all" {
		for _, rec := range records {
			if rec.PublishedAt == nil {
				undated++
			}
		}
	}
	const pageSize = 50
	pageCount := int(math.Max(1, math.Ceil(float64(len(scoped))/pageSize)))
	if page > pageCount {
		page = pageCount
	}
	start := (page - 1) * pageSize
	end := start + pageSize
	if end > len(scoped) {
		end = len(scoped)
	}
	rows := []map[string]any{}
	refIDs := []string{}
	for _, it := range scoped {
		refIDs = append(refIDs, it.rec.ID)
	}
	reviews, _ := ds.ArticleReviews(ctx, s.AccountID, refIDs)
	for _, it := range scoped[start:end] {
		var published any
		if it.rec.PublishedAt != nil {
			published = it.rec.PublishedAt.Format(time.RFC3339)
		}
		var review any
		if c, ok := reviews[it.rec.ID]; ok && c != "" {
			var parsed any
			if err := json.Unmarshal([]byte(c), &parsed); err == nil {
				review = parsed
			}
		}
		rows = append(rows, map[string]any{
			"id": it.rec.ID, "platform": it.rec.Platform, "title": it.rec.Title,
			"platformItemId": it.rec.PlatformItemID, "publishedAt": published,
			"needsBackfill": it.rec.NeedsBackfill, "fromRecommend": it.rec.FromRecommend,
			"metrics":       map[string]any{"views": it.m.Views, "likes": it.m.Likes, "comments": it.m.Comments, "shares": it.m.Shares, "collects": it.m.Collects},
			"snapshotCount": len(it.rec.Snapshots), "storedReview": review,
		})
	}
	elsewhere, _ := ds.ElsewhereCounts(ctx, s.WorkspaceID, s.AccountID)
	weeklyRaw, _ := ds.LatestWeeklyReview(ctx, s.AccountID)
	var weekly any
	if weeklyRaw != "" {
		var parsed any
		if err := json.Unmarshal([]byte(weeklyRaw), &parsed); err == nil {
			weekly = parsed
		}
	}
	memories, _ := ds.LearnedMemories(ctx, s.WorkspaceID, s.AccountID, 8)
	memOut := []map[string]any{}
	for _, m := range memories {
		memOut = append(memOut, map[string]any{"id": m.ID, "type": m.Type, "content": m.Content, "confidence": m.Confidence, "hitCount": m.HitCount})
	}
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "range": rangeKey, "platform": platform,
		"stats": map[string]any{
			"totalViews": totalViews, "totalInteractions": totalInteractions, "publishCount": len(scoped),
			"adoptedPublished": adopted, "viewsDeltaPct": viewsDelta,
			"northStar":     strconv.FormatFloat(float64(adopted)/float64(activeAccounts), 'f', 1, 64),
			"baselineViews": math.Round(baseline), "aboveBaselinePct": abovePct,
			"recAvg": recAvg, "selfAvg": selfAvg, "lift": lift,
			"activeAccounts": activeAccounts, "ownPostCount": ownCount,
			"undatedOutsideRange": undated, "totalRecords": len(records),
		},
		"platforms": platformSet, "records": rows,
		"page": page, "pageCount": pageCount, "pageSize": pageSize,
		"elsewhere": elsewhere, "weekly": weekly, "memories": memOut,
		"exportEndpoints": []string{"/api/app/data/export", "/api/account/export"},
	})
}
