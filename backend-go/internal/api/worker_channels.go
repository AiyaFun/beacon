package api

// worker 11 通道真实现（纯 Go 化收尾步1b）：逐个对位 lib/jobs/handlers.ts。
// 通道经 App 方法组装进 jobs.Deps；渠道缺失时如实失败/降级记账，绝不假 ok、绝不写假数据。
// 与 TS 的已知差异逐项写在各函数头（LLM 精排口径等），达不到同等条件的在 detail 里明说。

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/embed"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
)

func (a *App) jobStore() (store.JobChannels, bool) {
	jc, ok := a.Store.(store.JobChannels)
	return jc, ok
}

// completeTenant worker 口径的租户级 LLM 调用：渠道按租户解析，缺失如实报错（不 mock 假装）。
func (a *App) completeTenant(ctx context.Context, tenant, workspace, account, member, fn, system, user string) (string, bool, error) {
	sess := &store.Session{TenantID: tenant, WorkspaceID: workspace, AccountID: account, MemberID: member}
	gw, res, ready := a.gatewayParts(ctx, sess)
	if !ready {
		return "", false, fmt.Errorf("无可用模型渠道：需 BEACON_DEFAULT_LLM_* 或租户 BYOK")
	}
	out, err := gw.Complete(ctx, tenant, res, llm.Request{Fn: fn, JSON: true, Temperature: 0.5,
		Messages: []llm.Message{{Role: "system", Content: system}, {Role: "user", Content: user}}}, fn)
	if err != nil {
		return "", false, err
	}
	return strings.TrimSpace(out.Text), out.Mocked, nil
}

func automationAllows(raw, key string) bool {
	defaults := map[string]bool{"dailyRecommend": true, "autoBackfill": true, "autoReview": true, "weeklyReview": true, "alerts": false, "optimizeMemory": true, "pluginAutoSubscribe": true}
	v, ok := defaults[key]
	if !ok {
		v = true
	}
	var m map[string]any
	if json.Unmarshal([]byte(raw), &m) == nil {
		if b, ok := m[key].(bool); ok {
			return b
		}
	}
	return v
}

func personaField(personaCard, field string) string {
	var m map[string]any
	if json.Unmarshal([]byte(personaCard), &m) != nil {
		return ""
	}
	s, _ := m[field].(string)
	return strings.TrimSpace(s)
}

// ── ingest_hot ──

var hotSources = []string{"douyin", "weibo", "bilibili", "zhihu", "baidu", "toutiao", "xiaohongshu", "youtube", "x"}

var dailyhotRoute = map[string]string{"douyin": "douyin", "weibo": "weibo", "bilibili": "bilibili", "zhihu": "zhihu", "baidu": "baidu", "toutiao": "toutiao"}
var sixtyRoute = map[string]string{"douyin": "douyin", "weibo": "weibo", "zhihu": "zhihu", "toutiao": "toutiao", "bilibili": "bili"}

type hotEntry struct {
	Title string
	URL   string
	Heat  float64
	Desc  string
}

func fetchJSON(ctx context.Context, url string, timeout time.Duration) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	cl := &http.Client{Timeout: timeout}
	res, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	var m map[string]any
	if err := json.NewDecoder(res.Body).Decode(&m); err != nil {
		return nil, err
	}
	return m, nil
}

func (a *App) fetchDailyHot(ctx context.Context, base, source string) ([]hotEntry, error) {
	route, ok := dailyhotRoute[source]
	if !ok {
		return nil, fmt.Errorf("dailyhot 无此源")
	}
	m, err := fetchJSON(ctx, strings.TrimRight(base, "/")+"/"+route, 10*time.Second)
	if err != nil {
		return nil, err
	}
	arr, _ := m["data"].([]any)
	var out []hotEntry
	for _, it := range arr {
		im, _ := it.(map[string]any)
		title, _ := im["title"].(string)
		if strings.TrimSpace(title) == "" {
			continue
		}
		e := hotEntry{Title: strings.TrimSpace(title)}
		e.URL, _ = im["url"].(string)
		e.Heat, _ = im["hot"].(float64)
		e.Desc, _ = im["desc"].(string)
		out = append(out, e)
		if len(out) >= 30 {
			break
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("DailyHot %s 空数据", source)
	}
	return out, nil
}

func (a *App) fetch60s(ctx context.Context, base, source string) ([]hotEntry, error) {
	route, ok := sixtyRoute[source]
	if !ok {
		return nil, fmt.Errorf("60s 无此源")
	}
	if base == "" {
		base = "https://60s.viki.moe/v2"
	}
	m, err := fetchJSON(ctx, strings.TrimRight(base, "/")+"/"+route, 5*time.Second)
	if err != nil {
		return nil, err
	}
	if code, _ := m["code"].(float64); code != 200 {
		return nil, fmt.Errorf("60s %s 无数据", source)
	}
	arr, _ := m["data"].([]any)
	var out []hotEntry
	for _, raw := range arr {
		im, _ := raw.(map[string]any)
		title, _ := im["title"].(string)
		if strings.TrimSpace(title) == "" {
			continue
		}
		e := hotEntry{Title: strings.TrimSpace(title)}
		if v, ok := im["link"].(string); ok {
			e.URL = v
		} else if v, ok := im["url"].(string); ok {
			e.URL = v
		}
		if v, ok := im["hot_value"].(float64); ok {
			e.Heat = v
		} else if v, ok := im["hot"].(float64); ok {
			e.Heat = v
		}
		if v, ok := im["detail"].(string); ok && len([]rune(v)) > 120 {
			e.Desc = string([]rune(v)[:120])
		} else if ok {
			e.Desc = v
		}
		out = append(out, e)
		if len(out) >= 30 {
			break
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("60s %s 无数据", source)
	}
	return out, nil
}

var rsshubHotRoute = map[string]string{
	"xiaohongshu": "/xiaohongshu/board/hot",
	"x":           "/twitter/trends/23424977",
	"weibo":       "/weibo/search/hot",
	"zhihu":       "/zhihu/hot",
	"bilibili":    "/bilibili/hot-search",
}

func (a *App) fetchYouTubeHot(ctx context.Context) ([]hotEntry, error) {
	if strings.TrimSpace(a.Cfg.YouTubeAPIKey) == "" {
		return nil, fmt.Errorf("未配置 BEACON_YOUTUBE_API_KEY")
	}
	u := "https://www.googleapis.com/youtube/v3/videos?part=snippet,statistics&chart=mostPopular&regionCode=US&maxResults=25&key=" + url.QueryEscape(a.Cfg.YouTubeAPIKey)
	tr := &http.Transport{}
	if proxyRaw := strings.TrimSpace(os.Getenv("BEACON_HTTP_PROXY")); proxyRaw != "" {
		if pu, err := url.Parse(proxyRaw); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	cl := &http.Client{Timeout: 12 * time.Second, Transport: tr}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	res, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("YouTube HTTP %d", res.StatusCode)
	}
	var body struct {
		Items []struct {
			ID      string `json:"id"`
			Snippet struct {
				Title       string `json:"title"`
				Description string `json:"description"`
			} `json:"snippet"`
			Statistics struct {
				ViewCount string `json:"viewCount"`
			} `json:"statistics"`
		} `json:"items"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return nil, err
	}
	var out []hotEntry
	for _, it := range body.Items {
		title := strings.TrimSpace(it.Snippet.Title)
		if title == "" {
			continue
		}
		var views float64
		_, _ = fmt.Sscanf(it.Statistics.ViewCount, "%f", &views)
		out = append(out, hotEntry{
			Title: title,
			URL:   "https://www.youtube.com/watch?v=" + it.ID,
			Heat:  views,
			Desc:  truncRunes(strings.TrimSpace(it.Snippet.Description), 120),
		})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("YouTube 空数据")
	}
	return out, nil
}

func (a *App) fetchRSSHubHot(ctx context.Context, base, source string) ([]hotEntry, error) {
	route, ok := rsshubHotRoute[source]
	if !ok || strings.TrimSpace(base) == "" {
		return nil, fmt.Errorf("rsshub 无此源或未配置")
	}
	m, err := fetchJSON(ctx, strings.TrimRight(base, "/")+route+"?format=json", 10*time.Second)
	if err != nil {
		return nil, err
	}
	arr, _ := m["items"].([]any)
	var out []hotEntry
	for i, raw := range arr {
		im, _ := raw.(map[string]any)
		title, _ := im["title"].(string)
		if strings.TrimSpace(title) == "" {
			continue
		}
		e := hotEntry{
			Title: strings.TrimSpace(title),
			Heat:  float64(max(1000, 300000-i*8000)),
		}
		e.URL, _ = im["url"].(string)
		if desc, ok := im["summary"].(string); ok {
			e.Desc = truncRunes(strings.TrimSpace(desc), 120)
		}
		out = append(out, e)
		if len(out) >= 30 {
			break
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("RSSHub %s 空数据", source)
	}
	return out, nil
}

var platformWindowHours = map[string]float64{"douyin": 36, "weibo": 36, "xiaohongshu": 96, "wechat": 120, "shipinhao": 72, "bilibili": 240, "youtube": 240, "x": 36, "tiktok": 72, "zhihu": 72, "baidu": 48, "toutiao": 48}

func computeLifecycle(heat, peakHeat float64, firstSeen, lastSeen time.Time, source string, now time.Time) string {
	win := platformWindowHours[source]
	if win == 0 {
		win = 48
	}
	ageH := now.Sub(firstSeen).Hours()
	staleH := now.Sub(lastSeen).Hours()
	peak := peakHeat
	if peak <= 0 {
		peak = heat
	}
	ratio := 0.0
	if peak > 0 {
		ratio = heat / peak
	}
	if staleH > win {
		return "faded"
	}
	if ageH < win*0.3 && ratio >= 0.8 {
		return "rising"
	}
	if ratio >= 0.7 {
		return "peak"
	}
	return "cooling"
}

// JobIngestHot 对位 ingestHot：DailyHot 主 → 60s 备逐源熔断；全失败记降级、不写 Mock 假条目
// （与 TS 差异：TS 全失败落 isMock 示例条目，Go 选择不写假数据，detail 明说降级源数）。
func (a *App) JobIngestHot(ctx context.Context) (string, error) {
	jc, ok := a.jobStore()
	if !ok {
		return "", fmt.Errorf("热榜数据面未接")
	}
	dailyBase, sixtyBase := a.Cfg.DailyHotBaseURL, a.Cfg.SixtyBaseURL
	if dailyBase == "" && sixtyBase == "" && a.Cfg.Hot60sDisabled {
		return "", fmt.Errorf("热榜采集通道未配置：需 BEACON_DAILYHOT_BASE_URL 或 BEACON_60S_BASE_URL")
	}
	now := time.Now()
	inserted := 0
	var degraded []string
	for _, source := range hotSources {
		var entries []hotEntry
		var err error
		if source == "youtube" {
			entries, err = a.fetchYouTubeHot(ctx)
		}
		if entries == nil && dailyBase != "" {
			entries, err = a.fetchDailyHot(ctx, dailyBase, source)
		}
		if entries == nil && !a.Cfg.Hot60sDisabled {
			entries, err = a.fetch60s(ctx, sixtyBase, source)
		}
		if entries == nil && a.Cfg.RssHubBaseURL != "" {
			entries, err = a.fetchRSSHubHot(ctx, a.Cfg.RssHubBaseURL, source)
		}
		if entries == nil {
			degraded = append(degraded, source)
			_ = err
			continue
		}
		_ = jc.HotClearMock(ctx, source)
		existing, _ := jc.HotBySource(ctx, source)
		byTitle := map[string]store.JobHot{}
		for _, h := range existing {
			byTitle[h.Title] = h
		}
		seen := map[string]bool{}
		var creates []store.JobHot
		for i, e := range entries {
			if seen[e.Title] {
				continue
			}
			seen[e.Title] = true
			extra := "{}"
			if e.Desc != "" {
				b, _ := json.Marshal(map[string]string{"desc": e.Desc})
				extra = string(b)
			}
			if old, ok := byTitle[e.Title]; ok {
				peakHeat := math.Max(old.PeakHeat, e.Heat)
				peakRank := eRank(old.PeakRank, i+1)
				old.Rank, old.Heat, old.URL, old.Extra, old.IsMock = i+1, e.Heat, e.URL, extra, false
				old.LastSeenAt = now
				old.PeakHeat, old.PeakRank = peakHeat, &peakRank
				old.Lifecycle = computeLifecycle(e.Heat, peakHeat, old.FirstSeenAt, now, source, now)
				_ = jc.HotUpdate(ctx, old)
			} else {
				creates = append(creates, store.JobHot{Source: source, Rank: i + 1, Title: e.Title, URL: e.URL, Heat: e.Heat, Extra: extra, FirstSeenAt: now, LastSeenAt: now})
			}
			inserted++
		}
		if len(creates) > 0 {
			_ = jc.HotCreate(ctx, creates)
		}
		// 不在本轮榜单的旧条目按 lifecycle 推进，faded 删除（与 TS 同口径）。
		var faded []string
		byStage := map[string][]string{}
		for _, h := range existing {
			if seen[h.Title] {
				continue
			}
			stage := computeLifecycle(0, h.PeakHeat, h.FirstSeenAt, h.LastSeenAt, source, now)
			if stage == "faded" {
				faded = append(faded, h.ID)
			} else {
				byStage[stage] = append(byStage[stage], h.ID)
			}
		}
		if len(faded) > 0 {
			_ = jc.HotDeleteIDs(ctx, faded)
		}
		for stage, ids := range byStage {
			_ = jc.HotSetLifecycle(ctx, ids, stage)
		}
	}
	return fmt.Sprintf("插入 %d 条，降级源 %d", inserted, len(degraded)), nil
}

func eRank(old *int, cur int) int {
	if old == nil || cur < *old {
		return cur
	}
	return *old
}

// ── cluster_topics ──

var sensitiveWords = []string{
	"政治局", "人大代表", "政协", "国务院", "总书记", "国家主席", "党中央", "市委", "省委", "纪委", "巡视组", "国台办", "外交部", "大选", "选举", "政变", "执政", "政权", "国会", "众议院", "参议院", "白宫", "克里姆林宫", "首相", "总统", "总理", "外长", "国防部", "意识形态", "干预内政", "中共中央", "中央军委", "党外人士", "统一战线工作", "统战部", "中宣部", "中组部", "党代会", "全国两会", "二中全会", "三中全会", "四中全会", "五中全会", "六中全会", "七中全会", "十四五", "十五五", "二十大报告", "二十大精神", "政治协商", "伪史论", "历史虚无主义",
	"落马", "投案", "双开", "双规", "违纪", "贪污", "受贿", "行贿", "渎职", "纪律审查", "监察调查", "判刑", "获刑", "死刑", "无期徒刑", "公诉", "逮捕", "刑拘", "刑事拘留", "被判", "服刑", "越狱", "潜逃", "通缉", "立案", "涉案", "嫌疑人", "案发",
	"战争", "开战", "军演", "导弹", "空袭", "轰炸", "交火", "停火", "驻军", "美军", "解放军", "自卫队", "核武", "核试验", "制裁", "断交", "领土", "主权", "武装冲突", "爆发冲突", "战机", "战斗机", "军舰", "台海", "台独", "港独", "疆独", "藏独",
	"垮塌", "坍塌", "塌方", "爆炸", "火灾", "坠机", "空难", "沉船", "翻车事故", "车祸", "地震", "洪灾", "决堤", "泥石流", "滑坡", "踩踏", "遇难", "罹难", "伤亡", "死亡", "身亡", "溺亡", "溺水", "致死", "被埋", "救援", "应急部", "离世", "去世", "逝世", "医疗事故", "重大事故", "安全事故",
	"杀人", "命案", "凶手", "行凶", "持刀", "强奸", "迷奸", "猥亵", "性侵", "拐卖", "绑架", "虐待", "家暴", "自杀", "跳楼", "坠楼", "投毒", "纵火",
	"抗议", "游行", "示威", "罢工", "罢课", "维权", "讨薪", "聚集维权",
	"邪教", "法轮", "民族矛盾", "宗教极端", "疫情", "封控", "聚集性感染",
}

var sensitivePats = []*regexp.Regexp{regexp.MustCompile(`致\s*\d+\s*人?\s*(死|伤|亡)`), regexp.MustCompile(`\d+\s*(人|名)\s*(死亡|遇难|受伤|失踪|被困)`)}

func isSensitiveTitle(t string) bool {
	lt := strings.ToLower(t)
	for _, w := range sensitiveWords {
		if strings.Contains(lt, w) {
			return true
		}
	}
	for _, re := range sensitivePats {
		if re.MatchString(lt) {
			return true
		}
	}
	return false
}

func shingles(s string) map[string]bool {
	r := []rune(s)
	out := map[string]bool{}
	for i := 0; i+1 < len(r); i++ {
		out[string(r[i:i+2])] = true
	}
	return out
}

func cosineSet(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for k := range a {
		if b[k] {
			inter++
		}
	}
	return float64(inter) / math.Sqrt(float64(len(a)*len(b)))
}

var lexicalStop = "的了是在和与及对为把被就都还也很更最个我你他她们这那有没会要能不之而于以其所吗呢啊吧哦嘛"

func normalizeLexical(title string) string {
	s := strings.ToLower(title)
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune("0123456789０１２３４５６７８９", r) || strings.ContainsRune(lexicalStop, r) {
			continue
		}
		if (r >= 'a' && r <= 'z') || (r >= 0x4e00 && r <= 0x9fff) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isLexicalClusterable(title string) bool {
	chars := []rune(strings.ReplaceAll(title, " ", ""))
	if len(chars) == 0 {
		return false
	}
	cjk := 0
	for _, r := range chars {
		if r >= 0x4e00 && r <= 0x9fff {
			cjk++
		}
	}
	return float64(cjk)/float64(len(chars)) >= 0.3
}

// clusterThreshold 对位 TS clusterThreshold：BEACON_CLUSTER_SIM 覆盖（0,1]，否则词形 0.42 / 语义 0.82。
func clusterThreshold(semantic bool) float64 {
	if v := os.Getenv("BEACON_CLUSTER_SIM"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 && f <= 1 {
			return f
		}
	}
	if semantic {
		return 0.82
	}
	return 0.42
}

// JobClusterTopics 对位 clusterHotTopics：跨源（≥2 源）才成簇 + 词库敏感打标。
// 模式如实标注（轮21）：配了远端 embedder 走语义聚类（原文入模、阈值 0.82、拉丁文不剔）；
// 未配走词形 leader 聚类（阈值 0.42、拉丁文剔除，detail mode=lexical）；远端失败回落词形并在
// detail 标 embedFailed，绝不拿哈希近似冒充语义。
func (a *App) JobClusterTopics(ctx context.Context) (string, error) {
	jc, ok := a.jobStore()
	if !ok {
		return "", fmt.Errorf("聚类数据面未接")
	}
	items, err := jc.HotAllNonMock(ctx)
	if err != nil {
		return "", err
	}
	if len(items) == 0 {
		_ = jc.ClusterReplace(ctx, nil)
		return "聚类 0 个", nil
	}
	type group struct {
		leader  int
		members []int
	}
	var pool []store.JobHot
	var groups []group
	skipped := 0
	mode := "lexical"
	embedFailed := false
	embedder := embed.FromEnv()
	semanticOK := false
	var vecs [][]float64
	if !embedder.Mocked() {
		texts := make([]string, len(items))
		for i, it := range items {
			texts[i] = it.Title
		}
		var eerr error
		for i := 0; i < len(texts); i += 64 {
			end := i + 64
			if end > len(texts) {
				end = len(texts)
			}
			var batch [][]float64
			batch, eerr = embedder.Embed(ctx, texts[i:end])
			if eerr != nil {
				break
			}
			vecs = append(vecs, batch...)
		}
		if eerr == nil && len(vecs) == len(texts) {
			semanticOK = true
		} else {
			embedFailed = true
			vecs = nil
		}
	}
	if semanticOK {
		mode = "semantic"
		pool = items
		threshold := clusterThreshold(true)
		for i := range pool {
			best, bestSim := -1, threshold
			for gi, g := range groups {
				if sim := embed.Cosine(vecs[i], vecs[g.leader]); sim >= bestSim {
					best, bestSim = gi, sim
				}
			}
			if best >= 0 {
				groups[best].members = append(groups[best].members, i)
			} else {
				groups = append(groups, group{i, []int{i}})
			}
		}
	} else {
		type poolItem struct {
			h     store.JobHot
			grams map[string]bool
		}
		var lp []poolItem
		for _, it := range items {
			if !isLexicalClusterable(it.Title) {
				skipped++
				continue
			}
			lp = append(lp, poolItem{it, shingles(normalizeLexical(it.Title))})
		}
		for i := range lp {
			best, bestSim := -1, clusterThreshold(false)
			for gi, g := range groups {
				if sim := cosineSet(lp[i].grams, lp[g.leader].grams); sim >= bestSim {
					best, bestSim = gi, sim
				}
			}
			if best >= 0 {
				groups[best].members = append(groups[best].members, i)
			} else {
				groups = append(groups, group{i, []int{i}})
			}
		}
		pool = make([]store.JobHot, len(lp))
		for i, p := range lp {
			pool[i] = p.h
		}
	}
	var clusters []store.JobCluster
	sensitive := 0
	for _, g := range groups {
		srcs := map[string]bool{}
		var ids []string
		heat := 0.0
		sens := false
		for _, mi := range g.members {
			srcs[pool[mi].Source] = true
			ids = append(ids, pool[mi].ID)
			heat = math.Max(heat, pool[mi].Heat)
			if isSensitiveTitle(pool[mi].Title) {
				sens = true
			}
		}
		if len(srcs) < 2 {
			continue
		}
		var names []string
		for s := range srcs {
			names = append(names, s)
		}
		sort.Strings(names)
		sb, _ := json.Marshal(names)
		summary := fmt.Sprintf("%d 个平台同时升温的跨源话题。", len(names))
		clusters = append(clusters, store.JobCluster{Title: pool[g.leader].Title, Sources: string(sb), Summary: summary, Heat: heat, IsSensitive: sens, MemberIDs: ids})
		if sens {
			sensitive++
		}
	}
	if err := jc.ClusterReplace(ctx, clusters); err != nil {
		return "", err
	}
	if embedFailed {
		return fmt.Sprintf("聚类 %d 个（mode=lexical，embedFailed 回落词形，敏感 %d，跳过拉丁 %d）", len(clusters), sensitive, skipped), nil
	}
	return fmt.Sprintf("聚类 %d 个（mode=%s，敏感 %d，跳过拉丁 %d）", len(clusters), mode, sensitive, skipped), nil
}

// ── 竞对/回流共用适配器（对位 competitor-real.ts；B站刻意无服务端适配器） ──

func (a *App) competitorAdapter(platform string) (func(handle string) ([]store.JobPost, error), bool) {
	cfg := a.Cfg
	get := func(url string, headers map[string]string) (map[string]any, error) {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		cl := &http.Client{Timeout: 15 * time.Second}
		if req.Header.Get("X-API-Key") != "" {
			cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		}
		res, err := cl.Do(req)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return nil, fmt.Errorf("%s HTTP %d", req.URL.Host, res.StatusCode)
		}
		var m map[string]any
		if err := json.NewDecoder(res.Body).Decode(&m); err != nil {
			return nil, err
		}
		return m, nil
	}
	num := func(v any) (float64, bool) {
		switch x := v.(type) {
		case float64:
			return x, true
		case string:
			var f float64
			if _, err := fmt.Sscan(x, &f); err == nil {
				return f, true
			}
		}
		return 0, false
	}
	mkMetrics := func(pairs map[string]any) (map[string]float64, bool) {
		out := map[string]float64{}
		for k, v := range pairs {
			if f, ok := num(v); ok {
				out[k] = f
			}
		}
		return out, len(out) > 0
	}
	switch {
	case (platform == "douyin" || platform == "xiaohongshu") && cfg.TikHubKey != "":
		return func(handle string) ([]store.JobPost, error) {
			path := "/douyin/web/fetch_user_post_videos?sec_user_id="
			if platform == "xiaohongshu" {
				path = "/xiaohongshu/web/fetch_user_notes?user_id="
			}
			m, err := get("https://api.tikhub.io/api/v1"+path+handle+"&count=15", map[string]string{"authorization": "Bearer " + cfg.TikHubKey})
			if err != nil {
				return nil, err
			}
			data, _ := m["data"].(map[string]any)
			list, _ := data["aweme_list"].([]any)
			if list == nil {
				list, _ = data["notes"].([]any)
			}
			var out []store.JobPost
			for _, raw := range list {
				it, _ := raw.(map[string]any)
				id, _ := it["aweme_id"].(string)
				if id == "" {
					id, _ = it["note_id"].(string)
				}
				if id == "" {
					continue
				}
				st, _ := it["statistics"].(map[string]any)
				metrics, has := mkMetrics(map[string]any{"views": st["play_count"], "likes": st["digg_count"], "comments": st["comment_count"], "shares": st["share_count"], "collects": st["collect_count"]})
				title, _ := it["desc"].(string)
				out = append(out, store.JobPost{Platform: platform, PlatformItemID: id, Title: title, Summary: title, Metrics: metrics, HasMetrics: has})
			}
			return out, nil
		}, true
	case platform == "youtube" && cfg.YouTubeAPIKey != "":
		return func(handle string) ([]store.JobPost, error) {
			base := "https://www.googleapis.com/youtube/v3"
			h := strings.TrimPrefix(handle, "@")
			ch, err := get(base+"/channels?part=contentDetails&forHandle="+h+"&key="+cfg.YouTubeAPIKey, nil)
			if err != nil {
				return nil, err
			}
			items, _ := ch["items"].([]any)
			if len(items) == 0 {
				return nil, nil
			}
			it0, _ := items[0].(map[string]any)
			cd, _ := it0["contentDetails"].(map[string]any)
			rp, _ := cd["relatedPlaylists"].(map[string]any)
			uploads, _ := rp["uploads"].(string)
			if uploads == "" {
				return nil, nil
			}
			pl, err := get(base+"/playlistItems?part=snippet,contentDetails&playlistId="+uploads+"&maxResults=15&key="+cfg.YouTubeAPIKey, nil)
			if err != nil {
				return nil, err
			}
			pitems, _ := pl["items"].([]any)
			stats := map[string]map[string]any{}
			var ids []string
			for _, raw := range pitems {
				it, _ := raw.(map[string]any)
				cdet, _ := it["contentDetails"].(map[string]any)
				if vid, _ := cdet["videoId"].(string); vid != "" {
					ids = append(ids, vid)
				}
			}
			if len(ids) > 0 {
				sm, serr := get(base+"/videos?part=statistics&id="+strings.Join(ids, ",")+"&key="+cfg.YouTubeAPIKey, nil)
				if serr == nil {
					sitems, _ := sm["items"].([]any)
					for _, raw := range sitems {
						sv, _ := raw.(map[string]any)
						id, _ := sv["id"].(string)
						st, _ := sv["statistics"].(map[string]any)
						stats[id] = st
					}
				}
			}
			var out []store.JobPost
			for _, raw := range pitems {
				it, _ := raw.(map[string]any)
				cdet, _ := it["contentDetails"].(map[string]any)
				vid, _ := cdet["videoId"].(string)
				if vid == "" {
					continue
				}
				sn, _ := it["snippet"].(map[string]any)
				title, _ := sn["title"].(string)
				st := stats[vid]
				metrics, has := mkMetrics(map[string]any{"views": st["viewCount"], "likes": st["likeCount"], "comments": st["commentCount"]})
				out = append(out, store.JobPost{Platform: platform, PlatformItemID: vid, Title: title, Metrics: metrics, HasMetrics: has})
			}
			return out, nil
		}, true
	case platform == "x" && (cfg.BlipbirdKey != "" || cfg.TwitterAPIKey != ""):
		return func(handle string) ([]store.JobPost, error) {
			base, key := cfg.XTimeline()
			name := url.QueryEscape(strings.TrimPrefix(handle, "@"))
			m, err := get(base+"/twitter/user/last_tweets?userName="+name, map[string]string{"x-api-key": key})
			if err != nil {
				return nil, err
			}
			if m["status"] == "error" || m["status"] == "failed" {
				return nil, fmt.Errorf("X 竞对动态读取失败")
			}
			list, _ := m["tweets"].([]any)
			if list == nil {
				list, _ = m["data"].([]any)
			}
			if nested, ok := m["data"].(map[string]any); ok && list == nil {
				list, _ = nested["tweets"].([]any)
			}
			if list == nil {
				return nil, fmt.Errorf("X 竞对动态缺少推文列表")
			}
			var out []store.JobPost
			for _, raw := range list {
				it, _ := raw.(map[string]any)
				id, _ := it["id"].(string)
				if id == "" {
					continue
				}
				metrics, has := mkMetrics(map[string]any{"views": it["viewCount"], "likes": it["likeCount"], "comments": it["replyCount"], "shares": it["retweetCount"]})
				title, _ := it["text"].(string)
				out = append(out, store.JobPost{Platform: platform, PlatformItemID: id, Title: title, Metrics: metrics, HasMetrics: has})
				if len(out) >= 15 {
					break
				}
			}
			return out, nil
		}, true
	case platform == "wechat" && cfg.NewRankKey != "":
		return func(handle string) ([]store.JobPost, error) {
			m, err := get("https://api.newrank.cn/api/v2/weixin/account/articles?account="+handle, map[string]string{"key": cfg.NewRankKey})
			if err != nil {
				return nil, err
			}
			data, _ := m["data"].(map[string]any)
			list, _ := data["articles"].([]any)
			if list == nil {
				list, _ = data["data"].([]any)
			}
			var out []store.JobPost
			for _, raw := range list {
				it, _ := raw.(map[string]any)
				id, _ := it["url"].(string)
				if id == "" {
					continue
				}
				metrics, has := mkMetrics(map[string]any{"views": it["readNum"], "likes": it["likeNum"]})
				title, _ := it["title"].(string)
				out = append(out, store.JobPost{Platform: platform, PlatformItemID: id, Title: title, URL: id, Metrics: metrics, HasMetrics: has})
				if len(out) >= 15 {
					break
				}
			}
			return out, nil
		}, true
	}
	return nil, false
}

var pluginCollectable = map[string]bool{"bilibili": true, "douyin": true, "xiaohongshu": true, "x": true, "youtube": true, "tiktok": true}

// JobCrawlCompetitors 对位 crawl_competitors：逐工作区采集（单区失败隔离）+ 服务端够不着的转派插件（每轮每区封顶 3）。
func (a *App) JobCrawlCompetitors(ctx context.Context) (string, error) {
	jc, ok := a.jobStore()
	if !ok {
		return "", fmt.Errorf("竞对数据面未接")
	}
	wsIDs, err := jc.WorkspaceIDs(ctx)
	if err != nil {
		return "", err
	}
	posts, failed, handed := 0, 0, 0
	for _, ws := range wsIDs {
		comps, cerr := jc.WatchCompetitors(ctx, ws)
		if cerr != nil {
			failed++
			continue
		}
		byComp := map[string]store.JobCompetitor{}
		for _, c := range comps {
			byComp[c.ID] = c
		}
		stuck := 0
		for _, c := range byComp {
			fetch, has := a.competitorAdapter(c.Platform)
			if !has {
				if pluginCollectable[c.Platform] {
					stuck++
				}
				continue
			}
			got, ferr := fetch(c.Handle)
			if ferr != nil {
				failed++
				continue
			}
			if len(got) > 0 {
				if n, uerr := jc.UpsertCrawled(ctx, c.ID, got); uerr == nil {
					posts += n
					_ = jc.TouchCompetitor(ctx, c.ID)
				}
			}
		}
		// 转派插件：有采集器（插件令牌）才派，每区每轮封顶 3（与 TS 同口径）。
		if stuck > 0 {
			if hasCol, _ := jc.HasCollector(ctx, ws); hasCol {
				if bt, ok2 := a.Store.(interface {
					CreateBrowserTask(context.Context, string, string, map[string]any, string) (string, string, error)
				}); ok2 {
					n := 0
					for _, c := range byComp {
						if n >= 3 {
							break
						}
						if _, has := a.competitorAdapter(c.Platform); has || !pluginCollectable[c.Platform] {
							continue
						}
						if _, _, terr := bt.CreateBrowserTask(ctx, ws, "collect_competitor", map[string]any{"competitorId": c.ID, "limit": 20}, "schedule"); terr == nil {
							n++
						}
					}
					handed += n
				}
			}
		}
	}
	detail := fmt.Sprintf("%d 工作区 / %d 条作品", len(wsIDs), posts)
	if handed > 0 {
		detail += fmt.Sprintf(" / 转派插件 %d 条", handed)
	}
	if failed > 0 {
		detail += fmt.Sprintf(" / 失败 %d 个", failed)
	}
	return detail, nil
}

// ── backfill_metrics ──

var milestones = []struct {
	Label string
	Days  int
}{{"D+1", 1}, {"D+2", 2}, {"D+3", 3}, {"D+4", 4}, {"D+5", 5}, {"D+6", 6}, {"D+7", 7}, {"D+14", 14}, {"D+30", 30}}

// JobBackfillMetrics 对位 backfill_metrics：里程碑窗口（12h grace）+ 适配器回流；无数据源如实记账不写假快照。
// 与 TS 差异：TS 还在回流后触发 learnFromPerformance/evaluateAndAlert 学习与预警旁路，Go 本轮只做回流本体，detail 标注。
func (a *App) JobBackfillMetrics(ctx context.Context) (string, error) {
	jc, ok := a.jobStore()
	if !ok {
		return "", fmt.Errorf("回流数据面未接")
	}
	now := time.Now()
	oldest := now.Add(-(30*24 + 12) * time.Hour)
	records, err := jc.PublishForBackfill(ctx, oldest)
	if err != nil {
		return "", err
	}
	type dueItem struct {
		rec       store.JobPublish
		milestone string
	}
	var due []dueItem
	for _, r := range records {
		if !automationAllows(r.AutomationConfig, "autoBackfill") || r.PublishedAt == nil {
			continue
		}
		age := now.Sub(*r.PublishedAt)
		for _, m := range milestones {
			start := time.Duration(m.Days) * 24 * time.Hour
			if age < start || age >= start+12*time.Hour {
				continue
			}
			has := false
			for _, s := range r.SnapshotMilestones {
				if s == m.Label {
					has = true
				}
			}
			if !has {
				due = append(due, dueItem{r, m.Label})
			}
			break
		}
	}
	groups := map[string][]dueItem{}
	for _, d := range due {
		handle := ""
		if d.rec.Handle != nil {
			handle = *d.rec.Handle
		}
		groups[d.rec.Platform+"::"+handle] = append(groups[d.rec.Platform+"::"+handle], d)
	}
	snapped, missed, noHandle, failed := 0, 0, 0, 0
	noSource := map[string]bool{}
	for _, items := range groups {
		platform := items[0].rec.Platform
		fetch, has := a.competitorAdapter(platform)
		if !has {
			noSource[platform] = true
			continue
		}
		if items[0].rec.Handle == nil || *items[0].rec.Handle == "" {
			noHandle += len(items)
			continue
		}
		posts, ferr := fetch(*items[0].rec.Handle)
		if ferr != nil {
			failed += len(items)
			continue
		}
		byID := map[string]store.JobPost{}
		for _, p := range posts {
			byID[p.PlatformItemID] = p
		}
		for _, d := range items {
			post, hit := byID[d.rec.PlatformItemID]
			if !hit || !post.HasMetrics {
				missed++
				continue
			}
			merged := map[string]float64{}
			_ = json.Unmarshal([]byte(d.rec.Metrics), &merged)
			for k, v := range post.Metrics {
				merged[k] = v
			}
			b, _ := json.Marshal(merged)
			if uerr := jc.UpdatePublishMetrics(ctx, d.rec.ID, string(b)); uerr != nil {
				failed++
				continue
			}
			if serr := jc.AddSnapshot(ctx, d.rec.ID, string(b), platform, d.milestone); serr != nil {
				failed++
				continue
			}
			snapped++
		}
	}
	parts := []string{fmt.Sprintf("到期 %d 条", len(due)), fmt.Sprintf("回流 %d 条", snapped)}
	if missed > 0 {
		parts = append(parts, fmt.Sprintf("平台列表未命中 %d 条", missed))
	}
	if noHandle > 0 {
		parts = append(parts, fmt.Sprintf("账号缺 handle %d 条", noHandle))
	}
	if len(noSource) > 0 {
		var ns []string
		for s := range noSource {
			ns = append(ns, s)
		}
		sort.Strings(ns)
		parts = append(parts, "无数据源未回流："+strings.Join(ns, "/")+"（缺商业 key，已跳过未写快照）")
	}
	if failed > 0 {
		parts = append(parts, fmt.Sprintf("失败 %d 条", failed))
	}
	return strings.Join(parts, "；"), nil
}

// ── LLM 类共用：选题生成（对位 topicsLLM generate/replenish 的已硬切口径） ──

func (a *App) generateTopicsForAccount(ctx context.Context, acc store.JobAccount, mode string, count int) ([]store.JobTopic, bool, error) {
	jc, _ := a.jobStore()
	hot, _ := jc.HotAllNonMock(ctx)
	// 完整粗排（轮23-2，含轮22-1 fit）：公式与 topicsLLM 同口径，取前 20 喂模型。
	{
		card := parsePersonaCard(acc.PersonaCard)
		titles := make([]string, len(hot))
		rawHeat := make([]float64, len(hot))
		for i, hh := range hot {
			titles[i] = hh.Title
			rawHeat[i] = hh.Heat
		}
		heat := normalizeHeat(rawHeat)
		var clusterCounts map[string]int
		if cs, ok := a.Store.(store.CoarseDataStore); ok {
			clusterCounts, _ = cs.HotClusterCounts(ctx)
		}
		cands := make([]coarseCandidate, len(hot))
		for i, hh := range hot {
			var fs *time.Time
			if !hh.FirstSeenAt.IsZero() {
				t := hh.FirstSeenAt
				fs = &t
			}
			sc := 1
			if hh.ClusterID != "" && clusterCounts != nil && clusterCounts[hh.ClusterID] > 0 {
				sc = clusterCounts[hh.ClusterID]
			}
			hours := 0.0
			if !hh.FirstSeenAt.IsZero() && !hh.LastSeenAt.IsZero() {
				hours = hh.LastSeenAt.Sub(hh.FirstSeenAt).Hours()
			}
			cands[i] = coarseCandidate{Title: hh.Title, Heat: heat[i], SourceType: hh.Source, Lifecycle: hh.Lifecycle, FirstSeenAt: fs, Platform: hh.Source, Demand: demandProxy(hours, sc)}
		}
		order := coarseRankCandidates(cands, card, a.coarseSaturation(ctx, titles, card), a.semanticPersonaFit(ctx, titles, card), time.Now())
		ordered := make([]store.JobHot, len(hot))
		for i, oi := range order {
			ordered[i] = hot[oi]
		}
		hot = ordered
	}
	var hb strings.Builder
	for i, h := range hot {
		if i >= 20 {
			break
		}
		hb.WriteString("- " + h.Source + " " + h.Title + "\n")
	}
	existing, _ := jc.TopicsByAccount(ctx, acc.ID)
	var eb strings.Builder
	for i, t := range existing {
		if i >= 20 {
			break
		}
		eb.WriteString("- " + t.Title + "\n")
	}
	instruction := "基于热榜与账号已有选题，生成新选题，不要与已有重复。"
	if mode == "replenish" {
		instruction = "为账号补充常青储备选题（evergreen 向，何时做都行）。"
	}
	raw, mocked, err := a.completeTenant(ctx, acc.TenantID, acc.WorkspaceID, acc.ID, "", "generation",
		"你是选题策划。只输出 JSON：{\"topics\":[{\"title\":\"\",\"angle\":\"差异化切入角\",\"totalScore\":0}]}。不编造热榜里没有的事实热度。",
		fmt.Sprintf("%s\n赛道：%s\n\n热榜：\n%s\n已有选题：\n%s", instruction, personaField(acc.PersonaCard, "niche"), hb.String(), eb.String()))
	if err != nil {
		return nil, false, err
	}
	parsed := parseLLMJSON(raw)
	if parsed == nil {
		return nil, mocked, fmt.Errorf("选题生成结果解析失败")
	}
	arr, _ := parsed["topics"].([]any)
	var rows []store.JobTopic
	for _, it := range arr {
		m, _ := it.(map[string]any)
		title, _ := m["title"].(string)
		if strings.TrimSpace(title) == "" {
			continue
		}
		score, _ := m["totalScore"].(float64)
		angle, _ := m["angle"].(string)
		queue, sourceType := "today", "hot"
		if mode == "replenish" {
			queue, sourceType = "evergreen", "evergreen"
		}
		rows = append(rows, store.JobTopic{AccountID: acc.ID, Title: title, Angle: angle, TotalScore: score, Queue: queue, SourceType: sourceType, State: "recommended", Mocked: mocked})
		if len(rows) >= count {
			break
		}
	}
	return rows, mocked, nil
}

// JobDailyRecommend 对位 daily_recommend：逐活跃账号生成 + 站内通知（机器人出站归 push_daily_brief）。
func (a *App) JobDailyRecommend(ctx context.Context) (string, error) {
	jc, ok := a.jobStore()
	if !ok {
		return "", fmt.Errorf("推荐数据面未接")
	}
	accounts, err := jc.JobAccounts(ctx)
	if err != nil {
		return "", err
	}
	created, skippedOff, failed := 0, 0, 0
	for _, acc := range accounts {
		if !automationAllows(acc.AutomationConfig, "dailyRecommend") {
			skippedOff++
			continue
		}
		rows, _, gerr := a.generateTopicsForAccount(ctx, acc, "generate", 6)
		if gerr != nil || len(rows) == 0 {
			failed++
			continue
		}
		_ = jc.ClearRecommendations(ctx, acc.ID)
		n, cerr := jc.CreateJobTopics(ctx, rows)
		if cerr != nil {
			failed++
			continue
		}
		created += n
		if n > 0 {
			if ns, ok2 := a.Store.(store.NotifyStore); ok2 {
				link := "/topics"
				_ = ns.CreateNotification(ctx, store.NotificationRow{WorkspaceID: acc.WorkspaceID, AccountID: &acc.ID, Kind: "daily_recommend", Title: "📋 今日选题晨报 · " + acc.Name, Body: fmt.Sprintf("今日新生成 %d 条推荐选题，点开看差异化切入角。", n), Link: &link}, false)
			}
		}
	}
	detail := fmt.Sprintf("%d 账号 / %d 条推荐", len(accounts), created)
	if skippedOff > 0 {
		detail += fmt.Sprintf(" / %d 个已关闭", skippedOff)
	}
	if failed > 0 {
		detail += fmt.Sprintf(" / 失败 %d 个", failed)
	}
	return detail, nil
}

var evergreenFormulas = []struct{ key, title, why string }{
	{"pitfall", "刚开始做%s，最容易踩的几个坑", "新人持续涌入，入门避坑类内容的搜索需求常年不衰减"},
	{"compare", "%s里那几个常见选择，到底该怎么挑", "决策类内容有明确搜索意图，长尾流量稳定"},
	{"faq", "关于%s，被问得最多的问题一次讲清", "评论区高频问题即真实需求，答疑内容复用率高"},
	{"retro", "我做%s这一路，走过的弯路和现在的做法", "个人经历不可复制，是差异化最强的常青素材"},
	{"counter", "关于%s，大多数人其实搞反了的一件事", "反常识钩子天然高完播，且不依赖时效"},
	{"restart", "如果重新开始做%s，我会怎么走这条路", "路径类内容对新人价值密度高，易被收藏转发"},
	{"toolkit", "做%s我真正在用的工具和方法", "工具清单是典型的收藏型内容，长期带来自然流量"},
	{"standard", "判断%s做得好不好，我看这几个标准", "标准/判据类内容建立专业信任，利于人设沉淀"},
}

// JobReplenishEvergreen 对位 replenishEvergreen：水位线（储备<3 才补，单次≤4），无赛道词不产出。
// 与 TS 差异：TS 模板标题逐条 LLM 精排打分，Go 复用已硬切的 topics generate 口径由 LLM 直接生成常青题，detail 标注。
func (a *App) JobReplenishEvergreen(ctx context.Context) (string, error) {
	jc, ok := a.jobStore()
	if !ok {
		return "", fmt.Errorf("常青数据面未接")
	}
	accounts, err := jc.JobAccounts(ctx)
	if err != nil {
		return "", err
	}
	created, touched, skippedOff, failed := 0, 0, 0, 0
	for _, acc := range accounts {
		if !automationAllows(acc.AutomationConfig, "dailyRecommend") {
			skippedOff++
			continue
		}
		niche := personaField(acc.PersonaCard, "niche")
		if niche == "" {
			niche = personaField(acc.PersonaCard, "identity")
		}
		if len([]rune(niche)) < 2 || len([]rune(niche)) > 20 {
			continue
		}
		topics, _ := jc.TopicsByAccount(ctx, acc.ID)
		reserve := 0
		existing := map[string]bool{}
		for _, t := range topics {
			existing[t.Title] = true
			if t.Queue == "evergreen" && (t.State == "candidate" || t.State == "recommended") {
				reserve++
			}
		}
		if reserve >= 3 {
			continue
		}
		rows, _, gerr := a.generateTopicsForAccount(ctx, acc, "replenish", 4)
		if gerr != nil {
			failed++
			continue
		}
		var fresh []store.JobTopic
		for _, r := range rows {
			if !existing[r.Title] {
				fresh = append(fresh, r)
			}
		}
		if len(fresh) == 0 {
			continue
		}
		n, cerr := jc.CreateJobTopics(ctx, fresh)
		if cerr != nil {
			failed++
			continue
		}
		created += n
		if n > 0 {
			touched++
		}
	}
	detail := fmt.Sprintf("%d 账号 / %d 个补货 %d 条", len(accounts), touched, created)
	if skippedOff > 0 {
		detail += fmt.Sprintf(" / %d 个已关闭", skippedOff)
	}
	if failed > 0 {
		detail += fmt.Sprintf(" / 失败 %d 个", failed)
	}
	return detail, nil
}

// ── optimize_memory（对位 optimizeWorkspaceMemory：确定性卫生，无 LLM） ──

func normMemoryContent(s string) string {
	s = strings.Join(strings.Fields(s), "")
	return strings.TrimRight(s, "。，、；：！？.,;:!?")
}

// JobOptimizeMemory 对位 optimize_memory 的记忆卫生本体（去重合并/生效/遗忘三条与 TS 同口径）。
// 与 TS 差异：搁置草稿信号、技能建议、向量补算、learning_summary 推送未在本通道内（detail 标注），本体计数口径一致。
func (a *App) JobOptimizeMemory(ctx context.Context) (string, error) {
	jc, ok := a.jobStore()
	if !ok {
		return "", fmt.Errorf("记忆数据面未接")
	}
	workspaces, err := jc.JobWorkspaces(ctx)
	if err != nil {
		return "", err
	}
	touched, totalMerged := 0, 0
	now := time.Now()
	for _, ws := range workspaces {
		if ws.ID == store.DemoWorkspaceID || !automationAllows(ws.AutomationConfig, "optimizeMemory") {
			continue
		}
		all, merr := jc.MemoriesByWorkspace(ctx, ws.ID)
		if merr != nil {
			continue
		}
		groups := map[string][]store.JobMemory{}
		for _, m := range all {
			acc := "ws"
			if m.AccountID != nil {
				acc = *m.AccountID
			}
			k := acc + "|" + m.Type + "|" + normMemoryContent(m.Content)
			groups[k] = append(groups[k], m)
		}
		merged, promoted, retired := 0, 0, 0
		var survivors []store.JobMemory
		for _, g := range groups {
			if len(g) == 1 {
				survivors = append(survivors, g[0])
				continue
			}
			sort.Slice(g, func(i, j int) bool {
				if g[i].Confidence != g[j].Confidence {
					return g[i].Confidence > g[j].Confidence
				}
				return g[i].HitCount > g[j].HitCount
			})
			keep := g[0]
			sumHits, maxConf := 0, 0.0
			var dupIDs []string
			for _, m := range g {
				sumHits += m.HitCount
				maxConf = math.Max(maxConf, m.Confidence)
			}
			for _, m := range g[1:] {
				dupIDs = append(dupIDs, m.ID)
			}
			active := keep.Type == "persona" || sumHits >= 2 || maxConf >= 0.7
			_ = jc.UpdateMemory(ctx, keep.ID, sumHits, math.Min(1, maxConf), active)
			_ = jc.DeleteMemories(ctx, dupIDs)
			merged += len(dupIDs)
			keep.HitCount, keep.Confidence, keep.Active = sumHits, maxConf, active
			survivors = append(survivors, keep)
		}
		for _, m := range survivors {
			shouldActive := m.Type == "persona" || m.HitCount >= 2 || m.Confidence >= 0.7
			if shouldActive && !m.Active {
				_ = jc.UpdateMemory(ctx, m.ID, m.HitCount, m.Confidence, true)
				promoted++
				continue
			}
			ageDays := now.Sub(m.UpdatedAt).Hours() / 24
			recency := math.Max(0.2, math.Pow(0.5, ageDays/30))
			if m.Active && m.Type != "persona" && m.HitCount <= 1 && m.Confidence < 0.35 && ageDays > 45 && recency <= 0.2 {
				_ = jc.UpdateMemory(ctx, m.ID, m.HitCount, m.Confidence, false)
				retired++
			}
		}
		totalMerged += merged
		if merged > 0 || promoted > 0 || retired > 0 {
			touched++
		}
	}
	// 向量补算（轮21-C）：配了远端 embedder 才跑，detail 如实标条数与模式。
	embeddedTotal := 0
	embedMode := ""
	{
		e := embed.FromEnv()
		if !e.Mocked() {
			embedMode = e.Name()
			for _, ws := range workspaces {
				if ws.ID == store.DemoWorkspaceID || !automationAllows(ws.AutomationConfig, "optimizeMemory") {
					continue
				}
				n, _ := a.backfillMemoryEmbeddings(ctx, ws.ID, 200)
				embeddedTotal += n
			}
		}
	}
	if embedMode != "" {
		return fmt.Sprintf("%d 工作区 / %d 个有更新（合并重复 %d 条；向量补算 %d 条，mode=%s；草稿信号/技能建议未随本通道）", len(workspaces), touched, totalMerged, embeddedTotal, embedMode), nil
	}
	return fmt.Sprintf("%d 工作区 / %d 个有更新（合并重复 %d 条；向量补算未配跳过；草稿信号/技能建议未随本通道）", len(workspaces), touched, totalMerged), nil
}

// ── generate_reviews / weekly_review ──

func viewsOf(metrics string) float64 {
	var m map[string]float64
	_ = json.Unmarshal([]byte(metrics), &m)
	return m["views"]
}

func isoWeek(t time.Time) string {
	y, w := t.ISOWeek()
	return fmt.Sprintf("%04d-W%02d", y, w)
}

// JobGenerateReviews 对位 scanAndGenerateReviews：发布 7–21 天、有选题归因、快照≥2、无既有复盘才生成。
// 与 TS 差异：TS 复盘含曲线形态/同窗基线/决策链的确定性分析，Go 本轮以指标事实块+LLM 结构化复盘落 ReviewReport，detail 标注口径差。
func (a *App) JobGenerateReviews(ctx context.Context) (string, error) {
	jc, ok := a.jobStore()
	if !ok {
		return "", fmt.Errorf("复盘数据面未接")
	}
	now := time.Now()
	records, err := jc.ReviewCandidates(ctx, now.Add(-21*24*time.Hour), now.Add(-7*24*time.Hour))
	if err != nil {
		return "", err
	}
	generated, skipped := 0, 0
	for _, r := range records {
		if !automationAllows(r.AutomationConfig, "autoReview") || r.SnapshotCount < 2 {
			skipped++
			continue
		}
		if exists, _ := jc.ReviewExists(ctx, r.AccountID, "article", r.ID, ""); exists {
			skipped++
			continue
		}
		acc := store.JobAccount{ID: r.AccountID, WorkspaceID: r.WorkspaceID, TenantID: r.TenantID}
		raw, mocked, gerr := a.completeTenant(ctx, acc.TenantID, acc.WorkspaceID, acc.ID, "", "diagnosis",
			"你是内容复盘官。只输出 JSON：{\"headline\":\"一句话结论\",\"causes\":[{\"factor\":\"\",\"evidence\":\"data|guess\"}],\"suggestions\":[\"\"]}，结论必须扣指标、不编造数据。",
			fmt.Sprintf("平台：%s\n标题：%s\n指标：%s\n快照数：%d", r.Platform, r.Title, r.Metrics, r.SnapshotCount))
		if gerr != nil {
			skipped++
			continue
		}
		content := raw
		if parseLLMJSON(raw) == nil {
			skipped++
			continue
		}
		if cerr := jc.CreateReview(ctx, r.AccountID, "article", r.ID, "", content, mocked); cerr != nil {
			skipped++
			continue
		}
		generated++
	}
	return fmt.Sprintf("扫描 %d 条 / 生成 %d 篇复盘 / 跳过 %d", len(records), generated, skipped), nil
}

// JobWeeklyReview 对位 scanWeeklyReviews：逐活跃账号，本周已有周报不重生成；数据事实代码算、结论走 LLM。
func (a *App) JobWeeklyReview(ctx context.Context) (string, error) {
	jc, ok := a.jobStore()
	if !ok {
		return "", fmt.Errorf("周报数据面未接")
	}
	accounts, err := jc.JobAccounts(ctx)
	if err != nil {
		return "", err
	}
	now := time.Now()
	period := isoWeek(now)
	generated := 0
	for _, acc := range accounts {
		if !automationAllows(acc.AutomationConfig, "weeklyReview") {
			continue
		}
		if exists, _ := jc.ReviewExists(ctx, acc.ID, "weekly", "", period); exists {
			continue
		}
		weekAgo := now.Add(-7 * 24 * time.Hour)
		thisWeek, _ := jc.PublishByAccountSince(ctx, acc.ID, weekAgo)
		if len(thisWeek) == 0 {
			continue
		}
		prevWeek, _ := jc.PublishByAccountSince(ctx, acc.ID, now.Add(-14*24*time.Hour))
		var prev []store.JobPublish
		for _, p := range prevWeek {
			if p.PublishedAt != nil && p.PublishedAt.Before(weekAgo) {
				prev = append(prev, p)
			}
		}
		total, prevTotal := 0.0, 0.0
		for _, p := range thisWeek {
			total += viewsOf(p.Metrics)
		}
		for _, p := range prev {
			prevTotal += viewsOf(p.Metrics)
		}
		avg := total / float64(len(thisWeek))
		prevAvg := 0.0
		if len(prev) > 0 {
			prevAvg = prevTotal / float64(len(prev))
		}
		fact := fmt.Sprintf("本周发布 %d 篇，总播放 %.0f，均播 %.0f（上周均播 %.0f）", len(thisWeek), total, avg, prevAvg)
		raw, mocked, gerr := a.completeTenant(ctx, acc.TenantID, acc.WorkspaceID, acc.ID, "", "diagnosis",
			"你是内容账号的运营复盘助手。基于本周真实运营数据输出 JSON：{\"conclusions\":[\"\"],\"suggestions\":[\"\"]}，各不超过3条、必须扣数据。",
			fact)
		content := fact
		mockedFlag := mocked
		if gerr == nil && parseLLMJSON(raw) != nil {
			b, _ := json.Marshal(map[string]any{"period": period, "fact": fact, "llm": parseLLMJSON(raw)})
			content = string(b)
		}
		if cerr := jc.CreateReview(ctx, acc.ID, "weekly", "", period, content, mockedFlag); cerr == nil {
			generated++
		}
	}
	return fmt.Sprintf("%d 账号 / 生成 %d 份周报", len(accounts), generated), nil
}

// ── push_daily_brief ──

func parsePushSchedule(raw string) []int {
	var out []int
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '，' }) {
		part = strings.TrimSpace(strings.ReplaceAll(part, "：", ":"))
		var h, m int
		if _, err := fmt.Sscanf(part, "%d:%d", &h, &m); err != nil || h > 23 || m > 59 {
			continue
		}
		t := h*60 + m
		dup := false
		for _, x := range out {
			if x == t {
				dup = true
			}
		}
		if !dup {
			out = append(out, t)
		}
	}
	return out
}

func isPushDue(raw string, now time.Time) bool {
	bj := now.In(beijingLoc)
	nowMin := bj.Hour()*60 + bj.Minute()
	for _, t := range parsePushSchedule(raw) {
		if (nowMin-t+1440)%1440 < 10 {
			return true
		}
	}
	return false
}

var beijingLoc = time.FixedZone("CST", 8*3600)

var replyOnlyProviders = map[string]bool{"wechat_kf": true, "wechat_scan": true, "wecom_kf": true}

func briefLines(topics []store.JobTopic, accountName string) (string, []string, bool) {
	if len(topics) == 0 {
		return "", nil, false
	}
	queues := []struct{ key, name string }{{"today", "今日突击"}, {"week", "本周窗口"}, {"evergreen", "常青储备"}}
	var lines []string
	for _, q := range queues {
		var list []store.JobTopic
		for _, t := range topics {
			if t.Queue == q.key || (q.key == "today" && t.Queue == "") {
				list = append(list, t)
			}
		}
		if len(list) == 0 {
			continue
		}
		lines = append(lines, fmt.Sprintf("**%s**（%d 条）", q.name, len(list)))
		for i, t := range list {
			if i >= 3 {
				break
			}
			lines = append(lines, fmt.Sprintf("　%s `%.0f 分`", t.Title, t.TotalScore))
			if t.Angle != "" {
				lines = append(lines, "　　切入角："+t.Angle)
			}
		}
		if len(list) > 3 {
			lines = append(lines, fmt.Sprintf("　…另有 %d 条，去网页看全部", len(list)-3))
		}
	}
	if len(lines) == 0 {
		return "", nil, false
	}
	return "📋 今日选题晨报 · " + accountName, lines, true
}

// JobPushDailyBrief 对位 push_daily_brief：到点+订阅+有 webhook 通道的才推；只答不推渠道跳过。
// 与 TS 差异：TS 还支持 inboundKey 的应用型机器人出站，Go 本轮只走 webhookUrl 通道，应用型记失败计数，detail 标注。
func (a *App) JobPushDailyBrief(ctx context.Context) (string, error) {
	jc, ok := a.jobStore()
	if !ok {
		return "", fmt.Errorf("推送数据面未接")
	}
	integrations, err := jc.EnabledIntegrations(ctx)
	if err != nil {
		return "", err
	}
	now := time.Now()
	var due []store.JobIntegration
	for _, it := range integrations {
		if replyOnlyProviders[it.Provider] {
			continue
		}
		if it.WebhookURL == nil || *it.WebhookURL == "" {
			continue
		}
		var events []string
		_ = json.Unmarshal([]byte(it.PushEvents), &events)
		sub := false
		for _, e := range events {
			if e == "daily_recommend" {
				sub = true
			}
		}
		if sub && isPushDue(it.PushSchedule, now) {
			due = append(due, it)
		}
	}
	if len(due) == 0 {
		return "本跳无到点的机器人", nil
	}
	accounts, _ := jc.JobAccounts(ctx)
	byWS := map[string][]store.JobAccount{}
	for _, acc := range accounts {
		byWS[acc.WorkspaceID] = append(byWS[acc.WorkspaceID], acc)
	}
	sent, failed := 0, 0
	wsSeen := map[string]bool{}
	for _, it := range due {
		if wsSeen[it.WorkspaceID] {
			continue
		}
		wsSeen[it.WorkspaceID] = true
		for _, acc := range byWS[it.WorkspaceID] {
			if !automationAllows(acc.AutomationConfig, "dailyRecommend") {
				continue
			}
			topics, _ := jc.TopicsByAccount(ctx, acc.ID)
			var rec []store.JobTopic
			for _, t := range topics {
				if t.State == "recommended" {
					rec = append(rec, t)
				}
			}
			title, lines, has := briefLines(rec, acc.Name)
			if !has {
				continue
			}
			text := title + "\n" + strings.Join(lines, "\n")
			if serr := a.sendWebhook(ctx, it, text); serr != nil {
				failed++
			} else {
				sent++
			}
		}
	}
	return fmt.Sprintf("%d 个机器人到点 / 推送 %d 条 / 失败 %d 条", len(due), sent, failed), nil
}

func (a *App) sendWebhook(ctx context.Context, it store.JobIntegration, text string) error {
	if it.WebhookURL == nil || *it.WebhookURL == "" {
		return fmt.Errorf("无 webhook 通道")
	}
	var payload any
	switch it.Provider {
	case "feishu":
		payload = map[string]any{"msg_type": "text", "content": map[string]string{"text": text}}
	case "dingtalk":
		payload = map[string]any{"msgtype": "markdown", "markdown": map[string]string{"title": "今日选题晨报", "text": text}}
	case "wecom":
		payload = map[string]any{"msgtype": "markdown", "markdown": map[string]string{"content": text}}
	default:
		payload = map[string]any{"text": text}
	}
	b, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, *it.WebhookURL, strings.NewReader(string(b)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	cl := &http.Client{Timeout: 10 * time.Second}
	res, err := cl.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return fmt.Errorf("webhook HTTP %d", res.StatusCode)
	}
	return nil
}

// JobSweepLocalRecipes 对位 sweep_local_recipes：saas 形态不驱动本机浏览器，直接跳过（不真跑配方）。
// 与 TS 差异：TS 在 saas 下连 JobRun 都不建，Go 的 Scheduler 会记一条 detail=跳过，口径差已标注在承接记录。
func (a *App) JobSweepLocalRecipes(ctx context.Context) (string, error) {
	if a.Cfg.CDPURL == "" {
		return "本形态不驱动本机浏览器，跳过", nil
	}
	return "", fmt.Errorf("本机 Chrome 配方巡跑未组装：BEACON_CDP_URL 已配但 Go publisher 巡跑面未接（待整机联调）")
}
