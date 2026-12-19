package api

// settings 三页 GET 读面（轮5）：对位 TS settings/page.tsx、settings/keys、settings/account
// 的服务端取数口径，逐字段回 SPA。密钥只回掩码（解密后 maskKey 口径：前4后4），
// 明文与 enc 都不出接口；password 只回 hasPassword 布尔。

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/secrets"
	"iyunci.cn/beacon/internal/store"
)

type automationItem struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Desc  string `json:"desc"`
	// LabelEn/DescEn 逐条搬自 TS lib/jobs/automation.ts 的 labelEn/descEn（轮26）：新增字段向后兼容，
	// 请求语言为 en 时 handler 把 Label/Desc 换成 EN 回包（同 TS AutomationCard 的 isEn 取值口径），缺省回中文。
	LabelEn string `json:"labelEn,omitempty"`
	DescEn  string `json:"descEn,omitempty"`
	Job     string `json:"job,omitempty"`
	Default bool   `json:"default"`
	Adv     bool   `json:"advanced,omitempty"`
}

// automationItems 对位 TS AUTOMATION_ITEMS（7 项，文案照抄）。
var automationItems = []automationItem{
	{"dailyRecommend", "每日选题推荐", "每天清晨为账号生成今日选题推荐并推送", "Daily Topic Recommendations", "Generate and push daily topic picks every morning", "daily_recommend", true, false},
	{"autoBackfill", "数据自动同步", "按里程碑自动回流已发布内容前 7 天的真实表现（需商业数据源或插件）", "Automatic Data Sync", "Automatically backfill 7-day performance metrics via milestones (requires commercial source or extension)", "backfill_metrics", true, false},
	{"autoReview", "自动复盘", "内容发布满 7 天、数据齐全时自动生成 AI 复盘", "Automatic Post Review", "Generate AI reviews once content reaches 7 days and metrics are collected", "generate_reviews", true, false},
	{"weeklyReview", "周度运营复盘", "每周一自动生成本周运营复盘并推送", "Weekly Operations Review", "Generate and push weekly operations review every Monday", "weekly_review", true, false},
	{"alerts", "爆款/异常预警", "发布后数据增速显著偏离基线时提醒（默认关，避免打扰）", "Hit / Anomaly Alerts", "Notify when growth rate significantly diverges from baseline (off by default)", "", false, false},
	{"optimizeMemory", "记忆自动优化", "定期对长期记忆去重、生效与遗忘", "Memory Auto-Optimization", "Periodically deduplicate, promote, and decay long-term memory", "optimize_memory", true, true},
	{"pluginAutoSubscribe", "插件边逛边建档", "用插件打开某个创作者主页时，自动把他建档并加入本工作区竞对监控（关掉后只补充已订阅对象的数据）", "Extension Auto-Profile while Browsing", "Auto-profile creators and add to monitoring when viewing profiles with the extension (when off, only syncs existing subscriptions)", "", true, true},
}

// automationItemsFor 按请求语言出条目：en 时 Label/Desc 换 EN（缺 EN 回中文），其余字段不变。
func automationItemsFor(lang string) []automationItem {
	items := make([]automationItem, len(automationItems))
	copy(items, automationItems)
	if lang == "en" {
		for i := range items {
			if items[i].LabelEn != "" {
				items[i].Label = items[i].LabelEn
			}
			if items[i].DescEn != "" {
				items[i].Desc = items[i].DescEn
			}
		}
	}
	return items
}

func readAutomationConfigJSON(raw string) map[string]bool {
	out := map[string]bool{}
	for _, it := range automationItems {
		out[it.Key] = it.Default
	}
	var parsed map[string]any
	if json.Unmarshal([]byte(raw), &parsed) == nil {
		for _, it := range automationItems {
			if v, ok := parsed[it.Key].(bool); ok {
				out[it.Key] = v
			}
		}
	}
	return out
}

var platformList = []struct{ Key, Name string }{
	{"douyin", "抖音"}, {"xiaohongshu", "小红书"}, {"wechat", "公众号"}, {"bilibili", "B站"},
	{"shipinhao", "视频号"}, {"x", "X"}, {"youtube", "YouTube"}, {"tiktok", "TikTok"},
	{"weibo", "微博"}, {"zhihu", "知乎"}, {"toutiao", "头条号"}, {"baijiahao", "百家号"}, {"kuaishou", "快手"},
}

// competitorStatus 对位 TS competitorSourceStatus：有服务端链路→server，否则插件可采→plugin，否则 none。
func (a *App) competitorStatus(platform string) string {
	server := false
	switch platform {
	case "douyin", "xiaohongshu":
		server = a.Cfg.TikHubKey != ""
	case "youtube":
		server = a.Cfg.YouTubeAPIKey != ""
	case "x":
		_, key := a.Cfg.XTimeline()
		server = key != ""
	case "wechat":
		server = a.Cfg.NewRankKey != ""
	}
	if server || a.Cfg.RssHubBaseURL != "" && rssHubPlatform(platform) {
		return "server"
	}
	if pluginCollectable[platform] {
		return "plugin"
	}
	return "none"
}

// rssHubPlatform：RSSHub 兜底覆盖的主流平台（与 TS rssHubAdapter 覆盖面近似，状态口径用）。
func rssHubPlatform(p string) bool {
	switch p {
	case "douyin", "weibo", "bilibili", "zhihu", "xiaohongshu":
		return true
	}
	return false
}

// GET /api/app/settings —— 运行设置主页读面。
func (a *App) settingsMainGet(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	rs, _ := a.Store.(store.SettingsReadStore)
	providers, _ := ss.ProvidersList(r.Context(), s.TenantID)
	rawCfg, _ := ss.GetAutomation(r.Context(), s.WorkspaceID)
	cfg := readAutomationConfigJSON(rawCfg)

	names := []string{}
	for _, it := range automationItems {
		if it.Job != "" {
			names = append(names, it.Job)
		}
	}
	lastRuns := map[string]any{}
	if rs != nil {
		runs, _ := rs.LastJobRuns(r.Context(), names, 40)
		for _, run := range runs {
			if _, seen := lastRuns[run.Name]; seen {
				continue
			}
			at := run.StartedAt
			if run.FinishedAt != nil {
				at = *run.FinishedAt
			}
			d := ""
			if run.Detail != nil {
				d = *run.Detail
			}
			lastRuns[run.Name] = map[string]any{"status": run.Status, "detail": d, "at": at.Format(time.RFC3339)}
		}
	}
	enabledJobs, failedRecently := 0, 0
	for _, it := range automationItems {
		if cfg[it.Key] {
			enabledJobs++
		}
	}
	for _, v := range lastRuns {
		if m, _ := v.(map[string]any); m["status"] == "failed" {
			failedRecently++
		}
	}

	board := []map[string]any{}
	for _, p := range platformList {
		board = append(board, map[string]any{"platform": p.Key, "name": p.Name, "status": a.competitorStatus(p.Key)})
	}

	embedMocked := os.Getenv("BEACON_EMBED_API_KEY") == ""
	embed := map[string]any{"mocked": embedMocked, "model": os.Getenv("BEACON_EMBED_MODEL")}

	hotBoard, rssRow := a.hotHealthBoard(r.Context())
	hot := []map[string]any{}
	for _, hh := range hotBoard {
		hot = append(hot, map[string]any{"name": hh.Name, "kind": hh.Kind, "ok": hh.OK, "configured": hh.Configured, "detail": hh.Detail})
	}

	var shell any
	// SaaS 形态不出本机命令卡（TS canEdition('localShell') 同口径）；整机版字段已备。
	if rs != nil {
		en, allow, root, mode, timeoutSec, cdp, err := rs.WorkspaceShell(r.Context(), s.WorkspaceID)
		if err == nil {
			shell = map[string]any{"shellEnabled": en, "shellAllow": allow, "shellRoot": root, "shellExecMode": mode, "shellTimeoutSec": timeoutSec, "browserCdpUrl": cdp, "editionLocalShell": false}
		}
	}

	httpx.JSON(w, 200, map[string]any{
		"ok": true,
		"stats": map[string]any{
			"providers": len(providers), "enabledJobs": enabledJobs, "totalJobs": len(automationItems),
			"failedRecently": failedRecently, "hotSourceCount": len(hotBoard),
		},
		"automation":      map[string]any{"items": automationItemsFor(resolveLang(r)), "config": cfg, "lastRuns": lastRuns},
		"competitorBoard": board,
		"hotSources":      hot,
		"rsshub":          map[string]any{"name": rssRow.Name, "kind": rssRow.Kind, "ok": rssRow.OK, "configured": rssRow.Configured, "detail": rssRow.Detail},
		"embed":           embed,
		"shell":           shell,
	})
}

// maskKey 对位 TS maskKey：≤8 位全遮，前 4 后 4。
func maskKey(plain string) string {
	if plain == "" {
		return ""
	}
	r := []rune(plain)
	if len(r) <= 8 {
		return "****"
	}
	return string(r[:4]) + "····" + string(r[len(r)-4:])
}

// GET /api/app/settings/keys —— 接入与密钥页读面（密钥只回掩码）。
func (a *App) settingsKeysGet(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	rs, _ := a.Store.(store.SettingsReadStore)
	canManage := canRole(s.Role, "byok.manage")

	// 带 enc 的读仅用于服务端算掩码，明文/enc 都不进响应。
	withEnc, _ := ss.ProvidersForLLM(r.Context(), s.TenantID)
	masked := map[string]string{}
	for _, p := range withEnc {
		if p.Vendor == "chatgpt" {
			masked[p.ID] = "订阅登录 · 无 Key"
			continue
		}
		if plain, err := secrets.Decrypt(p.APIKeyEnc, a.Cfg.MasterKey, a.Cfg.IsProd()); err == nil {
			masked[p.ID] = maskKey(plain)
		} else {
			masked[p.ID] = "****"
		}
	}
	providers, _ := ss.ProvidersList(r.Context(), s.TenantID)
	provOut := []map[string]any{}
	okCount, arkCount := 0, 0
	for _, p := range providers {
		provOut = append(provOut, map[string]any{
			"id": p.ID, "label": p.Label, "vendor": p.Vendor, "baseUrl": p.BaseURL, "model": p.Model,
			"region": p.Region, "routing": p.Routing, "status": p.Status, "isDefault": p.IsDefault,
			"maskedKey": masked[p.ID],
		})
		if p.Status == "ok" && !looksNonChatModel(p.Model) {
			okCount++
		}
		if p.Vendor == "doubao" {
			arkCount++
		}
	}

	var ingest any
	if rs != nil {
		toks, _ := rs.IngestTokensList(r.Context(), s.WorkspaceID)
		active, revoked := []map[string]any{}, []map[string]any{}
		canRevealIngest := canRole(s.Role, "competitor.manage") && s.TenantID != store.DemoTenantID
		for _, t := range toks {
			var lastUsed any
			if t.LastUsedAt != nil {
				lastUsed = t.LastUsedAt.Format(time.RFC3339)
			}
			tokVal := maskKey(t.Token)
			if canRevealIngest {
				tokVal = t.Token
			}
			row := map[string]any{"id": t.ID, "label": t.Label, "token": tokVal, "memberName": t.MemberName, "createdAt": t.CreatedAt.Format(time.RFC3339), "lastUsedAt": lastUsed, "revoked": t.Revoked}
			if t.Revoked {
				revoked = append(revoked, row)
			} else {
				active = append(active, row)
			}
		}
		legacy, _ := rs.WorkspaceIngestToken(r.Context(), s.WorkspaceID)
		ingest = map[string]any{"active": active, "revoked": revoked, "hasLegacyToken": legacy != ""}
	}

	credView := func(platform string) any {
		c, err := ss.PublishCredGet(r.Context(), s.AccountID, platform)
		if err != nil || c == nil {
			return nil
		}
		var exp any
		if c.TokenExpiresAt != nil {
			exp = c.TokenExpiresAt.Format(time.RFC3339)
		}
		return map[string]any{"platform": c.Platform, "appId": c.AppID, "status": c.Status, "externalUid": c.ExternalUID, "tokenExpiresAt": exp}
	}

	botTotal, botActive := 0, 0
	if rs != nil {
		bots, _ := rs.BotsListByWorkspace(r.Context(), s.WorkspaceID)
		botTotal = len(bots)
		for _, b := range bots {
			if b.Enabled {
				botActive++
			}
		}
	}

	httpx.JSON(w, 200, map[string]any{
		"ok": true, "canManage": canManage,
		"stats":        map[string]any{"providers": len(providers), "okCount": okCount, "arkReady": arkCount > 0, "botTotal": botTotal, "botActive": botActive},
		"providers":    provOut,
		"ingest":       ingest,
		"publishCreds": map[string]any{"wechat": credView("wechat"), "weibo": credView("weibo")},
		"chatgpt":      map[string]any{"editionEnabled": false},
	})
}

func looksNonChatModel(model string) bool {
	m := strings.ToLower(model)
	for _, kw := range []string{"jimeng", "seedream", "seededit", "dall", "image", "tts", "whisper", "embedding", "rerank"} {
		if strings.Contains(m, kw) {
			return true
		}
	}
	return false
}

// GET /api/app/settings/account —— 账号与安全页读面（手机号只回掩码）。
func (a *App) settingsAccountGet(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	phone, wechat, found, _ := ss.MemberLoginWays(r.Context(), s.MemberID)
	_ = found
	hash, _, _ := ss.MemberPassword(r.Context(), s.MemberID)
	var maskedPhone any
	if phone != nil && *phone != "" {
		maskedPhone = maskPhone(phone)
	}
	httpx.JSON(w, 200, map[string]any{
		"ok":            true,
		"maskedPhone":   maskedPhone,
		"wechatBound":   wechat != nil && *wechat != "",
		"wechatEnabled": os.Getenv("BEACON_WECHAT_APP_ID") != "" || os.Getenv("WECHAT_APP_ID") != "",
		"hasPassword":   hash != nil && *hash != "",
		// SaaS 形态：对外令牌卡与企业应用绑定卡整卡不出（TS apiEnabled/canEdition 同口径）。
		"apiTokensEnabled":     a.Cfg.APIEnabled(),
		"oaEnabled":            false,
		"passwordLoginEnabled": false,
		"isDemo":               s.TenantID == store.DemoTenantID,
		"role":                 s.Role,
		"canExport":            canRole(s.Role, "data.export"),
	})
}
