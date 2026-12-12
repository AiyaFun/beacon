package api

import (
	"net/http"
	"sort"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── 发布时段分析（轮13 组2-①）：对位 lib/insight/timing.ts analyzePublishTiming ──
// 纯口径：北京时间（UTC+8）折时段/星期；无播放不进桶、无发布时间不进桶（另报 undated）；
// 样本 <3 的桶只计数不下结论（MIN_SAMPLE=3）；best=达阈值桶中均播最高；
// 输入吃来源优先级后的权威指标（同 data 页 metricsOf），不当被手填盖过的数下结论。

type timingSlot struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Sample   int    `json:"sample"`
	AvgViews int    `json:"avgViews"`
}

type timingRec struct {
	PublishedAt *time.Time
	Views       float64
}

func hourSlotOf(h int) (string, string) {
	switch {
	case h >= 6 && h < 9:
		return "morning", "清晨 6-9点"
	case h >= 9 && h < 12:
		return "forenoon", "上午 9-12点"
	case h >= 12 && h < 14:
		return "noon", "午间 12-14点"
	case h >= 14 && h < 18:
		return "afternoon", "下午 14-18点"
	case h >= 18 && h < 23:
		return "evening", "晚间 18-23点"
	}
	return "night", "深夜/凌晨"
}

var weekdayLabels = []string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}

func aggregateTiming(recs []timingRec, keyOf func(d time.Time) (string, string)) []timingSlot {
	acc := map[string]*timingSlot{}
	views := map[string]float64{}
	for _, r := range recs {
		if r.Views <= 0 || r.PublishedAt == nil {
			continue
		}
		key, label := keyOf(*r.PublishedAt)
		slot, ok := acc[key]
		if !ok {
			slot = &timingSlot{Key: key, Label: label}
			acc[key] = slot
		}
		slot.Sample++
		views[key] += r.Views
	}
	out := []timingSlot{}
	for k, s := range acc {
		s.AvgViews = int(views[k]/float64(s.Sample) + 0.5)
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AvgViews > out[j].AvgViews })
	return out
}

func analyzeTiming(recs []timingRec) map[string]any {
	cn := func(d time.Time) time.Time { return d.Add(8 * time.Hour) }
	hourSlots := aggregateTiming(recs, func(d time.Time) (string, string) {
		return hourSlotOf(cn(d).Hour())
	})
	weekdaySlots := aggregateTiming(recs, func(d time.Time) (string, string) {
		w := int(cn(d).Weekday())
		return "w" + itoa(w), weekdayLabels[w]
	})
	var withData []float64
	undated := 0
	for _, r := range recs {
		if r.PublishedAt != nil && r.Views > 0 {
			withData = append(withData, r.Views)
		}
		if r.PublishedAt == nil && r.Views > 0 {
			undated++
		}
	}
	overall := 0
	if len(withData) > 0 {
		sum := 0.0
		for _, v := range withData {
			sum += v
		}
		overall = int(sum/float64(len(withData)) + 0.5)
	}
	var best *timingSlot
	for i := range hourSlots {
		if hourSlots[i].Sample >= 3 {
			best = &hourSlots[i]
			break
		}
	}
	return map[string]any{
		"hourSlots": hourSlots, "weekdaySlots": weekdaySlots, "best": best,
		"overallAvg": overall, "sampleTotal": len(withData), "undated": undated,
		"conclusive": best != nil,
	}
}

func (a *App) dataTiming(w http.ResponseWriter, r *http.Request, _ map[string]string) {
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
	q := r.URL.Query()
	rangeKey := parseRangeKey(q.Get("range"))
	platform := q.Get("platform")
	now := time.Now()
	records, err := ws.DataListRecords(r.Context(), s.AccountID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	recs := []timingRec{}
	for _, rec := range records {
		if platform != "" && platform != "all" && rec.Platform != platform {
			continue
		}
		if !inRange(rec.PublishedAt, rangeKey, now) && rec.PublishedAt != nil {
			continue
		}
		// 无发布时间的条目：有界窗进不来（与 overview 同口径），但 undated 要报数——
		// 只统计「本账号全部记录」里的无日期有播放条数会与 scoped 脱节，故按 TS：
		// timing 吃 scoped（range+platform 后），无日期条目在 filterRecordsByRange 的 all 外被排除；
		// 这里 range=all 时纳入计 undated，有界窗时与 TS 一致不纳入。
		if rec.PublishedAt == nil && rangeKey != "all" {
			continue
		}
		recs = append(recs, timingRec{PublishedAt: rec.PublishedAt, Views: authoritativeMetrics(rec).Views})
	}
	_ = store.PublishRec{}
	out := analyzeTiming(recs)
	out["ok"] = true
	out["range"] = rangeKey
	httpx.JSON(w, 200, out)
}
