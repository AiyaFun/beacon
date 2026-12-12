package api

// 公开动态页 Go SSR：/hotlists、/topics-today（轮4）。
// 两页在 TS 侧是 force-dynamic（每次请求查库），静态 Astro 会过期，故由 Go 按请求
// 实时查 HotItem/TopicCluster 渲染，保住新鲜度与 ItemList JSON-LD（GEO 面）。
// 口径逐条对位 app/(public)/hotlists、topics-today：每源前 60 条、徽标用真实总数、
// isMock 不进 JSON-LD、聚类只出非敏感、常青 8 公式、日历节点只出已进 leadDays 窗口者。
// 已知差异（文档已记）：英文分支未随迁（TS 走 i18n dict，本页中文）；登录用户的
// 「账号×热点结合分析 / 重新采集」是在线 LLM 动作，本页登录态显示入口提示卡、
// 动作仍走 Next 应用内（/topics 等页的对应能力），不冒充已承接。

import (
	"encoding/json"
	"fmt"
	"html"
	"math"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

var hotSourceMeta = []struct {
	Key, Name string
	Beta      bool
}{
	{"douyin", "抖音热榜", false},
	{"weibo", "微博热搜", false},
	{"bilibili", "B站热门", false},
	{"zhihu", "知乎热榜", false},
	{"baidu", "百度热搜", false},
	{"toutiao", "头条热榜", false},
	{"youtube", "YouTube 热门", true},
}

func sourceBrandName(key string) string {
	for _, s := range hotSourceMeta {
		if s.Key == key {
			n := s.Name
			for _, suf := range []string{"热榜", "热搜", "热门"} {
				n = strings.TrimSuffix(n, suf)
			}
			return n
		}
	}
	return key
}

func relTime(t time.Time, now time.Time) string {
	h := int(now.Sub(t).Hours())
	if h < 1 {
		return "刚刚"
	}
	if h < 24 {
		return fmt.Sprintf("%d小时前", h)
	}
	return fmt.Sprintf("%d天前", h/24)
}

func fmtNum(v float64) string {
	switch {
	case v >= 100000000:
		return fmt.Sprintf("%.1f亿", v/100000000)
	case v >= 10000:
		return fmt.Sprintf("%.1fw", v/10000)
	case v >= 1000:
		return fmt.Sprintf("%.1fk", v/1000)
	default:
		if v == math.Trunc(v) {
			return fmt.Sprintf("%d", int64(v))
		}
		return fmt.Sprintf("%v", v)
	}
}

var lifeLabels = map[string][2]string{
	"rising":  {"badge-green", "上升"},
	"peak":    {"badge-red", "峰值"},
	"decay":   {"badge-amber", "降温"},
	"cooling": {"badge-amber", "降温"},
	"faded":   {"badge-gray", "已退"},
}

func lifeBadge(stage string) string {
	l, ok := lifeLabels[stage]
	if !ok {
		return ""
	}
	return fmt.Sprintf(`<span class="badge %s">%s</span>`, l[0], l[1])
}

func (a *App) optionalSession(r *http.Request) *store.Session {
	ss, ok := a.Store.(store.SessionStore)
	if !ok {
		return nil
	}
	tok, _ := r.Cookie("beacon_session")
	if tok == nil || tok.Value == "" {
		return nil
	}
	pref, _ := r.Cookie("beacon_account")
	prefID := ""
	if pref != nil {
		prefID = pref.Value
	}
	s, err := ss.ResolveSession(r.Context(), tok.Value, prefID)
	if err != nil {
		return nil
	}
	return s
}

const publicCSS = `:root{--bg:#f6f7f9;--surface:#fff;--surface-2:#f0f2f5;--border:#e5e7eb;--border-strong:#d1d5db;--text:#1a1d21;--text-2:#5b6370;--brand:#e8552d;--brand-soft:#fdece6;--green:#16a34a;--amber:#ca8a04;--red:#dc2626;--radius:12px;--radius-sm:8px;--font:-apple-system,BlinkMacSystemFont,'Segoe UI','PingFang SC','Hiragino Sans GB','Microsoft YaHei',sans-serif}*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--text);font-family:var(--font);line-height:1.7}a{color:var(--brand)}main{max-width:1080px;margin:0 auto;padding:24px 20px 64px}header.site{border-bottom:1px solid var(--border);background:var(--surface)}header.site nav{max-width:1080px;margin:0 auto;padding:14px 20px;display:flex;gap:18px;flex-wrap:wrap;align-items:center}.card{background:var(--surface);border:1px solid var(--border);border-radius:var(--radius);padding:20px;margin-bottom:16px}.small{font-size:.85rem}.muted{color:var(--text-2)}.badge{display:inline-block;padding:1px 7px;border-radius:10px;font-size:11px;background:var(--surface-2);color:var(--text-2)}.badge-brand{background:var(--brand-soft);color:var(--brand)}.badge-green{background:#e7f6ec;color:var(--green)}.badge-red{background:#fdecec;color:var(--red)}.badge-amber{background:#fbf4e0;color:var(--amber)}.badge-gray{background:var(--surface-2);color:var(--text-2)}.btn{display:inline-block;background:var(--brand);color:#fff;padding:8px 16px;border-radius:var(--radius-sm);text-decoration:none;border:0;cursor:pointer;font:inherit}.btn-sm{padding:6px 12px;font-size:.85rem}.grid{display:grid;gap:16px}.grid-2{grid-template-columns:repeat(auto-fit,minmax(300px,1fr))}.grid-3{grid-template-columns:repeat(auto-fit,minmax(240px,1fr))}.row{display:flex;gap:8px;align-items:center;flex-wrap:wrap}.row-between{display:flex;justify-content:space-between;gap:10px}.platform-tabs{display:flex;gap:6px;flex-wrap:wrap;margin-bottom:12px}.platform-tab-btn{padding:6px 12px;border-radius:16px;border:1px solid var(--border);background:var(--surface);cursor:pointer;font:inherit}.platform-tab-btn.active{background:var(--brand);color:#fff;border-color:var(--brand)}.platform-tab-count{opacity:.75;font-size:11px;margin-left:4px}.platform-list{display:grid;grid-template-columns:repeat(auto-fit,minmax(320px,1fr));gap:2px 24px}.platform-row{display:flex;gap:10px;align-items:flex-start;padding:7px 0;border-top:1px solid var(--surface-2)}.platform-row-rank{font-weight:700;color:var(--text-2);min-width:24px}.platform-row-rank.top-rank{color:var(--brand)}.platform-row-main{flex:1}.platform-row-title{color:var(--text);text-decoration:none}.platform-row-heat{color:var(--amber);font-size:.85rem;white-space:nowrap}.rank-num{display:inline-flex;width:22px;height:22px;border-radius:50%;background:var(--surface-2);align-items:center;justify-content:center;font-weight:700;font-size:12px}.rank-num.top{background:var(--brand-soft);color:var(--brand)}.input{padding:8px 10px;border:1px solid var(--border-strong);border-radius:var(--radius-sm);font:inherit}.stack{display:flex;flex-direction:column}h1{font-size:1.4rem}h2{font-size:1.05rem}`

func publicHead(title, desc, path string, jsonLds []map[string]any) string {
	var b strings.Builder
	b.WriteString("<!doctype html><html lang=\"zh-CN\"><head><meta charset=\"utf-8\"/><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"/>")
	fmt.Fprintf(&b, "<title>%s | 烽火台 · 跨平台内容作战室</title>", html.EscapeString(title))
	fmt.Fprintf(&b, "<meta name=\"description\" content=\"%s\"/>", html.EscapeString(desc))
	fmt.Fprintf(&b, "<link rel=\"canonical\" href=\"https://beacon.iyunci.cn%s\"/>", path)
	b.WriteString("<style>" + publicCSS + "</style>")
	for _, ld := range jsonLds {
		if ld == nil {
			continue
		}
		raw, _ := json.Marshal(ld)
		b.WriteString(`<script type="application/ld+json">` + string(raw) + `</script>`)
	}
	b.WriteString(`</head><body><header class="site"><nav><a href="/"><strong>烽火台 Beacon</strong></a><a href="/overview">产品总览</a><a href="/pricing">价格</a><a href="/hotlists">热榜</a><a href="/topics-today">今日选题</a><a href="/desktop">桌面端</a><a href="/extension">插件</a><a href="/legal/privacy">隐私</a><a href="/login">登录</a></nav></header><main>`)
	return b.String()
}

func itemListLd(path, name, desc string, entries []map[string]any) map[string]any {
	var rows []map[string]any
	for _, e := range entries {
		n, _ := e["name"].(string)
		n = strings.Join(strings.Fields(n), " ")
		if n == "" {
			continue
		}
		e["name"] = n
		rows = append(rows, e)
		if len(rows) >= 30 {
			break
		}
	}
	if len(rows) == 0 {
		return nil
	}
	items := make([]map[string]any, 0, len(rows))
	for i, e := range rows {
		it := map[string]any{"@type": "ListItem", "position": i + 1, "name": e["name"]}
		if u, ok := e["url"].(string); ok && u != "" {
			it["url"] = u
		}
		if d, ok := e["description"].(string); ok && d != "" {
			it["description"] = d
		}
		items = append(items, it)
	}
	return map[string]any{
		"@context": "https://schema.org", "@type": "ItemList",
		"@id":  "https://beacon.iyunci.cn" + path + "#itemlist",
		"name": name, "description": desc, "url": "https://beacon.iyunci.cn" + path,
		"itemListElement": items,
	}
}

func breadcrumbLd(path, name string) map[string]any {
	return map[string]any{
		"@context": "https://schema.org", "@type": "BreadcrumbList",
		"itemListElement": []map[string]any{
			{"@type": "ListItem", "position": 1, "name": "烽火台", "item": "https://beacon.iyunci.cn/"},
			{"@type": "ListItem", "position": 2, "name": name, "item": "https://beacon.iyunci.cn" + path},
		},
	}
}

// hotItemEntries 对位 TS hotItemEntries：每源只取最新一批、跨源轮转、≤30 条、isMock 不入。
func hotItemEntries(items []store.PublicHotItem) []map[string]any {
	latest := map[string]int64{}
	for _, it := range items {
		if it.IsMock {
			continue
		}
		if t := it.FetchedAt.Unix(); t > latest[it.Source] {
			latest[it.Source] = t
		}
	}
	bySrc := map[string][]store.PublicHotItem{}
	for _, it := range items {
		if it.IsMock || strings.TrimSpace(it.Title) == "" {
			continue
		}
		if it.FetchedAt.Unix() != latest[it.Source] {
			continue
		}
		bySrc[it.Source] = append(bySrc[it.Source], it)
	}
	srcs := make([]string, 0, len(bySrc))
	deepest := 0
	for s, l := range bySrc {
		srcs = append(srcs, s)
		sort.Slice(l, func(i, j int) bool { return l[i].Rank < l[j].Rank })
		if len(l) > deepest {
			deepest = len(l)
		}
	}
	sort.Strings(srcs)
	var out []map[string]any
	for i := 0; i < deepest && len(out) < 30; i++ {
		for _, s := range srcs {
			if i >= len(bySrc[s]) {
				continue
			}
			it := bySrc[s][i]
			e := map[string]any{"name": it.Title}
			if it.URL != "" && it.URL != "#" {
				e["url"] = it.URL
			}
			if it.Rank > 0 {
				e["description"] = fmt.Sprintf("%s热榜第 %d 位", sourceBrandName(it.Source), it.Rank)
			} else {
				e["description"] = sourceBrandName(it.Source) + "热榜"
			}
			out = append(out, e)
			if len(out) >= 30 {
				break
			}
		}
	}
	return out
}

func parseSourcesJSON(raw string) []string {
	var out []string
	_ = json.Unmarshal([]byte(raw), &out)
	if out == nil {
		return []string{}
	}
	return out
}

func (a *App) hotlistsPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	hs, ok := a.Store.(store.PublicHotStore)
	if !ok {
		http.Error(w, "internal error", 500)
		return
	}
	items, err := hs.PublicHotItems(r.Context())
	if err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	clusters, _ := hs.PublicTopClusters(r.Context(), 6)
	session := a.optionalSession(r)
	isGuest := session == nil
	now := time.Now()

	bySource := map[string][]store.PublicHotItem{}
	var lastFetch time.Time
	for _, it := range items {
		bySource[it.Source] = append(bySource[it.Source], it)
		if it.FetchedAt.After(lastFetch) {
			lastFetch = it.FetchedAt
		}
	}

	var names []string
	for _, s := range hotSourceMeta {
		names = append(names, sourceBrandName(s.Key))
	}
	ld := itemListLd("/hotlists", "全网热榜聚合 · 7 大平台实时热点",
		fmt.Sprintf("%s 共 7 个平台的实时热榜，每 30 分钟同步一次，自动聚类去重。", strings.Join(names, "、")),
		hotItemEntries(items))

	var b strings.Builder
	b.WriteString(publicHead("全网热榜聚合 · 7 大平台实时热点与爆款风向标",
		"烽火台全网热点聚合中心：汇聚抖音、微博、B站、知乎、百度、头条、YouTube等 7 大主流平台实时热榜，自动聚类与去重，免登录可看。",
		"/hotlists", []map[string]any{ld, breadcrumbLd("/hotlists", "全网热榜")}))

	b.WriteString(`<div class="row-between"><h1>看情报</h1><span class="small muted">新鲜度：`)
	if lastFetch.IsZero() {
		b.WriteString("未采集")
	} else {
		b.WriteString(html.EscapeString(relTime(lastFetch, now)))
	}
	b.WriteString(`</span></div><p class="small muted">7个平台的热榜一站看全 · 主源断了自动切备用 · 公开榜单每 30 分钟更新 · 部分榜单需另接数据源</p>`)

	// 结合分析卡：游客=登录引导（同 TS）；登录=动作缺口提示（如实，不冒充）。
	b.WriteString(`<div class="card"><b>⚡️ 账号 × 热点 结合分析</b> <span class="badge badge-brand">AI 差异化雷达</span><p class="small muted">将全网实时热点快速映射至账号人设，智能推导差异化切入角度与避坑指南</p>`)
	if isGuest {
		b.WriteString(`<p class="small"><b>用 AI 把实时热点结合到你的账号人设、给出差异化切入角与制作建议。</b></p><a class="btn btn-sm" href="/login">登录 / 注册后体验</a>`)
	} else {
		b.WriteString(`<p class="small muted">已登录。结合分析与重新采集已由 Go 承接（/app-spa/topics 内「热点结合分析」：分析→采纳落选题库；重新采集走同一页按钮）。本页仍是只读榜单。</p><a class="btn btn-sm" href="/app-spa/topics">去选题页做结合分析</a>`)
	}
	b.WriteString(`</div>`)

	if len(clusters) > 0 {
		b.WriteString(`<div class="card"><h2>跨源热点聚类</h2><p class="small muted">多平台同时升温 = 更强的选题信号</p><div class="grid grid-3">`)
		for _, c := range clusters {
			b.WriteString(`<div class="card" style="box-shadow:none;background:var(--surface-2)"><b class="small">` + html.EscapeString(c.Title) + `</b><div class="row" style="margin-top:8px">`)
			for _, s := range parseSourcesJSON(c.Sources) {
				b.WriteString(`<span class="badge">` + html.EscapeString(sourceBrandName(s)) + `</span>`)
			}
			b.WriteString(lifeBadge(c.Lifecycle))
			fmt.Fprintf(&b, `<span class="badge badge-brand">热度 %s</span>`, fmtNum(math.Round(c.Heat)))
			b.WriteString(`</div></div>`)
		}
		b.WriteString(`</div></div>`)
	}

	if len(items) == 0 {
		if isGuest {
			b.WriteString(`<div class="card">🔥 暂无热榜数据</div>`)
		} else {
			b.WriteString(`<div class="card">🔥 还没有热榜数据，稍后再来（采集每 30 分钟自动跑）。</div>`)
		}
	} else {
		// 平台页签：全部源服务端渲染，JS 切显隐（与 TS 页签同交互）。
		b.WriteString(`<div class="card"><div class="platform-tabs">`)
		firstWithData := ""
		for _, s := range hotSourceMeta {
			if len(bySource[s.Key]) > 0 && firstWithData == "" {
				firstWithData = s.Key
			}
		}
		if firstWithData == "" {
			firstWithData = hotSourceMeta[0].Key
		}
		for _, s := range hotSourceMeta {
			total := len(bySource[s.Key])
			active := ""
			if s.Key == firstWithData {
				active = " active"
			}
			fmt.Fprintf(&b, `<button type="button" class="platform-tab-btn%s" data-src="%s">%s`, active, s.Key, html.EscapeString(sourceBrandName(s.Key)))
			if total > 0 {
				fmt.Fprintf(&b, `<span class="platform-tab-count">%d</span>`, total)
			}
			b.WriteString(`</button>`)
		}
		b.WriteString(`</div>`)
		for _, s := range hotSourceMeta {
			list := bySource[s.Key]
			hide := ""
			if s.Key != firstWithData {
				hide = ` style="display:none"`
			}
			fmt.Fprintf(&b, `<div class="platform-pane" data-src="%s"%s>`, s.Key, hide)
			if s.Beta {
				b.WriteString(`<span class="badge">beta</span> `)
			}
			if len(list) == 0 {
				b.WriteString(`<p class="small muted">暂未接入</p>`)
			} else {
				capped := list
				if len(capped) > 60 {
					capped = capped[:60]
				}
				allMock := true
				for _, it := range capped {
					if !it.IsMock {
						allMock = false
					}
				}
				if allMock {
					b.WriteString(`<span class="badge">示例数据</span> `)
				}
				fmt.Fprintf(&b, `<span class="small muted">仅显示前 %d 条</span>`, min(10, len(capped)))
				b.WriteString(`<div class="platform-list">`)
				for i, it := range capped {
					h := ""
					if i >= 10 {
						h = ` style="display:none" data-more="1"`
					}
					rankCls := "platform-row-rank"
					if it.Rank <= 3 {
						rankCls += " top-rank"
					}
					fmt.Fprintf(&b, `<div class="platform-row"%s><span class="%s">%02d</span><div class="platform-row-main">`, h, rankCls, it.Rank)
					if it.URL != "" && it.URL != "#" {
						fmt.Fprintf(&b, `<a class="platform-row-title" href="%s" target="_blank" rel="noopener noreferrer" title="打开热点原文">%s ↗</a>`, html.EscapeString(it.URL), html.EscapeString(it.Title))
					} else {
						fmt.Fprintf(&b, `<span class="platform-row-title">%s</span>`, html.EscapeString(it.Title))
					}
					if it.IsMock && !allMock {
						b.WriteString(` <span class="badge">示例</span>`)
					}
					b.WriteString(`</div>`)
					b.WriteString(lifeBadge(it.Lifecycle))
					if it.Heat > 0 {
						fmt.Fprintf(&b, `<span class="platform-row-heat">%s</span>`, fmtNum(it.Heat))
					}
					b.WriteString(`</div>`)
				}
				b.WriteString(`</div>`)
				if len(capped) > 10 {
					fmt.Fprintf(&b, `<button type="button" class="btn btn-sm" data-more-btn="%s">展开全部 (%d)</button> <span class="small muted">已显示前 %d 条 · 库里共 %d 条</span>`, s.Key, len(capped), len(capped), len(list))
				}
			}
			b.WriteString(`</div>`)
		}
		b.WriteString(`<script>
document.querySelectorAll('.platform-tab-btn').forEach(function(btn){btn.addEventListener('click',function(){document.querySelectorAll('.platform-tab-btn').forEach(function(x){x.classList.remove('active')});btn.classList.add('active');var src=btn.getAttribute('data-src');document.querySelectorAll('.platform-pane').forEach(function(p){p.style.display=p.getAttribute('data-src')===src?'':'none'});});});
document.querySelectorAll('[data-more-btn]').forEach(function(btn){btn.addEventListener('click',function(){var pane=btn.closest('.platform-pane');var rows=pane.querySelectorAll('[data-more]');var open=btn.getAttribute('data-open')==='1';rows.forEach(function(r){r.style.display=open?'none':''});btn.setAttribute('data-open',open?'0':'1');btn.textContent=open?'展开全部 ('+rows.length+')':'收起';});});
</script>`)
		b.WriteString(`</div>`)
	}

	b.WriteString(`</main></body></html>`)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=60")
	_, _ = w.Write([]byte(b.String()))
}

// ── topics-today 口径移植 ──

var presetNiches = []string{"职场成长", "家常菜", "母婴育儿", "健身减脂", "个人理财", "数码测评", "英语学习", "旅行攻略"}

var nicheCleanRe = regexp.MustCompile(`[^\p{Han}A-Za-z0-9·\- ]`)

// normalizeNiche 对位 TS：清洗后 2–20 字才认，否则回默认赛道。
func normalizeNiche(raw string) string {
	v := nicheCleanRe.ReplaceAllString(strings.TrimSpace(raw), "")
	r := []rune(v)
	if len(r) > 20 {
		v = string(r[:20])
	}
	if len([]rune(v)) >= 2 {
		return v
	}
	return presetNiches[0]
}

// evergreenBoard 对位 TS：赛道词 2–20 字才产出。
func evergreenBoard(niche string) [][2]string {
	n := strings.TrimSpace(niche)
	if len([]rune(n)) < 2 || len([]rune(n)) > 20 {
		return nil
	}
	out := make([][2]string, 0, len(evergreenFormulas))
	for _, f := range evergreenFormulas {
		out = append(out, [2]string{fmt.Sprintf(f.title, n), f.why})
	}
	return out
}

type upcomingNode struct {
	Node      calNode
	Date      time.Time
	DaysUntil int
}

func resolveNodeDate(n calNode, year int) (time.Time, bool) {
	switch n.Rule.Kind {
	case "fixed":
		return time.Date(year, time.Month(n.Rule.Month), n.Rule.Day, 0, 0, 0, 0, time.UTC), true
	case "table":
		hit, ok := lunarTable[n.Key][year]
		if !ok {
			return time.Time{}, false
		}
		return time.Date(year, time.Month(hit[0]), hit[1], 0, 0, 0, 0, time.UTC), true
	case "nth":
		first := time.Date(year, time.Month(n.Rule.Month), 1, 0, 0, 0, 0, time.UTC)
		shift := (n.Rule.Weekday - int(first.Weekday()) + 7) % 7
		return first.AddDate(0, 0, shift+(n.Rule.Nth-1)*7), true
	}
	return time.Time{}, false
}

// upcomingNodes 对位 TS：只出已进 min(30, leadDays) 窗口的节点，越近越前。
func upcomingNodes(now time.Time) []upcomingNode {
	y := now.Year()
	var out []upcomingNode
	for _, n := range calendarNodes {
		for _, yy := range []int{y, y + 1} {
			d, ok := resolveNodeDate(n, yy)
			if !ok {
				continue
			}
			days := int(d.Sub(time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)).Hours() / 24)
			win := 30
			if n.LeadDays < win {
				win = n.LeadDays
			}
			if days < 0 || days > win {
				continue
			}
			out = append(out, upcomingNode{Node: n, Date: d, DaysUntil: days})
			break
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DaysUntil != out[j].DaysUntil {
			return out[i].DaysUntil < out[j].DaysUntil
		}
		return out[i].Node.Importance > out[j].Node.Importance
	})
	return out
}

func (a *App) topicsTodayPage(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	hs, ok := a.Store.(store.PublicHotStore)
	if !ok {
		http.Error(w, "internal error", 500)
		return
	}
	clusters, _ := hs.PublicTopClusters(r.Context(), 8)
	session := a.optionalSession(r)
	niche := normalizeNiche(r.URL.Query().Get("niche"))
	nowBJ := time.Now().In(beijingLoc)
	day := nowBJ.Format("2006-01-02")
	evergreen := evergreenBoard(niche)
	nodes := upcomingNodes(time.Now().UTC()) // 对位 TS：new Date() 在 UTC 运行时下按 UTC 日期算 daysUntil
	if len(nodes) > 6 {
		nodes = nodes[:6]
	}
	life := map[string]string{"rising": "上升中", "peak": "峰值", "decay": "降温", "cooling": "降温", "faded": "已退"}

	var entries []map[string]any
	for _, c := range clusters {
		d := "跨平台扩散中的话题"
		if c.Lifecycle != "" {
			l := life[c.Lifecycle]
			if l == "" {
				l = c.Lifecycle
			}
			d += "（" + l + "）"
		}
		entries = append(entries, map[string]any{"name": c.Title, "description": d})
	}
	for _, e := range evergreen {
		entries = append(entries, map[string]any{"name": e[0], "description": "常青选题：" + e[1]})
	}
	for _, n := range nodes {
		entries = append(entries, map[string]any{"name": n.Node.Name, "description": fmt.Sprintf("流量节点，还有 %d 天", n.DaysUntil)})
	}
	ld := itemListLd("/topics-today", "今日选题榜 · "+day,
		"按赛道给出今天可做的选题：跨平台正在扩散的话题、不依赖热点的常青题、未来 30 天的流量节点，每条带「为什么是今天」。",
		entries)

	var b strings.Builder
	b.WriteString(publicHead("今日选题榜 · 跨平台扩散话题与常青流量节点推荐",
		"按垂直赛道智能推荐今日高潜选题：精选跨平台正在扩散的焦点话题、不依赖热点的爆款常青题以及未来 30 天流量爆发节点，每条自带「为什么是今天」深度研判理由，免登录可看。",
		"/topics-today", []map[string]any{ld, breadcrumbLd("/topics-today", "今日选题榜")}))

	fmt.Fprintf(&b, `<h1>今日选题榜 · %s</h1><p class="small muted">跨平台扩散中的话题 + 常青公式 + 三十天内的节点。免登录，只读。</p>`, day)

	b.WriteString(`<div class="card"><h2>正在跨平台扩散的话题</h2><p class="small muted">同一件事已在两个以上榜单同时出现——它到你的平台之前，还有一段窗口</p>`)
	if len(clusters) == 0 {
		b.WriteString(`<p>📡 今天的话题聚类还没跑过，稍后再来。</p>`)
	} else {
		b.WriteString(`<div class="grid grid-2">`)
		for i, c := range clusters {
			srcs := parseSourcesJSON(c.Sources)
			b.WriteString(`<div class="card" style="box-shadow:none;background:var(--surface-2)"><div class="row"><span class="rank-num`)
			if i < 3 {
				b.WriteString(" top")
			}
			fmt.Fprintf(&b, `">%d</span><div><b>%s</b>`, i+1, html.EscapeString(c.Title))
			if c.Summary != "" {
				fmt.Fprintf(&b, `<div class="small muted">%s</div>`, html.EscapeString(c.Summary))
			}
			b.WriteString(`<div class="row" style="margin-top:8px">`)
			for _, s := range srcs {
				b.WriteString(`<span class="badge">` + html.EscapeString(sourceBrandName(s)) + `</span>`)
			}
			b.WriteString(lifeBadge(c.Lifecycle))
			b.WriteString(`</div>`)
			l := life[c.Lifecycle]
			if l == "" {
				l = c.Lifecycle
			}
			fmt.Fprintf(&b, `<div class="small muted" style="margin-top:8px">为什么是今天：%d 个榜单同时在榜，处于「%s」阶段。</div>`, len(srcs), html.EscapeString(l))
			b.WriteString(`</div></div></div>`)
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(`</div>`)

	fmt.Fprintf(&b, `<div class="card"><h2>常青题 · %s</h2><p class="small muted">不依赖任何热点的选题。大部分日子是没有热点的，靠这些撑</p>`, html.EscapeString(niche))
	b.WriteString(`<form method="get" class="row"><input class="input" name="niche" value="` + html.EscapeString(niche) + `" maxlength="20" placeholder="换成你的赛道词" style="width:160px"/><button type="submit" class="btn btn-sm">换赛道</button></form><div class="row" style="margin:10px 0">`)
	for _, n := range presetNiches {
		cls := "badge"
		if n == niche {
			cls = "badge badge-brand"
		}
		fmt.Fprintf(&b, `<a class="%s" href="/topics-today?niche=%s">%s</a>`, cls, html.EscapeString(n), html.EscapeString(n))
	}
	b.WriteString(`</div>`)
	if len(evergreen) == 0 {
		b.WriteString(`<p class="small muted">赛道词需 2–20 个字。</p>`)
	} else {
		b.WriteString(`<div class="grid grid-2">`)
		for _, e := range evergreen {
			fmt.Fprintf(&b, `<div class="card" style="box-shadow:none;background:var(--surface-2)"><b>%s</b><div class="small muted">为什么常青：%s</div><span class="badge" style="margin-top:8px">常青题</span></div>`, html.EscapeString(e[0]), html.EscapeString(e[1]))
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(`</div>`)

	b.WriteString(`<div class="card"><h2>三十天内的流量节点</h2><p class="small muted">每年确定会来的节点，赢在提前量</p>`)
	if len(nodes) == 0 {
		b.WriteString(`<p class="small muted">未来 30 天没有已登记的节点。</p>`)
	} else {
		b.WriteString(`<div class="stack">`)
		for _, n := range nodes {
			fmt.Fprintf(&b, `<div class="row-between" style="padding:6px 0;border-top:1px solid var(--surface-2)"><span><b>%s</b> <span class="small muted">%s</span></span><span class="small muted" style="white-space:nowrap">还有 %d 天</span></div>`, html.EscapeString(n.Node.Name), html.EscapeString(n.Node.Why), n.DaysUntil)
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(`</div>`)

	ctaHref, ctaText := "/login", "免费开始 · 送 30 天标准版"
	if session != nil {
		ctaHref, ctaText = "/onboarding", "去跑开场向导"
	}
	fmt.Fprintf(&b, `<div class="card" style="text-align:center"><b>还有五条来源，要认识你才算得出</b><p class="small muted" style="max-width:620px;margin:8px auto;line-height:1.7">抢跑窗口、旧文翻新、跨平台补发、灵感箱、读者提问——都要看你的主战平台、你的旧作和你的读者。登录后十分钟的开场向导把它们点亮。</p><a class="btn btn-sm" href="%s">%s</a></div>`, ctaHref, ctaText)

	b.WriteString(`</main></body></html>`)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=60")
	_, _ = w.Write([]byte(b.String()))
}

func (a *App) publicHotJSON(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	hs, ok := a.Store.(store.PublicHotStore)
	if !ok {
		httpx.JSON(w, 200, map[string]any{"ok": true, "items": []any{}, "clusters": []any{}})
		return
	}
	rawItems, _ := hs.PublicHotItems(r.Context())
	rawClusters, _ := hs.PublicTopClusters(r.Context(), 12)
	items := make([]map[string]any, 0, len(rawItems))
	for _, it := range rawItems {
		items = append(items, map[string]any{
			"id":        it.ID,
			"source":    it.Source,
			"title":     it.Title,
			"url":       it.URL,
			"lifecycle": it.Lifecycle,
			"rank":      it.Rank,
			"heat":      it.Heat,
			"isMock":    it.IsMock,
			"fetchedAt": it.FetchedAt,
		})
	}
	clusters := make([]map[string]any, 0, len(rawClusters))
	for _, c := range rawClusters {
		clusters = append(clusters, map[string]any{
			"id":        c.ID,
			"title":     c.Title,
			"summary":   c.Summary,
			"sources":   c.Sources,
			"lifecycle": c.Lifecycle,
			"heat":      c.Heat,
		})
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "items": items, "clusters": clusters})
}

func (a *App) faviconGet(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	candidates := []string{
		"/var/www/beacon-web" + r.URL.Path,
		"../web/dist" + r.URL.Path,
		"../web/public" + r.URL.Path,
		"web/public" + r.URL.Path,
		"/var/www/beacon-web/icon.png",
		"../web/public/icon.png",
		"web/public/icon.png",
	}
	for _, path := range candidates {
		data, err := os.ReadFile(path)
		if err == nil && len(data) > 0 {
			if strings.HasSuffix(r.URL.Path, ".ico") {
				w.Header().Set("Content-Type", "image/x-icon")
			} else {
				w.Header().Set("Content-Type", "image/png")
			}
			w.Header().Set("Cache-Control", "public, max-age=86400")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
			return
		}
	}
	http.NotFound(w, r)
}


