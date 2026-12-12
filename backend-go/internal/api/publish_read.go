package api

// publish 域读面（轮9）：对位 TS publish/page.tsx + lib/publish/plan.ts/capability.ts。
// 写面只接「标记任务状态」这一条既有落库逻辑（ApplyPublishReceipt，与插件回执同一段）：
// 它是用户记账（已填/已发/跳过+贴链接），本身不向任何平台发送；
// 建计划与 API 直发（公众号草稿箱/微博真发）是 TS server action，Go 会话侧未迁，SPA 不接、如实标。
// 防双发口径：filled ≠ published 两个词分开（capability 文案同源）。

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

type pubCap struct {
	Channel, Requires, Why string
	Calibrated             bool
}

var publishCaps = map[string]pubCap{
	"wechat":      {"api", "在「接入与密钥 · 发布通道」填公众号的 AppID / AppSecret，并把服务器 IP 加进公众号后台的 IP 白名单", "公众号有官方接口：服务端可直接把图文写进草稿箱；是否群发由你决定（群发不可撤销且有次数限制）", true},
	"douyin":      {"extension", "装上采集助手并登录抖音创作者后台", "抖音开放平台的视频发布接口只对通过审核的企业应用开放，个人创作者拿不到；插件把内容填好、你来点发布", false},
	"xiaohongshu": {"extension", "装上采集助手并登录小红书创作服务平台", "小红书开放平台只对品牌/MCN 开放，个人号没有发布接口；插件把内容填好、你来点发布", false},
	"bilibili":    {"extension", "装上采集助手并登录B站创作中心", "B站没有面向个人的公开发布接口；插件把标题/简介/标签填好、你来点发布", false},
	"shipinhao":   {"extension", "装上采集助手并登录视频号助手", "视频号没有任何官方内容接口；插件只在你自己的后台页面里填字段、你来点发布", false},
	"x":           {"manual", "", "X 的发推接口要付费套餐（Basic 起）。我们不替你订阅，也不做模拟点击——复制内容手动发", true},
	"youtube":     {"manual", "", "YouTube 有官方上传接口，但要上传视频文件本身，而系统里只存文案与封面、不存你的视频", true},
	"tiktok":      {"manual", "", "TikTok 的内容发布接口需要企业资质与审核，个人创作者拿不到", true},
	"weibo":       {"api", "到微博开放平台建一个应用，填 AppKey / AppSecret，把「安全域名」设成你自己的域名、授权回调页填烽火台的回调地址，然后授权你的微博账号", "微博是这批平台里唯一有个人可用官方接口的（statuses/share）：正文 ≤140 字、单张配图、且正文里必须带一条你安全域名下的链接", true},
	"zhihu":       {"extension", "装上采集助手并登录知乎创作中心", "知乎开发者平台只有少量读接口，没有对外的写入接口；插件把标题与正文填进创作页、你来点发布", false},
	"toutiao":     {"extension", "装上采集助手并登录头条号后台", "头条号没有面向个人的发布接口；插件把内容填进创作后台、你来点发布", false},
	"baijiahao":   {"extension", "装上采集助手并登录百家号后台", "百家号的内容同步接口要企业认证 + 单独申请权限，个人号拿不到；插件把内容填进发布页、你来点发布", false},
	"kuaishou":    {"extension", "装上采集助手并登录快手创作者平台", "快手开放平台的发布接口要走应用审核，且它要上传视频文件本身；插件把标题与描述填好，视频你自己选、发布你来点", false},
}

var pubCapOrder = []string{"wechat", "douyin", "xiaohongshu", "bilibili", "shipinhao", "x", "youtube", "tiktok", "weibo", "zhihu", "toutiao", "baijiahao", "kuaishou"}

var taskStatusLabel = map[string]string{
	"pending": "待处理", "ready": "内容已备好", "filled": "已填进后台，等你点发布",
	"submitted": "已提交到公众号草稿箱", "published": "已发布", "failed": "失败", "skipped": "已跳过",
}

func platformNameOf(key string) string {
	if key == "multi" {
		return "多平台"
	}
	if n, ok := platformNames[key]; ok {
		return n
	}
	return key
}

func (a *App) publishStore(w http.ResponseWriter) (store.PublishReadStore, bool) {
	ss, ok := a.Store.(store.PublishReadStore)
	if !ok {
		notMigrated(w, "publish read store")
		return nil, false
	}
	return ss, true
}

func planView(pl store.PublishPlanFull) map[string]any {
	tasks := []any{}
	for _, t := range pl.Tasks {
		cap, has := publishCaps[t.Platform]
		calibrated := true
		if has && !cap.Calibrated {
			calibrated = false
		}
		var extra any = map[string]any{}
		if t.Extra != "" {
			var ex map[string]any
			if json.Unmarshal([]byte(t.Extra), &ex) == nil && ex != nil {
				extra = ex
			}
		}
		tasks = append(tasks, map[string]any{
			"id": t.ID, "platform": t.Platform, "platformLabel": platformNameOf(t.Platform), "channel": t.Channel,
			"status": t.Status, "statusLabel": taskStatusLabel[t.Status], "title": t.Title, "content": t.Content,
			"extra": extra, "error": t.Error, "publishedUrl": t.PublishedURL,
			"requires": cap.Requires, "why": cap.Why, "calibrated": calibrated,
		})
	}
	return map[string]any{"id": pl.ID, "draftId": pl.DraftID, "draftTitle": pl.DraftTitle, "status": pl.Status, "createdAt": pl.CreatedAt, "tasks": tasks}
}

func (a *App) publishOverview(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	ps, ok := a.publishStore(w)
	if !ok {
		return
	}
	ws, ok := a.webAppStore(w)
	if !ok {
		return
	}
	ctx := r.Context()
	pinned := strings.TrimSpace(r.URL.Query().Get("plan"))

	openPlans, err := ps.PublishPlansFull(ctx, s.WorkspaceID, s.AccountID, "open", pinned, 8)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "读取发布计划失败"})
		return
	}
	donePlans, _ := ps.PublishPlansFull(ctx, s.WorkspaceID, s.AccountID, "done", "", 5)

	// 可发布草稿：未发布/未废弃且至少有一版（对位 TS draft 查询）
	drafts := []any{}
	if ss, ok := a.Store.(store.StudioReadStore); ok {
		if lites, err := ss.DraftsListLite(ctx, s.AccountID); err == nil {
			for _, d := range lites {
				if d.Status == "published" || d.Status == "abandoned" || d.VersionCount == 0 {
					continue
				}
				drafts = append(drafts, map[string]any{"id": d.ID, "title": d.Title, "platform": d.Platform, "updatedAt": d.UpdatedAt})
				if len(drafts) >= 12 {
					break
				}
			}
		}
	}

	// 最近发布记录 + 三态 + 缺链接全量计数
	records := []any{}
	missingLink := 0
	if recs, err := ws.DataListRecords(ctx, s.AccountID); err == nil {
		sorted := append([]store.PublishRec{}, recs...)
		sort.Slice(sorted, func(i, j int) bool {
			if sorted[i].PublishedAt == nil {
				return false
			}
			if sorted[j].PublishedAt == nil {
				return true
			}
			return sorted[i].PublishedAt.After(*sorted[j].PublishedAt)
		})
		for _, rec := range sorted {
			if rec.NeedsBackfill {
				missingLink++
			}
		}
		for i, rec := range sorted {
			if i >= 8 {
				break
			}
			syncState := "awaiting"
			if rec.NeedsBackfill {
				syncState = "missing-url"
			} else if strings.TrimSpace(rec.Metrics) != "" && rec.Metrics != "{}" {
				syncState = "synced"
			}
			title := ""
			if rec.Title != nil {
				title = *rec.Title
			}
			records = append(records, map[string]any{
				"id": rec.ID, "title": title, "platform": rec.Platform, "publishedAt": rec.PublishedAt,
				"needsBackfill": rec.NeedsBackfill, "platformItemId": rec.PlatformItemID, "syncState": syncState,
			})
		}
	}

	wxStatus, wxErr, wxFound, _ := ps.WechatCredStatus(ctx, s.AccountID)

	caps := []any{}
	for _, key := range pubCapOrder {
		c := publishCaps[key]
		chLabel := map[string]string{"api": "接口直发", "extension": "插件代填", "manual": "手动发布"}[c.Channel]
		caps = append(caps, map[string]any{
			"platform": key, "platformLabel": platformNameOf(key), "channel": c.Channel, "channelLabel": chLabel,
			"requires": c.Requires, "why": c.Why, "calibrated": c.Calibrated,
		})
	}

	openViews := []any{}
	for _, pl := range openPlans {
		openViews = append(openViews, planView(pl))
	}
	doneViews := []any{}
	for _, pl := range donePlans {
		doneViews = append(doneViews, planView(pl))
	}
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "openPlans": openViews, "donePlans": doneViews, "drafts": drafts, "records": records,
		"missingLink":      missingLink,
		"wechatCredential": map[string]any{"configured": wxFound, "status": wxStatus, "lastError": wxErr},
		"capabilities":     caps, "taskStatusLabel": taskStatusLabel,
	})
}

// publishTaskReceipt 会话侧标记任务状态：与插件回执同一段落库（ApplyPublishReceipt），
// 只是记账不发送。status 只收 filled/published/failed/skipped；published 可带作品链接。
func (a *App) publishTaskReceipt(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		TaskID string  `json:"taskId"`
		Status string  `json:"status"`
		URL    *string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.TaskID == "" ||
		!(body.Status == "filled" || body.Status == "published" || body.Status == "failed" || body.Status == "skipped") {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "回执格式不对"})
		return
	}
	if err := a.Store.ApplyPublishReceipt(r.Context(), s.WorkspaceID, body.TaskID, body.Status, body.URL, nil); err != nil {
		httpx.JSON(w, 404, map[string]any{"ok": false, "error": "任务不存在"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "warnings": []string{}})
}
