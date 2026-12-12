package api

// competitors 域读面（轮9）：对位 TS competitors/page.tsx。
// 数据源状态与 settings 内竞对板同口径（复用 competitorStatus/platformList）。
// 写面：加/删竞对、批量采集、公众号导入在 TS 侧是 server action + 插件协议，
// Go 会话侧无对应端点，SPA 不接、不真采正式渠道；如实列 unmigrated。

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// interactionTotal 对位 lib/insight/heat.ts：赞+评+藏+转，只累计采到的项；一项都没有 → nil（排最后）。
func interactionTotal(m map[string]any) *float64 {
	var sum float64
	got := false
	for _, k := range []string{"likes", "comments", "collects", "shares"} {
		if v, ok := m[k].(float64); ok {
			sum += v
			got = true
		}
	}
	if !got {
		return nil
	}
	return &sum
}

func (a *App) competitorsOverview(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	cs, ok := a.Store.(store.CompetitorsReadStore)
	if !ok {
		notMigrated(w, "competitors read store")
		return
	}
	ctx := r.Context()
	allWatch, err := cs.CompWatchFull(ctx, s.WorkspaceID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "读取竞对名单失败"})
		return
	}
	if allWatch == nil {
		allWatch = []store.CompWatchRow{}
	}

	// 平台筛选：请求平台无账号时自动退回全部并说明（对位 TS droppedFilter）
	requested := strings.TrimSpace(r.URL.Query().Get("platform"))
	validPlatform := false
	for _, p := range platformList {
		if p.Key == requested {
			validPlatform = true
		}
	}
	if !validPlatform {
		requested = ""
	}
	platformFilter := ""
	droppedFilter := ""
	if requested != "" {
		has := false
		for _, wr := range allWatch {
			if wr.Platform == requested {
				has = true
			}
		}
		if has {
			platformFilter = requested
		} else {
			droppedFilter = requested
		}
	}
	watchlist := allWatch
	if platformFilter != "" {
		var f []store.CompWatchRow
		for _, wr := range allWatch {
			if wr.Platform == platformFilter {
				f = append(f, wr)
			}
		}
		watchlist = f
	}
	compIDs := []string{}
	for _, wr := range watchlist {
		compIDs = append(compIDs, wr.CompetitorID)
	}

	posts, _ := cs.CompPostsLite(ctx, compIDs)
	weekAgo := time.Now().Add(-7 * 24 * time.Hour)
	perComp := map[string][2]int{}
	for _, p := range posts {
		st := perComp[p.CompetitorID]
		st[0]++
		if p.PublishedAt != nil && !p.PublishedAt.Before(weekAgo) {
			st[1]++
		}
		perComp[p.CompetitorID] = st
	}

	// 榜：互动总量前 50（算不出排最后），再取整行摆回热度次序
	type scored struct {
		p    store.CompPostLite
		heat *float64
	}
	var sc []scored
	for _, p := range posts {
		sc = append(sc, scored{p, interactionTotal(bParseMetrics(p.Metrics))})
	}
	sort.SliceStable(sc, func(i, j int) bool {
		vi, vj := -1.0, -1.0
		if sc[i].heat != nil {
			vi = *sc[i].heat
		}
		if sc[j].heat != nil {
			vj = *sc[j].heat
		}
		return vi > vj
	})
	if len(sc) > 50 {
		sc = sc[:50]
	}
	topIDs := []string{}
	heatOf := map[string]*float64{}
	for _, it := range sc {
		topIDs = append(topIDs, it.p.ID)
		heatOf[it.p.ID] = it.heat
	}
	fullRows, _ := cs.CompPostsByIDs(ctx, topIDs)
	byID := map[string]store.CompPostFull{}
	for _, fr := range fullRows {
		byID[fr.ID] = fr
	}
	nameOf := map[string]store.CompWatchRow{}
	for _, wr := range allWatch {
		nameOf[wr.CompetitorID] = wr
	}
	topPosts := []any{}
	for _, id := range topIDs {
		fr, ok := byID[id]
		if !ok {
			continue
		}
		wr := nameOf[fr.CompetitorID]
		topPosts = append(topPosts, map[string]any{
			"id": fr.ID, "competitorId": fr.CompetitorID, "competitorName": wr.Name, "platform": fr.Platform,
			"title": fr.Title, "url": fr.URL, "publishedAt": fr.PublishedAt, "metrics": bParseMetrics(fr.Metrics),
			"heat": heatOf[id],
		})
	}

	runs, _ := cs.CompCollectionRuns(ctx, s.WorkspaceID, "rival", 30)
	runList := []any{}
	for _, run := range runs {
		runList = append(runList, map[string]any{
			"platform": run.Platform, "targetName": run.TargetName, "channel": run.Channel, "ranAt": run.RanAt,
			"coveredFrom": run.CoveredFrom, "coveredTo": run.CoveredTo, "items": run.Items,
			"created": run.Created, "updated": run.Updated, "note": run.Note,
		})
	}

	items := []any{}
	collectable := 0
	var wechatAccounts []any
	for _, wr := range allWatch {
		st := perComp[wr.CompetitorID]
		items = append(items, map[string]any{
			"watchId": wr.WatchID, "competitorId": wr.CompetitorID, "name": wr.Name, "handle": wr.Handle,
			"platform": wr.Platform, "followers": wr.Followers, "lastCrawledAt": wr.LastCrawledAt,
			"postsCount": st[0], "weekPosts": st[1], "label": wr.Label, "avatarUrl": wr.Avatar,
		})
	}
	for _, wr := range watchlist {
		if pluginCollectable[wr.Platform] {
			collectable++
		}
	}
	for _, wr := range allWatch {
		if wr.Platform == "wechat" {
			wechatAccounts = append(wechatAccounts, map[string]any{"id": wr.CompetitorID, "name": wr.Name, "handle": wr.Handle})
		}
	}
	if wechatAccounts == nil {
		wechatAccounts = []any{}
	}

	sourceStatus := map[string]any{}
	for _, p := range platformList {
		sourceStatus[p.Key] = a.competitorStatus(p.Key)
	}

	httpx.JSON(w, 200, map[string]any{
		"ok": true, "accounts": items, "topPosts": topPosts, "collectionRuns": runList,
		"sourceStatus": sourceStatus, "platformFilter": platformFilter, "droppedFilter": droppedFilter,
		"collectableCount": collectable, "wechatAccounts": wechatAccounts,
		"unmigrated": []string{"rivalGrowth（窗口快照增长）", "readerVoice（同行读者原声）", "postTrend（榜单作品趋势快照）", "加/删竞对·批量采集·公众号导入（server action/插件协议）"},
	})
}
