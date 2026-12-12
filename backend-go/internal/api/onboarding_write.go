package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── onboarding 五动作会话端点（轮11）：对位 onboarding/actions.ts ──
// profile（建人设+认领主页）/suggest（库内同行建议）/competitors（订阅）/generate（流水线闸）/readiness（八源就绪度）。
// 红线同 TS：只写用户说过的；派不出去如实说；试采/当场推荐不在向导直触发真实渠道
//（服务端采集走 worker 既有批次，防双跑与真渠道试错），note 逐条写清。

// normalizeNicheOrEmpty 与 public_pages 的 normalizeNiche 同清洗，差别只在无效时回空
// （对位 TS normalizeNiche(raw, ”) 的 fallback 口径：开场赛道不给默认词）。
func normalizeNicheOrEmpty(raw string) string {
	v := nicheCleanRe.ReplaceAllString(strings.TrimSpace(raw), "")
	r := []rune(v)
	if len(r) > 20 {
		v = string(r[:20])
	}
	if len([]rune(v)) >= 2 {
		return v
	}
	return ""
}

var xReserved = map[string]bool{"home": true, "search": true, "explore": true, "notifications": true, "messages": true, "i": true, "settings": true, "compose": true, "hashtag": true, "about": true, "tos": true, "privacy": true}

func safeDecodeSeg(s string) string {
	if d, err := url.PathUnescape(s); err == nil {
		return d
	}
	return s
}

// parseCompetitorURL 对位 lib/competitor-url.ts parseCompetitorUrl（handle 存原文、只拼 URL 时编码）。
func parseCompetitorURL(raw string) (platform, handle string, ok bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", false
	}
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", "", false
	}
	host := strings.ToLower(strings.TrimPrefix(u.Hostname(), "www."))
	var segs []string
	for _, s := range strings.Split(u.Path, "/") {
		if s = strings.TrimSpace(s); s != "" {
			segs = append(segs, s)
		}
	}
	seg := func(i int) string {
		if i >= 0 && i < len(segs) {
			return segs[i]
		}
		return ""
	}
	digits := func(s string) bool {
		if s == "" {
			return false
		}
		for _, r := range s {
			if r < '0' || r > '9' {
				return false
			}
		}
		return true
	}
	switch {
	case host == "bilibili.com" || strings.HasSuffix(host, ".bilibili.com"):
		if strings.HasPrefix(host, "space.") && digits(seg(0)) {
			return "bilibili", seg(0), true
		}
		if seg(0) == "space" && digits(seg(1)) {
			return "bilibili", seg(1), true
		}
		for _, s := range segs {
			if digits(s) {
				return "bilibili", s, true
			}
		}
	case host == "douyin.com" || strings.HasSuffix(host, ".douyin.com"):
		for i, s := range segs {
			if s == "user" && seg(i+1) != "" {
				return "douyin", safeDecodeSeg(seg(i + 1)), true
			}
		}
	case host == "xiaohongshu.com" || strings.HasSuffix(host, ".xiaohongshu.com"):
		for i, s := range segs {
			if s == "profile" && seg(i+1) != "" {
				return "xiaohongshu", seg(i + 1), true
			}
		}
	case host == "youtube.com" || strings.HasSuffix(host, ".youtube.com"):
		if strings.HasPrefix(seg(0), "@") {
			return "youtube", safeDecodeSeg(seg(0)), true
		}
		if (seg(0) == "channel" || seg(0) == "user" || seg(0) == "c") && seg(1) != "" {
			return "youtube", safeDecodeSeg(seg(1)), true
		}
	case host == "tiktok.com" || strings.HasSuffix(host, ".tiktok.com"):
		if strings.HasPrefix(seg(0), "@") {
			if name := safeDecodeSeg(strings.TrimPrefix(seg(0), "@")); name != "" {
				return "tiktok", name, true
			}
		}
	case host == "x.com" || strings.HasSuffix(host, ".x.com") || host == "twitter.com" || strings.HasSuffix(host, ".twitter.com"):
		name := strings.TrimPrefix(seg(0), "@")
		if name != "" && !xReserved[strings.ToLower(name)] {
			return "x", name, true
		}
	case host == "weibo.com" || strings.HasSuffix(host, ".weibo.com") || host == "weibo.cn" || strings.HasSuffix(host, ".weibo.cn"):
		if (seg(0) == "u" || seg(0) == "profile") && len(seg(1)) >= 5 && digits(seg(1)) {
			return "weibo", seg(1), true
		}
		if seg(0) == "n" && seg(1) != "" {
			return "weibo", safeDecodeSeg(seg(1)), true
		}
		if len(seg(0)) >= 5 && digits(seg(0)) && len(segs) == 1 {
			return "weibo", seg(0), true
		}
	case host == "kuaishou.com" || strings.HasSuffix(host, ".kuaishou.com"):
		if seg(0) == "profile" && seg(1) != "" {
			return "kuaishou", safeDecodeSeg(seg(1)), true
		}
	case host == "zhihu.com" || strings.HasSuffix(host, ".zhihu.com"):
		if (seg(0) == "people" || seg(0) == "org") && seg(1) != "" {
			return "zhihu", safeDecodeSeg(seg(1)), true
		}
	case host == "toutiao.com" || strings.HasSuffix(host, ".toutiao.com"):
		if seg(0) == "c" && seg(1) == "user" {
			for i, s := range segs {
				if s == "token" && seg(i+1) != "" {
					return "toutiao", seg(i + 1), true
				}
			}
		}
	case host == "author.baidu.com":
		if seg(0) == "home" && seg(1) != "" {
			return "baijiahao", seg(1), true
		}
	case host == "baijiahao.baidu.com":
		if seg(0) == "u" {
			if id := u.Query().Get("app_id"); id != "" {
				return "baijiahao", id, true
			}
		}
	}
	return "", "", false
}

func (a *App) onbStore(w http.ResponseWriter) (store.OnboardingStore, bool) {
	os_, ok := a.Store.(store.OnboardingStore)
	if !ok {
		notMigrated(w, "onboarding store")
		return nil, false
	}
	return os_, true
}

func (a *App) onbGuard(w http.ResponseWriter, r *http.Request, action string) (*store.Session, bool) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return nil, false
	}
	if action != "" && !canRole(s.Role, action) {
		httpx.JSON(w, 403, map[string]any{"ok": false, "error": "权限不足"})
		return nil, false
	}
	if !demoGuard(w, s) {
		return nil, false
	}
	return s, true
}

type urlResult struct {
	URL  string `json:"url"`
	OK   bool   `json:"ok"`
	Note string `json:"note"`
}

func (a *App) onboardingProfile(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.onbGuard(w, r, "persona.edit")
	if !ok {
		return
	}
	os_, ok := a.onbStore(w)
	if !ok {
		return
	}
	ws, ok := a.personaWriteStore(w)
	if !ok {
		return
	}
	var body struct {
		Niche      string   `json:"niche"`
		Platforms  []string `json:"platforms"`
		Sentence   string   `json:"sentence"`
		ProfileURL string   `json:"profileUrl"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	niche := normalizeNicheOrEmpty(body.Niche)
	if niche == "" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "赛道词要 2 到 20 个字，比如「职场成长」「家常菜」"})
		return
	}
	valid := map[string]bool{}
	for _, p := range platformList {
		valid[p.Key] = true
	}
	var plats []string
	seen := map[string]bool{}
	for _, p := range body.Platforms {
		if valid[p] && !seen[p] {
			seen[p] = true
			plats = append(plats, p)
		}
	}
	if len(plats) > 5 {
		plats = plats[:5]
	}
	if len(plats) == 0 {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "至少选一个主战平台——「抢跑窗口」要知道话题还没到哪儿"})
		return
	}
	sentence := cutRunes(body.Sentence, 200)
	// 现有卡合并：只覆盖用户给的（niche/platforms/identity 有句用句）
	rawCard := "{}"
	if ps, yes := a.Store.(store.PersonaReadStore); yes && s.AccountID != "" {
		rawCard, _, _ = ps.AccountPersonaRaw(r.Context(), s.AccountID)
	}
	existing := parsePersonaCard(rawCard)
	identity := sentence
	if identity == "" {
		identity = existing.Identity
	}
	if identity == "" {
		identity = "做" + niche + "内容的创作者"
	}
	card := sanitizePersonaCard(personaCard{
		Identity: identity, Audience: existing.Audience, ValueProp: existing.ValueProp,
		CanDo: existing.CanDo, CantDo: existing.CantDo, Tone: existing.Tone,
		Platforms: plats, Niche: niche, CoverStyle: existing.CoverStyle, CoverFont: existing.CoverFont,
	})
	cardJSON, _ := json.Marshal(card)
	memContent := "账号定位：" + orStr(card.Identity, "（未填）") + "｜受众：" + orStr(card.Audience, "（未填）")
	if _, err := ws.SavePersona(r.Context(), s.WorkspaceID, s.AccountID, s.MemberName, string(cardJSON), memContent); err != nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "保存人设失败"})
		return
	}
	// 主页链接 → 认领自己的账号
	var profile *urlResult
	rawURL := strings.TrimSpace(body.ProfileURL)
	acc, _ := os_.OnbAccountByID(r.Context(), s.AccountID)
	parsedPlat, parsedHandle, parsedOK := parseCompetitorURL(rawURL)
	if rawURL != "" && !parsedOK {
		profile = &urlResult{URL: rawURL, OK: false, Note: "没认出是哪个平台的主页链接（认得：douyin.com/user/…、xiaohongshu.com/user/profile/…、x.com/用户名、tiktok.com/@…、space.bilibili.com/数字、youtube.com/@…；短链认不出）。先跳过，之后可在「记忆与人设 → 账号管理」里填"}
	} else if parsedOK {
		label := platformNameOf(parsedPlat) + " @" + parsedHandle
		targetID := s.AccountID
		switch {
		case acc != nil && acc.Platform == parsedPlat && acc.Handle == parsedHandle:
			// 幂等，什么都不动
		case acc != nil && acc.Handle == "":
			name := ""
			if acc.Name == "我的账号" {
				name = label
			}
			_ = os_.OnbClaimUpdate(r.Context(), acc.ID, parsedPlat, parsedHandle, name)
		default:
			if existingAcc, _ := os_.OnbFindAccount(r.Context(), s.WorkspaceID, parsedPlat, parsedHandle); existingAcc != nil {
				targetID = existingAcc.ID
			} else if nid, err := os_.OnbCreateAccount(r.Context(), s.WorkspaceID, label, parsedPlat, parsedHandle, string(cardJSON)); err == nil {
				targetID = nid
			}
			if targetID != s.AccountID {
				http.SetCookie(w, &http.Cookie{Name: "beacon_account", Value: targetID, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 180 * 24 * 3600})
			}
		}
		profile = &urlResult{URL: rawURL, OK: true, Note: "已记下你的账号「" + label + "」；主页采集派发（浏览器任务）未在此触发，数据回流走既有采集通道"}
	} else {
		if acc != nil && acc.Platform == "multi" && acc.Handle == "" && len(plats) == 1 {
			_ = os_.OnbSetAccountPlatform(r.Context(), acc.ID, plats[0])
		}
		profile = &urlResult{URL: "", OK: false, Note: "还没记下你自己的主页——你的数据要回流到哪个账号得靠它。之后去「记忆与人设 → 账号管理」贴主页链接或填 ID 就行"}
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "persona": card, "profile": profile,
		"note": "保存时按主战平台预装技能/智能体（TS 静默副作用）未迁，见未迁清单"})
}

func (a *App) onboardingSuggest(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.onbGuard(w, r, "competitor.manage")
	if !ok {
		return
	}
	os_, ok := a.onbStore(w)
	if !ok {
		return
	}
	var body struct {
		Niche string `json:"niche"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	niche := normalizeNicheOrEmpty(body.Niche)
	if niche == "" {
		httpx.JSON(w, 200, map[string]any{"ok": true, "items": []any{}})
		return
	}
	rows, err := os_.OnbSuggest(r.Context(), s.WorkspaceID, niche)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "建议读取失败"})
		return
	}
	items := []map[string]any{}
	for _, c := range rows {
		items = append(items, map[string]any{"id": c.ID, "platform": c.Platform, "name": c.Name, "handle": c.Handle, "posts": c.Posts})
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "items": items})
}

func (a *App) onboardingCompetitors(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.onbGuard(w, r, "competitor.manage")
	if !ok {
		return
	}
	os_, ok := a.onbStore(w)
	if !ok {
		return
	}
	var body struct {
		URLs          []string `json:"urls"`
		CompetitorIDs []string `json:"competitorIds"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	results := []urlResult{}
	type idLabel struct{ id, label string }
	var ids []idLabel
	urlCount := 0
	for _, raw := range body.URLs {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		urlCount++
		if urlCount > 5 {
			break
		}
		plat, handle, ok := parseCompetitorURL(raw)
		if !ok {
			results = append(results, urlResult{URL: raw, OK: false, Note: "没认出是哪个平台的主页链接"})
			continue
		}
		id, _, err := os_.OnbUpsertCompetitor(r.Context(), plat, handle)
		if err != nil {
			results = append(results, urlResult{URL: raw, OK: false, Note: "建档失败"})
			continue
		}
		ids = append(ids, idLabel{id, raw})
	}
	idCount := 0
	for _, id := range body.CompetitorIDs {
		idCount++
		if idCount > 6 {
			break
		}
		if comp, _ := os_.OnbCompetitorByID(r.Context(), id); comp != nil {
			ids = append(ids, idLabel{comp.ID, comp.Name})
		}
	}
	for _, it := range ids {
		_ = os_.OnbWatchAdd(r.Context(), s.WorkspaceID, it.id)
		results = append(results, urlResult{URL: it.label, OK: true, Note: "已订阅；试采不在向导直触发（防真渠道试错），服务端采集走既有批次、插件访问即采"})
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "results": results, "subscribed": len(ids)})
}

func (a *App) onboardingGenerate(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if _, ok := a.onbGuard(w, r, "topic.manage"); !ok {
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": false, "error": "当场推荐走既有流水线（热榜采集/聚类/竞对采集在 worker 批次里跑），向导不在此直触发真实采集；订完同行后到选题页看推荐即可"})
}

// ── 八源就绪度（computeReadiness 逐项对 readiness.ts；阈值常量同源不重写数字的 Go 对应）──

const (
	minCompetitorSample = 3
	recycleMinAgeDays   = 30
	minBaselineSample   = 3
)

var hotObservable = map[string]bool{"douyin": true, "weibo": true, "bilibili": true, "zhihu": true, "baidu": true, "toutiao": true, "youtube": true}

var readinessLabels = map[string]string{
	"hot": "来自热点", "competitor": "来自竞对", "gap": "抢跑窗口", "recycle": "旧文翻新",
	"crossplat": "跨平台补发", "calendar": "节点日历", "evergreen": "常青题", "inspiration": "灵感箱",
}

// readinessLabelsEn 八源名 EN：逐条搬自 TS lib/constants.ts TOPIC_SOURCE_LABEL 的 nameEn（轮26）。
// 注意：TS readiness.ts 的 reason/action 本身只有中文（wizard 直出原文），Go 同口径保持中文不硬造。
var readinessLabelsEn = map[string]string{
	"hot": "Trending Hotlist", "competitor": "Competitor Intel", "gap": "Opportunity Gap", "recycle": "Revived Post",
	"crossplat": "Cross-platform Syndicate", "calendar": "Content Calendar", "evergreen": "Evergreen Topic", "inspiration": "Inspiration Box",
}

type readinessSource struct {
	Key string `json:"key"`
	// NameEn 新增字段（向后兼容）：en 请求时 Name 换成它回包，缺省 Name 回中文同现口径。
	Name   string         `json:"name"`
	NameEn string         `json:"nameEn,omitempty"`
	State  string         `json:"state"`
	Reason string         `json:"reason"`
	Action map[string]any `json:"action,omitempty"`
}

func nicheWordOf(card personaCard) string {
	raw := strings.TrimSpace(card.Niche)
	if raw == "" {
		raw = strings.TrimSpace(card.Identity)
	}
	if n := len([]rune(raw)); n >= 2 && n <= 20 {
		return raw
	}
	return ""
}

func computeReadiness(card personaCard, f *store.ReadinessFacts, now time.Time) (sources []readinessSource, active int, cold bool) {
	platforms := card.Platforms
	niche := nicheWordOf(card)
	add := func(s readinessSource) {
		s.Name = readinessLabels[s.Key]
		s.NameEn = readinessLabelsEn[s.Key]
		sources = append(sources, s)
	}
	if f.HotItemCount > 0 {
		add(readinessSource{Key: "hot", State: "active", Reason: "当前榜上 " + itoa(f.HotItemCount) + " 条词条正在参与筛选"})
	} else {
		add(readinessSource{Key: "hot", State: "dormant", Reason: "热榜还没采过一轮", Action: map[string]any{"text": "去热点聚合中心刷新一次", "href": "/hotlists"}})
	}
	if f.CompetitorCount > 0 {
		add(readinessSource{Key: "competitor", State: "active", Reason: "已订阅 " + itoa(f.CompetitorCount) + " 个同行，他们的高热作品会进候选池"})
	} else {
		add(readinessSource{Key: "competitor", State: "dormant", Reason: "还没订阅任何同行", Action: map[string]any{"text": "贴一个同行主页链接就能建档", "href": "/competitors"}})
	}
	var observable []string
	for _, p := range platforms {
		if hotObservable[p] || f.PostsByPlatform[p] >= minCompetitorSample {
			observable = append(observable, p)
		}
	}
	switch {
	case len(platforms) == 0:
		add(readinessSource{Key: "gap", State: "dormant", Reason: "人设里还没填主战平台，无从判断「话题还没到你这」", Action: map[string]any{"text": "去人设卡填上你主要经营的平台", "href": "/persona"}})
	case len(observable) == 0:
		names := platformNamesJoin(platforms)
		add(readinessSource{Key: "gap", State: "dormant", Reason: names + "没有公开热榜可查，得靠同行样本代替；目前该平台的同行作品不足 " + itoa(minCompetitorSample) + " 条", Action: map[string]any{"text": "多订阅几个" + names + "同行", "href": "/competitors"}})
	case f.CrossClusters == 0:
		add(readinessSource{Key: "gap", State: "dormant", Reason: "当前没有跨平台扩散中的话题——这个源只在「同一件事在多个平台同时上榜」时才有话说", Action: map[string]any{"text": "不用做什么，等下一波热点即可", "href": "/hotlists"}})
	default:
		add(readinessSource{Key: "gap", State: "active", Reason: "正在盯 " + itoa(f.CrossClusters) + " 个跨平台话题，看哪个还没到" + platformNamesJoin(observable)})
	}
	aged := 0
	for _, w := range f.OwnWorks {
		if now.Sub(w.PublishedAt).Hours()/24 >= recycleMinAgeDays {
			aged++
		}
	}
	if aged > 0 {
		add(readinessSource{Key: "recycle", State: "active", Reason: itoa(aged) + " 条旧作在等话题回温"})
	} else {
		add(readinessSource{Key: "recycle", State: "dormant", Reason: "还没有满 " + itoa(recycleMinAgeDays) + " 天的历史作品可供翻新", Action: map[string]any{"text": "把你过去发过的内容导入进来", "href": "/data"}})
	}
	byPlatform := map[string]int{}
	for _, w := range f.OwnWorks {
		if w.Views > 0 {
			byPlatform[w.Platform]++
		}
	}
	var withBaseline []string
	for p, n := range byPlatform {
		if n >= minBaselineSample {
			withBaseline = append(withBaseline, p)
		}
	}
	switch {
	case len(platforms) < 2:
		add(readinessSource{Key: "crossplat", State: "dormant", Reason: "只经营一个平台，没有可搬运的去处", Action: map[string]any{"text": "人设里补上你的第二个平台", "href": "/persona"}})
	case len(withBaseline) == 0:
		add(readinessSource{Key: "crossplat", State: "dormant", Reason: "任一平台都还不足 " + itoa(minBaselineSample) + " 条带播放的作品，算不出「哪条跑赢了你自己」", Action: map[string]any{"text": "导入历史作品或登记已发布内容", "href": "/data"}})
	default:
		add(readinessSource{Key: "crossplat", State: "active", Reason: platformNamesJoin(withBaseline) + "已有基线，能挑出跑赢自己的那几条"})
	}
	if niche != "" {
		add(readinessSource{Key: "calendar", State: "active", Reason: "按「" + niche + "」代入节点选题"})
	} else {
		add(readinessSource{Key: "calendar", State: "dormant", Reason: "人设里没填赛道，节点选题只能给通用表述", Action: map[string]any{"text": "补一句你的赛道（如「家居收纳」）", "href": "/persona"}})
	}
	if niche != "" {
		add(readinessSource{Key: "evergreen", State: "active", Reason: "已按「" + niche + "」备好常青题库"})
	} else {
		add(readinessSource{Key: "evergreen", State: "dormant", Reason: "没有赛道词就生成不了常青题（不写缺主语的废话选题）", Action: map[string]any{"text": "补一句你的赛道", "href": "/persona"}})
	}
	if f.InspirationCount > 0 {
		add(readinessSource{Key: "inspiration", State: "active", Reason: "收集箱里有 " + itoa(f.InspirationCount) + " 条待用"})
	} else {
		add(readinessSource{Key: "inspiration", State: "dormant", Reason: "收集箱是空的", Action: map[string]any{"text": "存一条刷到的内容，或从评论里挖问题", "href": "/topics?view=inspiration"}})
	}
	for _, s := range sources {
		if s.State == "active" {
			active++
		}
	}
	return sources, active, len(sources)-active >= 3
}

func platformNamesJoin(keys []string) string {
	var names []string
	for _, k := range keys {
		names = append(names, platformNameOf(k))
	}
	return strings.Join(names, "、")
}

func (a *App) onboardingReadiness(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	os_, ok := a.onbStore(w)
	if !ok {
		return
	}
	rawCard := "{}"
	if ps, yes := a.Store.(store.PersonaReadStore); yes && s.AccountID != "" {
		rawCard, _, _ = ps.AccountPersonaRaw(r.Context(), s.AccountID)
	}
	card := parsePersonaCard(rawCard)
	facts, err := os_.OnbReadinessFacts(r.Context(), s.WorkspaceID, s.AccountID, time.Now().Add(-72*time.Hour))
	if err != nil || facts == nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "就绪度读取失败"})
		return
	}
	sources, active, cold := computeReadiness(card, facts, time.Now())
	if resolveLang(r) == "en" {
		for i := range sources {
			if sources[i].NameEn != "" {
				sources[i].Name = sources[i].NameEn
			}
		}
	}
	var material map[string]any
	if facts.MaterialCount == 0 {
		material = map[string]any{"key": "material", "name": "素材唤醒", "state": "dormant", "reason": "素材库是空的——热点人人可抄，只有你的亲身经历抄不走", "action": map[string]any{"text": "记两条你的真实经历或观点", "href": "/material"}}
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "active": active, "total": len(sources), "cold": cold, "sources": sources, "material": material})
}

// ── 主页采集派发（轮17 A5）：对位 selfCollectKindFor + enqueueBrowserTask 的派发闸 ──
// 平台→kind：创作者后台优先（shipinhao/douyin/xiaohongshu/bilibili/wechat → backend），
// 主页类（x/tiktok/youtube → profile，要 handle），配方类（weibo/kuaishou/zhihu/toutiao/
// baijiahao → recipe，要 handle）。闸：无执行器（HasCollector）当场拒绝不排空活；
// 同 kind+payload 已 pending/claimed 复用不双跑（防双跑闸）；30 分钟内 done 复用在
// CreateBrowserTask 内。合成验证只入队合成任务，绝不真采真实主页。

var selfProfilePlatforms = map[string]bool{"x": true, "tiktok": true, "youtube": true}
var selfRecipePlatforms = map[string]bool{"weibo": true, "kuaishou": true, "zhihu": true, "toutiao": true, "baijiahao": true}

func (a *App) onboardingCollectSelf(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.onbGuard(w, r, "persona.edit")
	if !ok {
		return
	}
	var body struct {
		Platform string `json:"platform"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	platform := strings.TrimSpace(body.Platform)
	kind := ""
	switch {
	case selfBackendPlatforms[platform]:
		kind = "collect_self_backend"
	case selfProfilePlatforms[platform]:
		kind = "collect_self_profile"
	case selfRecipePlatforms[platform]:
		kind = "collect_self_recipe"
	default:
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "这个平台没有服务端能派的自有回填路"})
		return
	}
	payload := map[string]any{"platform": platform, "accountId": s.AccountID}
	if kind != "collect_self_backend" {
		handle := ""
		if ps, yes := a.Store.(store.PersonaReadStore); yes {
			handle, _ = ps.AccountHandle(r.Context(), s.AccountID)
		}
		if strings.TrimSpace(handle) == "" {
			httpx.JSON(w, 200, map[string]any{"ok": false, "error": "这个账号还没填主页 handle——主页/配方回填靠它拼地址，先在账号里补上再派"})
			return
		}
		payload["handle"] = strings.TrimSpace(handle)
	}
	// 执行器闸：没人领的活不排（当场说清，与 TS hasCollector 同口径）。
	if jc, yes := a.Store.(store.JobChannels); yes {
		if has, _ := jc.HasCollector(r.Context(), s.WorkspaceID); !has {
			httpx.JSON(w, 200, map[string]any{"ok": false, "error": "还没装采集插件/桌面执行器，派下去也没人领——先装好执行器再回来派（任务不会白排队 48 小时）"})
			return
		}
	}
	creator, yes := a.Store.(browserTaskCreator)
	if !yes {
		notMigrated(w, "browser task store")
		return
	}
	// 防双跑：同活已在队里 → 复用。
	if pending, perr := a.Store.(interface {
		PendingBrowserTask(context.Context, string, string, map[string]any) (string, error)
	}); perr {
		if id, _ := pending.PendingBrowserTask(r.Context(), s.WorkspaceID, kind, payload); id != "" {
			httpx.JSON(w, 200, map[string]any{"ok": true, "taskId": id, "kind": kind, "status": "pending", "reused": true,
				"note": "同一个回填已经在排队了，没有重复派（防双跑）"})
			return
		}
	}
	id, reused, err := creator.CreateBrowserTask(r.Context(), s.WorkspaceID, kind, payload, "user")
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if reused != "" {
		httpx.JSON(w, 200, map[string]any{"ok": true, "taskId": id, "kind": kind, "status": "done", "reused": true,
			"note": "半小时内刚回填过同一个主页，复用上次结果，没有重复派"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "taskId": id, "kind": kind, "status": "pending",
		"note": "已排队，等插件/桌面执行器在线领走后回填；本动作只入队，不会立刻真采"})
}
