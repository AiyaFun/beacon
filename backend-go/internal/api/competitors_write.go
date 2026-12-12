package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── competitors 写面（轮12）：加/删订阅 + 批量采集闸 + 公众号导入 ──
// 加对位 actAddCompetitor：handle 框粘整条链接自动解析、脏值拒、全局 upsert+本区订阅（带 label）、
// 订阅前已有作品数单独报（全局共享档案）；立即试采不在页面直触发（防真渠道），degraded 如实标。
// 批量采集对位 actCrawlCompetitors 只写闸门：采集走 worker 既有 crawl_competitors 批次防双跑。
// 公众号导入对位 actImportWechatArticles：归属闸（本区已订阅+平台须 wechat）+ ≤50/批，
// 入库走既有 IngestCompetitor 同一段（autoSubscribe=false，不另起一套）。

var urlishRe = regexp.MustCompile(`(?i)https?://|\.(com|cn|tv)/`)

func (a *App) compGuard(w http.ResponseWriter, r *http.Request) (*store.Session, bool) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return nil, false
	}
	if !canRole(s.Role, "competitor.manage") {
		httpx.JSON(w, 403, map[string]any{"ok": false, "error": "需要编辑及以上权限"})
		return nil, false
	}
	if !demoGuard(w, s) {
		return nil, false
	}
	return s, true
}

func (a *App) compWriteStore(w http.ResponseWriter) (store.CompWriteStore, bool) {
	ws, ok := a.Store.(store.CompWriteStore)
	if !ok {
		notMigrated(w, "competitors write store")
		return nil, false
	}
	return ws, true
}

func (a *App) competitorsAdd(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.compGuard(w, r)
	if !ok {
		return
	}
	ws, ok := a.compWriteStore(w)
	if !ok {
		return
	}
	var body struct {
		Platform string  `json:"platform"`
		Handle   string  `json:"handle"`
		Name     string  `json:"name"`
		Label    *string `json:"label"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	cleanHandle := strings.TrimSpace(body.Handle)
	cleanPlatform := body.Platform
	if urlishRe.MatchString(cleanHandle) {
		if plat, handle, ok := parseCompetitorURL(cleanHandle); ok {
			cleanHandle, cleanPlatform = handle, plat
		}
	}
	if urlishRe.MatchString(cleanHandle) || strings.Contains(cleanHandle, "/") || len([]rune(cleanHandle)) > 128 {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "账号 ID 不合法——请粘贴主页链接自动识别，或只填纯账号 ID"})
		return
	}
	cleanName := strings.TrimSpace(body.Name)
	if cleanName == "" {
		cleanName = cleanHandle
	}
	if cleanHandle == "" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "请填写账号 ID/handle"})
		return
	}
	valid := false
	for _, p := range platformList {
		if p.Key == cleanPlatform {
			valid = true
		}
	}
	if !valid {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "平台不合法"})
		return
	}
	id, lastCrawled, err := ws.CompUpsertNamed(r.Context(), cleanPlatform, cleanHandle, cleanName)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "建档失败"})
		return
	}
	var label *string
	if body.Label != nil && strings.TrimSpace(*body.Label) != "" {
		l := strings.TrimSpace(*body.Label)
		label = &l
	}
	if err := ws.CompWatchUpsertLabel(r.Context(), s.WorkspaceID, id, label); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "订阅失败"})
		return
	}
	inherited, _ := ws.CompPostCount(r.Context(), id)
	httpx.JSON(w, 200, map[string]any{"ok": true, "competitorId": id, "platform": cleanPlatform,
		"posts": 0, "degraded": true, "inheritedPosts": inherited, "lastCrawledAt": lastCrawled,
		"pluginOnly": pluginCollectable[cleanPlatform],
		"note":       "已订阅；立即试采不在页面直触发真实渠道（服务端采集走既有批次、插件访问即采），订阅前已有作品 " + itoa(inherited) + " 条可直接看"})
}

func (a *App) competitorsRemove(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.compGuard(w, r)
	if !ok {
		return
	}
	ws, ok := a.compWriteStore(w)
	if !ok {
		return
	}
	var body struct {
		WatchItemID string `json:"watchItemId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	done, err := ws.CompWatchRemove(r.Context(), s.WorkspaceID, body.WatchItemID)
	if err != nil || !done {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "订阅不存在或不属于本工作区"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) competitorsCrawlGate(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.compGuard(w, r)
	if !ok {
		return
	}
	posts, err := a.crawlWorkspaceCompetitors(r.Context(), s.WorkspaceID)
	if err != nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": fmt.Sprintf("服务端直接采集失败：%v", err)})
		return
	}
	httpx.JSON(w, 200, map[string]any{
		"ok":      true,
		"posts":   posts,
		"channel": "server_direct",
		"message": fmt.Sprintf("服务端实时采集完成，更新了 %d 条竞对作品", posts),
	})
}

func (a *App) crawlWorkspaceCompetitors(ctx context.Context, wsID string) (int, error) {
	jc, ok := a.jobStore()
	if !ok {
		return 0, fmt.Errorf("数据面未就绪")
	}
	comps, err := jc.WatchCompetitors(ctx, wsID)
	if err != nil {
		return 0, err
	}
	posts := 0
	for _, c := range comps {
		fetch, has := a.competitorAdapter(c.Platform)
		if has {
			got, ferr := fetch(c.Handle)
			if ferr == nil && len(got) > 0 {
				if n, uerr := jc.UpsertCrawled(ctx, c.ID, got); uerr == nil {
					posts += n
				}
			}
		}
		_ = jc.TouchCompetitor(ctx, c.ID)
	}
	return posts, nil
}

func (a *App) crawlSingleCompetitorDirect(ctx context.Context, wsID, compID string) (int, error) {
	jc, ok := a.jobStore()
	if !ok {
		return 0, fmt.Errorf("数据面未就绪")
	}
	comps, err := jc.WatchCompetitors(ctx, wsID)
	if err != nil {
		return 0, err
	}
	for _, c := range comps {
		if c.ID == compID {
			fetch, has := a.competitorAdapter(c.Platform)
			if has {
				got, ferr := fetch(c.Handle)
				if ferr == nil && len(got) > 0 {
					n, uerr := jc.UpsertCrawled(ctx, c.ID, got)
					_ = jc.TouchCompetitor(ctx, c.ID)
					return n, uerr
				}
			}
			_ = jc.TouchCompetitor(ctx, c.ID)
			return 0, nil
		}
	}
	return 0, fmt.Errorf("未在当前工作区找到此竞对")
}

func (a *App) competitorsImportWechat(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.compGuard(w, r)
	if !ok {
		return
	}
	ws, ok := a.compWriteStore(w)
	if !ok {
		return
	}
	var body struct {
		CompetitorID string             `json:"competitorId"`
		Posts        []store.IngestPost `json:"posts"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if len(body.Posts) == 0 {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "没有可导入的文章"})
		return
	}
	if len(body.Posts) > 50 {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "单批最多 50 篇"})
		return
	}
	platform, handle, found, _ := ws.CompWatchTarget(r.Context(), s.WorkspaceID, body.CompetitorID)
	if !found {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "本工作区未订阅该竞对——请先在上方添加"})
		return
	}
	if platform != "wechat" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "导入目标必须是公众号账号（当前选中的是" + platformNameOf(platform) + "）"})
		return
	}
	for _, p := range body.Posts {
		if p.PlatformItemID == "" || len(p.PlatformItemID) > 128 {
			httpx.JSON(w, 200, map[string]any{"ok": false, "error": "数据格式不合法：platformItemId"})
			return
		}
	}
	ing, ok := a.Store.(store.IngestStore)
	if !ok {
		notMigrated(w, "ingest store")
		return
	}
	autoSub := false
	res, err := ing.IngestCompetitor(r.Context(), s.WorkspaceID, store.IngestPayload{Platform: "wechat", Handle: handle, AutoSubscribe: &autoSub, Posts: body.Posts})
	if err != nil || res == nil || !res.OK {
		msg := "导入失败"
		if res != nil && res.Error != "" {
			msg = res.Error
		}
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": msg})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "imported": res.Posts, "competitor": res.Competitor})
}
