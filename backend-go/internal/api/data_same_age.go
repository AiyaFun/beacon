package api

import (
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── 作品同龄对比（借鉴 mdldm-maitian/src/review.mjs）──
// 按「发布后第 1 / 3 / 7 天」取本作品与上一篇同平台作品在相同账龄时的快照对比：
// ① 取不晚于 publishedAt + ageDays*24h 的最近一次观测（carry-forward）；
// ② 本期还没满 N 天时标 inProgress=true，取截至当前的最新观测；
// ③ 上一期在该账龄前没有观测时不硬比（prev=nil，不冒充 0）。

type sameAgeMetrics struct {
	Views              *float64 `json:"views"`
	Likes              *float64 `json:"likes"`
	Comments           *float64 `json:"comments"`
	Shares             *float64 `json:"shares"`
	Collects           *float64 `json:"collects"`
	Interactions       float64  `json:"interactions"`
	InteractionRatePct *float64 `json:"interactionRatePct"`
	TakenAt            time.Time `json:"takenAt"`
}

type sameAgeMilestone struct {
	AgeDays    int             `json:"ageDays"`
	InProgress bool            `json:"inProgress"`
	Current    *sameAgeMetrics `json:"current"`
	Previous   *sameAgeMetrics `json:"previous"`
	ViewsRatio *float64        `json:"viewsRatio"`
	Summary    string          `json:"summary"`
}

type sameAgeComparison struct {
	Platform   string             `json:"platform"`
	Current    map[string]any     `json:"current"`
	Previous   map[string]any     `json:"previous"`
	Milestones []sameAgeMilestone `json:"milestones"`
}

func snapshotAtOrBefore(snaps []store.SnapshotRec, cutoff time.Time) *sameAgeMetrics {
	var best *store.SnapshotRec
	for i := range snaps {
		sn := &snaps[i]
		if sn.TakenAt.After(cutoff) {
			continue
		}
		if best == nil || sn.TakenAt.After(best.TakenAt) {
			best = sn
		}
	}
	if best == nil {
		return nil
	}
	m := parseMetricsMap(best.Metrics)
	if len(m) == 0 {
		return nil
	}
	ptr := func(k string) *float64 {
		v, ok := m[k]
		if !ok {
			return nil
		}
		cp := v
		return &cp
	}
	views := ptr("views")
	likes := ptr("likes")
	comments := ptr("comments")
	shares := ptr("shares")
	collects := ptr("collects")
	var inter float64
	for _, p := range []*float64{likes, comments, shares, collects} {
		if p != nil {
			inter += *p
		}
	}
	var rate *float64
	if views != nil && *views > 0 {
		r := math.Round((inter / *views) * 1000) / 10 // 保留 1 位小数百分比
		rate = &r
	}
	return &sameAgeMetrics{
		Views:              views,
		Likes:              likes,
		Comments:           comments,
		Shares:             shares,
		Collects:           collects,
		Interactions:       inter,
		InteractionRatePct: rate,
		TakenAt:            best.TakenAt,
	}
}

func recordBrief(rec store.PublishRec) map[string]any {
	title := "(无标题)"
	if rec.Title != nil && strings.TrimSpace(*rec.Title) != "" {
		title = strings.TrimSpace(*rec.Title)
	}
	return map[string]any{
		"id":          rec.ID,
		"title":       title,
		"platform":    rec.Platform,
		"publishedAt": rec.PublishedAt,
	}
}

func computeSameAgeForRecord(cur store.PublishRec, peers []store.PublishRec, ages []int, now time.Time) sameAgeComparison {
	// 找发布时间早于 cur、同平台的候选前作，按发布时间倒序
	earlier := make([]store.PublishRec, 0)
	for _, p := range peers {
		if p.ID == cur.ID || p.Platform != cur.Platform || p.PublishedAt == nil || cur.PublishedAt == nil {
			continue
		}
		if p.PublishedAt.Before(*cur.PublishedAt) {
			earlier = append(earlier, p)
		}
	}
	sort.SliceStable(earlier, func(i, j int) bool {
		return earlier[i].PublishedAt.After(*earlier[j].PublishedAt)
	})

	// 选出最近一篇有快照的前作作为主对比基准
	var mainPrev *store.PublishRec
	for i := range earlier {
		if len(earlier[i].Snapshots) > 0 {
			mainPrev = &earlier[i]
			break
		}
	}

	milestones := make([]sameAgeMilestone, 0, len(ages))
	for _, age := range ages {
		dur := time.Duration(age) * 24 * time.Hour
		targetAt := cur.PublishedAt.Add(dur)
		inProgress := now.Before(targetAt)
		curCutoff := targetAt
		if inProgress {
			curCutoff = now
		}
		curSnap := snapshotAtOrBefore(cur.Snapshots, curCutoff)

		var prevSnap *sameAgeMetrics
		if mainPrev != nil && mainPrev.PublishedAt != nil {
			prevSnap = snapshotAtOrBefore(mainPrev.Snapshots, mainPrev.PublishedAt.Add(dur))
		}

		var ratio *float64
		if curSnap != nil && curSnap.Views != nil && prevSnap != nil && prevSnap.Views != nil && *prevSnap.Views > 0 {
			r := math.Round((*curSnap.Views / *prevSnap.Views) * 100) / 100
			ratio = &r
		}

		summary := formatSameAgeSummary(age, inProgress, curSnap, prevSnap, ratio)
		milestones = append(milestones, sameAgeMilestone{
			AgeDays:    age,
			InProgress: inProgress,
			Current:    curSnap,
			Previous:   prevSnap,
			ViewsRatio: ratio,
			Summary:    summary,
		})
	}

	var prevBrief map[string]any
	if mainPrev != nil {
		prevBrief = recordBrief(*mainPrev)
	}
	return sameAgeComparison{
		Platform:   cur.Platform,
		Current:    recordBrief(cur),
		Previous:   prevBrief,
		Milestones: milestones,
	}
}

func formatSameAgeSummary(age int, inProgress bool, cur, prev *sameAgeMetrics, ratio *float64) string {
	tag := fmt.Sprintf("第 %d 天", age)
	if inProgress {
		tag += "（未满，截至当前）"
	}
	if cur == nil || cur.Views == nil {
		return tag + "：暂无播放观测"
	}
	parts := []string{fmt.Sprintf("%s：播放 %.0f", tag, *cur.Views)}
	if cur.InteractionRatePct != nil {
		parts = append(parts, fmt.Sprintf("互动率 %.1f%%", *cur.InteractionRatePct))
	}
	if ratio != nil && prev != nil && prev.Views != nil {
		if *ratio >= 1 {
			parts = append(parts, fmt.Sprintf("是上一篇同龄（%.0f）的 %.1f 倍", *prev.Views, *ratio))
		} else {
			parts = append(parts, fmt.Sprintf("为上一篇同龄（%.0f）的 %.0f%%", *prev.Views, *ratio*100))
		}
	}
	return strings.Join(parts, "，")
}

func parseAgeDaysParam(raw string) []int {
	if strings.TrimSpace(raw) == "" {
		return []int{1, 3, 7}
	}
	seen := map[int]bool{}
	var out []int
	for _, tok := range strings.Split(raw, ",") {
		v, err := strconv.Atoi(strings.TrimSpace(tok))
		if err != nil || v < 1 || v > 90 || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	if len(out) == 0 {
		return []int{1, 3, 7}
	}
	sort.Ints(out)
	return out
}

func (a *App) dataSameAge(w http.ResponseWriter, r *http.Request, _ map[string]string) {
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
	records, err := ws.DataListRecords(r.Context(), s.AccountID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}

	q := r.URL.Query()
	wantPlatform := strings.TrimSpace(q.Get("platform"))
	wantRecordID := strings.TrimSpace(q.Get("recordId"))
	ages := parseAgeDaysParam(q.Get("ages"))
	now := time.Now()

	// 过滤出有发布时间的作品
	valid := make([]store.PublishRec, 0, len(records))
	for _, rec := range records {
		if rec.PublishedAt == nil {
			continue
		}
		if wantPlatform != "" && rec.Platform != wantPlatform {
			continue
		}
		valid = append(valid, rec)
	}
	sort.SliceStable(valid, func(i, j int) bool {
		return valid[i].PublishedAt.After(*valid[j].PublishedAt)
	})

	comparisons := []sameAgeComparison{}
	if wantRecordID != "" {
		for _, rec := range valid {
			if rec.ID == wantRecordID {
				comparisons = append(comparisons, computeSameAgeForRecord(rec, valid, ages, now))
				break
			}
		}
	} else {
		// 默认每个平台取最新一篇已发布作品，与其同平台前作做同龄对比
		seenPlatform := map[string]bool{}
		for _, rec := range valid {
			if seenPlatform[rec.Platform] {
				continue
			}
			seenPlatform[rec.Platform] = true
			comparisons = append(comparisons, computeSameAgeForRecord(rec, valid, ages, now))
		}
	}

	httpx.JSON(w, 200, map[string]any{
		"ok":          true,
		"ages":        ages,
		"comparisons": comparisons,
	})
}
