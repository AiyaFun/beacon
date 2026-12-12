package api

import (
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── 数据体检（轮13 组2-②）：对位 lib/insight/health-check.ts checkDataHealth ──
// 全量记录（与时间段无关）；无发布时间不进体检；四类问题只报不改（绝不静默改数据）：
// missing_link(needsBackfill) / duplicate(同平台+规范标题≥4字+发布日±1天) /
// anomaly(快照≥2 且累计播放跌超 10%) / stale(发布超 30 天仍零播放且非缺链接)。

type healthIssue struct {
	Kind     string   `json:"kind"`
	Severity string   `json:"severity"`
	Title    string   `json:"title"`
	Detail   string   `json:"detail"`
	RefIDs   []string `json:"refIds"`
}

var wsRunRe = regexp.MustCompile(`\s+`)

func normTitleLite(t *string) string {
	if t == nil {
		return ""
	}
	return strings.ToLower(wsRunRe.ReplaceAllString(*t, ""))
}

func snapshotViews(raw string) float64 {
	return parseMetricsLite(raw).Views
}

func hasNegativeGrowth(snaps []store.SnapshotRec) bool {
	sorted := append([]store.SnapshotRec{}, snaps...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].TakenAt.Before(sorted[j].TakenAt) })
	prev := -1.0
	for _, s := range sorted {
		v := snapshotViews(s.Metrics)
		if prev >= 0 && v < prev*0.9 {
			return true
		}
		if v > prev {
			prev = v
		}
	}
	return false
}

func checkDataHealth(recs []store.PublishRec, now time.Time) []healthIssue {
	issues := []healthIssue{}
	var missing []string
	for _, r := range recs {
		if r.NeedsBackfill {
			missing = append(missing, r.ID)
		}
	}
	if len(missing) > 0 {
		issues = append(issues, healthIssue{Kind: "missing_link", Severity: "warn",
			Title:  itoa(len(missing)) + " 篇缺发布链接",
			Detail: "没有作品链接就解析不出 ID，自动回流会跳过这些内容，数据一直为空。给它们补链接即可开始自动追踪。",
			RefIDs: missing})
	}
	dup := map[string]bool{}
	for i := 0; i < len(recs); i++ {
		for j := i + 1; j < len(recs); j++ {
			a, b := recs[i], recs[j]
			if a.Platform != b.Platform {
				continue
			}
			ta := normTitleLite(a.Title)
			if len([]rune(ta)) < 4 || ta != normTitleLite(b.Title) {
				continue
			}
			if a.PublishedAt == nil || b.PublishedAt == nil {
				continue
			}
			diff := a.PublishedAt.Sub(*b.PublishedAt)
			if diff < 0 {
				diff = -diff
			}
			if diff <= 24*time.Hour {
				dup[a.ID] = true
				dup[b.ID] = true
			}
		}
	}
	if len(dup) > 0 {
		ids := []string{}
		for id := range dup {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		issues = append(issues, healthIssue{Kind: "duplicate", Severity: "warn",
			Title:  itoa(len(ids)) + " 条疑似重复记录",
			Detail: "同平台、同标题、发布时间相近——可能是同一篇被登记两次，会让基线与统计把它算两遍。建议核对后合并。",
			RefIDs: ids})
	}
	var anomalies []string
	for _, r := range recs {
		if len(r.Snapshots) >= 2 && hasNegativeGrowth(r.Snapshots) {
			anomalies = append(anomalies, r.ID)
		}
	}
	if len(anomalies) > 0 {
		issues = append(issues, healthIssue{Kind: "anomaly", Severity: "info",
			Title:  itoa(len(anomalies)) + " 篇存在数据回退",
			Detail: "累计播放出现明显下降（平台回收流量或多来源数据打架）。这些点在趋势图里会标为存疑，不影响原始留存。",
			RefIDs: anomalies})
	}
	var stale []string
	for _, r := range recs {
		if r.NeedsBackfill || r.PublishedAt == nil {
			continue
		}
		// TS 口径：metrics 原样字段（非权威指标）播放为 0 且发布超 30 天
		if snapshotViews(r.Metrics) == 0 && now.Sub(*r.PublishedAt) > 30*24*time.Hour {
			stale = append(stale, r.ID)
		}
	}
	if len(stale) > 0 {
		issues = append(issues, healthIssue{Kind: "stale", Severity: "info",
			Title:  itoa(len(stale)) + " 篇发布超 30 天仍无数据",
			Detail: "这些内容登记后一直没有回填任何指标，对分析已无价值。建议补一次数据或归档。",
			RefIDs: stale})
	}
	return issues
}

func (a *App) dataHealth(w http.ResponseWriter, r *http.Request, _ map[string]string) {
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
	dated := []store.PublishRec{}
	for _, rec := range records {
		if rec.PublishedAt != nil {
			dated = append(dated, rec)
		}
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "issues": checkDataHealth(dated, time.Now()), "checked": len(dated)})
}
