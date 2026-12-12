package api

// library clipUrl 服务端直抓（轮17 A1）：对位 lib/clip/index.ts + extract.ts + platform.ts。
//
// 护栏（缺一条不做，逐条对 TS）：
//   ① 平台 canFetch 表先行拒绝（不等抓取超时再报错）；
//   ② 站点停采闸（SiteRemovalRequested，既有 extension 口径）在抓取之前；
//   ③ 抓取只走 internal/webfetch（SSRF 全套：scheme/内网/DNS 锁定/逐跳复验/10s/2MB）
//      + robots 遵守——「robots 口径与既有 recipe 一致」即同一 BeaconBot 判据；
//   ④ 抓取墙四规则如实回文案，绝不绕过反爬（不伪装 UA/不打码）；
//   ⑤ 正文 <120 字如实拒绝；摘要走租户 LLM 网关（Fn=generation），
//      无渠道/失败 → 正文照存、摘要留空、degraded=true（TS catch 口径），不编造；
//   ⑥ 落库只进自己工作区 source='clip'，同 URL 更新不堆重复；正文绝不进生成语料池
//      （落点与 TS 相同：InspirationItem.content 只供剪藏页/摘要，不被 exemplar 选取）。
// 真抓外部站点不在合成验证内：测试注入 clipFetchOverride 假页面；SSRF 判据在
// webfetch 包单测（假解析器）。本轮也不在部署后真抓任何外部站点。

import (
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
	"iyunci.cn/beacon/internal/webfetch"
)

const clipMaxStoreChars = 20000
const clipMaxLLMChars = 8000
const clipMinChars = 120

const siteStoppedReason = "这个站点的权利人已经要求停止采集，我们不再抓取它。（如果你就是站点权利人、想撤回这个申请，请到「数据移除申请」页说明。）"

// clipFetchOverride 合成测试注入（假页面，不碰网络）；nil 走真 SafeFetch。
var clipFetchOverride func(rawURL string) (*webfetch.FetchedPage, error)

// ── 平台可抓表（对位 platform.ts RULES，顺序即优先级）──

type linkPlatform struct {
	Key      *string
	Name     string
	CanFetch bool
	Hint     string
}

const pluginHint = "这个平台的正文服务器抓不到（登录态/JS 渲染/反爬）。用采集助手在浏览器里打开这条内容一键存入资讯库，或把正文直接粘给我。"

var linkPlatformRules = []struct {
	re string
	p  linkPlatform
}{
	{`(^|\.)mp\.weixin\.qq\.com`, linkPlatform{clipStrp("wechat"), "微信公众号", false, "微信对服务器直接访问返回验证页。把正文粘给我，或用采集助手在浏览器里存。"}},
	{`(^|\.)xiaohongshu\.com|xhslink\.com`, linkPlatform{clipStrp("xiaohongshu"), "小红书", false, pluginHint}},
	{`(^|\.)douyin\.com|iesdouyin\.com`, linkPlatform{clipStrp("douyin"), "抖音", false, pluginHint}},
	{`(^|\.)toutiao\.com|toutiaocdn\.com`, linkPlatform{nil, "头条号", false, pluginHint}},
	{`(^|\.)zhihu\.com`, linkPlatform{nil, "知乎", false, pluginHint}},
	{`(^|\.)(x|twitter)\.com`, linkPlatform{clipStrp("x"), "X", false, "X 未登录看不到正文。用采集助手在浏览器里存，或把正文粘给我。"}},
	{`(^|\.)(youtube\.com|youtu\.be)`, linkPlatform{clipStrp("youtube"), "YouTube", false, "视频页正文是简介与字幕，服务器直连拿不全。用采集助手在浏览器里存最稳。"}},
	{`(^|\.)bilibili\.com|b23\.tv`, linkPlatform{clipStrp("bilibili"), "B站", false, "视频页正文是简介，服务器直连拿不全。用采集助手在浏览器里存，或把简介/文稿粘给我。"}},
	{`(^|\.)tiktok\.com`, linkPlatform{clipStrp("tiktok"), "TikTok", false, "TikTok 正文是浏览器里渲染的，境内服务器也直连不到。用采集助手在浏览器里存，或把文案粘给我。"}},
	{`(^|\.)weibo\.(com|cn)`, linkPlatform{nil, "微博", false, pluginHint}},
	{`(^|\.)kuaishou\.com`, linkPlatform{nil, "快手", false, pluginHint}},
}

func clipStrp(s string) *string { return &s }

func platformOfLink(raw string) linkPlatform {
	host := ""
	if u, err := url.Parse(raw); err == nil {
		host = strings.ToLower(u.Hostname())
	}
	for _, r := range linkPlatformRules {
		if regexp.MustCompile(r.re).MatchString(host) {
			return r.p
		}
	}
	return linkPlatform{Name: "网页", CanFetch: true}
}

// ── 抓取墙（对位 WALLS 四规则，文案逐字）──

var clipWalls = []struct {
	hit func(u, h string) bool
	msg string
}{
	{func(u, h string) bool {
		return strings.Contains(u, "wappoc_appmsgcaptcha") || strings.Contains(u, "appmsgcaptcha")
	},
		"微信对服务器直接访问返回了验证页（反爬），我不绕过它。把正文直接粘到群里发我即可，或用采集助手在浏览器里打开文章后一键存入资讯库。"},
	{func(u, h string) bool {
		return regexp.MustCompile(`<title[^>]*>\s*(未知错误|环境异常)`).MatchString(h) || strings.Contains(h, "请在微信客户端打开")
	}, "微信要求在客户端内打开这篇文章，服务器取不到正文。把正文粘到群里发我，或用采集助手在浏览器里存。"},
	{func(u, h string) bool {
		return regexp.MustCompile(`(?i)(请先登录|登录后查看|需要登录后|Sign in to continue|Log in to continue)`).MatchString(h) && len(h) < 60000
	}, "这个页面要登录才看得到正文，服务器没有你的登录态。用采集助手在浏览器里打开它再存，或把正文粘给我。"},
	{func(u, h string) bool {
		return len(h) > 0 && len(h) < 8000 && (strings.Contains(h, "__NEXT_DATA__") || strings.Contains(h, "__INITIAL_STATE__") || strings.Contains(h, `<div id="root"></div>`))
	}, "这个站的正文是浏览器里跑 JS 才渲染出来的，服务器抓到的是空壳。用采集助手在页面上一键存入资讯库最稳。"},
}

func detectWall(u, h string) string {
	for _, w := range clipWalls {
		if w.hit(u, h) {
			return w.msg
		}
	}
	return ""
}

// ── 正文提取（对位 extract.ts 三级策略）──

var dropBlockTags = []string{"script", "style", "noscript", "nav", "header", "footer", "aside", "form", "iframe", "svg", "button", "select"}

var siteContainers = []*regexp.Regexp{
	regexp.MustCompile(`(?is)<div[^>]*id=["']js_content["'][^>]*>([\s\S]*?)</div>\s*(?:<script|<div[^>]*id=["']js_(?:pc_qr_code|profile)|$)`),
	regexp.MustCompile(`(?is)<div[^>]*class=["'][^"']*RichText[^"']*["'][^>]*>([\s\S]*)</div>`),
	regexp.MustCompile(`(?is)<div[^>]*class=["'][^"']*(?:article-content|post-content|entry-content|article_content|content-article)[^"']*["'][^>]*>([\s\S]*)</div>`),
}

var semanticContainers = []*regexp.Regexp{
	regexp.MustCompile(`(?is)<article[^>]*>([\s\S]*?)</article>`),
	regexp.MustCompile(`(?is)<main[^>]*>([\s\S]*?)</main>`),
	regexp.MustCompile(`(?is)<div[^>]*role=["']main["'][^>]*>([\s\S]*)</div>`),
}

func stripNoiseBlocks(html string) string {
	out := html
	for _, tag := range dropBlockTags {
		re := regexp.MustCompile(`(?is)<` + tag + `[^>]*>[\s\S]*?</` + tag + `>`)
		out = re.ReplaceAllString(out, " ")
		re2 := regexp.MustCompile(`(?is)<` + tag + `[^>]*/?>`)
		out = re2.ReplaceAllString(out, " ")
	}
	return out
}

func decodeEntities(s string) string {
	r := strings.NewReplacer(
		"&nbsp;", " ", "&ldquo;", "“", "&rdquo;", "”", "&lsquo;", "‘", "&rsquo;", "’",
		"&mdash;", "—", "&hellip;", "…", "&lt;", "<", "&gt;", ">", "&quot;", `"`,
	)
	s = r.Replace(s)
	s = regexp.MustCompile(`&#(\d+);`).ReplaceAllStringFunc(s, func(m string) string {
		var n int
		for _, c := range m[2 : len(m)-1] {
			n = n*10 + int(c-'0')
		}
		if n > 0 && n < 0x110000 {
			return string(rune(n))
		}
		return m
	})
	s = strings.ReplaceAll(s, "&amp;", "&")
	return s
}

var tagStripRe = regexp.MustCompile(`(?s)<[^>]+>`)

func blocksToText(html string) string {
	s := regexp.MustCompile(`(?i)<br\s*/?>`).ReplaceAllString(html, "\n")
	s = regexp.MustCompile(`(?i)</(p|div|section|h[1-6]|li|tr|blockquote|figcaption)>`).ReplaceAllString(s, "\n")
	s = regexp.MustCompile(`(?i)<li[^>]*>`).ReplaceAllString(s, "· ")
	s = tagStripRe.ReplaceAllString(s, "")
	s = decodeEntities(s)
	var lines []string
	for _, ln := range strings.Split(s, "\n") {
		ln = strings.Join(strings.Fields(ln), " ")
		if ln != "" {
			lines = append(lines, ln)
		}
	}
	return strings.Join(lines, "\n")
}

func metaContentOf(html string, keys []string) string {
	for _, k := range keys {
		re := regexp.MustCompile(`(?i)<meta[^>]+(?:property|name)=["']` + regexp.QuoteMeta(k) + `["'][^>]*content=["']([^"']*)["']`)
		if m := re.FindStringSubmatch(html); len(m) > 1 && strings.TrimSpace(m[1]) != "" {
			return decodeEntities(strings.TrimSpace(m[1]))
		}
		re2 := regexp.MustCompile(`(?i)<meta[^>]+content=["']([^"']*)["'][^>]*(?:property|name)=["']` + regexp.QuoteMeta(k) + `["']`)
		if m := re2.FindStringSubmatch(html); len(m) > 1 && strings.TrimSpace(m[1]) != "" {
			return decodeEntities(strings.TrimSpace(m[1]))
		}
	}
	return ""
}

func biggestBlock(html string) string {
	re := regexp.MustCompile(`(?is)<div[^>]*>([\s\S]*?)</div>`)
	best, bestLen := "", 0
	for _, m := range re.FindAllStringSubmatch(html, -1) {
		if t := blocksToText(m[1]); len(t) > bestLen {
			bestLen, best = len(t), m[1]
		}
	}
	return best
}

type extractedArticle struct {
	Title, Author, SiteName, PublishedAt, Text string
	Chars                                      int
}

func extractArticleGo(html string, maxChars int) extractedArticle {
	title := metaContentOf(html, []string{"og:title", "twitter:title"})
	if title == "" {
		if m := regexp.MustCompile(`(?is)<h1[^>]*>([\s\S]*?)</h1>`).FindStringSubmatch(html); len(m) > 1 {
			title = strings.TrimSpace(decodeEntities(tagStripRe.ReplaceAllString(m[1], "")))
		}
	}
	if title == "" {
		if m := regexp.MustCompile(`(?is)<title[^>]*>([\s\S]*?)</title>`).FindStringSubmatch(html); len(m) > 1 {
			title = strings.TrimSpace(decodeEntities(tagStripRe.ReplaceAllString(m[1], "")))
		}
	}
	author := metaContentOf(html, []string{"author", "article:author", "og:article:author"})
	if author == "" {
		if m := regexp.MustCompile(`(?is)<a[^>]*id=["']js_name["'][^>]*>([\s\S]*?)</a>`).FindStringSubmatch(html); len(m) > 1 {
			author = strings.TrimSpace(decodeEntities(tagStripRe.ReplaceAllString(m[1], "")))
		}
	}
	cleaned := stripNoiseBlocks(html)
	body := ""
	strategy := "none"
	for _, re := range siteContainers {
		if m := re.FindStringSubmatch(cleaned); len(m) > 1 && blocksToText(m[1]) != "" {
			body, strategy = m[1], "site"
			break
		}
	}
	if body == "" {
		for _, re := range semanticContainers {
			if m := re.FindStringSubmatch(cleaned); len(m) > 1 && len(blocksToText(m[1])) > 40 {
				body, strategy = m[1], "semantic"
				break
			}
		}
	}
	if body == "" {
		body = biggestBlock(cleaned)
		if body != "" {
			strategy = "biggest"
		}
	}
	text := blocksToText(body)
	if strategy != "site" && len([]rune(text)) < clipMinChars {
		if whole := blocksToText(cleaned); len([]rune(whole)) > len([]rune(text)) {
			text = whole
		}
	}
	if len([]rune(text)) > maxChars {
		text = string([]rune(text)[:maxChars]) + "\n…（原文过长，已截断）"
	}
	trunc := func(s string, n int) string {
		r := []rune(s)
		if len(r) > n {
			return string(r[:n])
		}
		return s
	}
	return extractedArticle{
		Title: trunc(title, 200), Author: trunc(author, 80),
		SiteName:    trunc(metaContentOf(html, []string{"og:site_name", "application-name"}), 80),
		PublishedAt: trunc(metaContentOf(html, []string{"article:published_time", "og:article:published_time", "pubdate", "publishdate"}), 40),
		Text:        text, Chars: len([]rune(text)),
	}
}

// ── 端点 ──

func (a *App) libraryClip(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ms, es, ok := a.libraryGuard(w, r)
	if !ok {
		return
	}
	var body struct {
		URL           string `json:"url"`
		Note          string `json:"note"`
		Mode          string `json:"mode"`
		RivalName     string `json:"rivalName"`
		RivalHandle   string `json:"rivalHandle"`
		RivalPlatform string `json:"rivalPlatform"`
		Text          string `json:"text"`
		Title         string `json:"title"`
		Author        string `json:"author"`
		Platform      string `json:"platform"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	// clipCaptured/clipText（轮23-3）：带正文直存——插件在浏览器抓到的正文（captured）或用户粘的正文（text），不走服务端抓取。
	if strings.TrimSpace(body.Text) != "" {
		a.clipCapturedText(w, r, s, ms, body.Mode, body.RivalName, body.RivalHandle, body.RivalPlatform, body.Text, body.Title, body.Author, body.Platform, body.URL, body.Note)
		return
	}
	raw := strings.TrimSpace(body.URL)
	if raw == "" {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "请粘贴链接"})
		return
	}
	plat := platformOfLink(raw)
	if plat.Key != nil || !plat.CanFetch {
		if !plat.CanFetch {
			hint := plat.Hint
			if hint == "" {
				hint = "服务器抓不到这个平台的正文。"
			}
			httpx.JSON(w, 200, map[string]any{"ok": false, "error": plat.Name + "：" + hint})
			return
		}
	}
	// 停采闸在抓取之前（与 TS 同位：无论谁来抓都先过这道）。
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		if stopped, _ := es.SiteRemovalRequested(r.Context(), u.Scheme+"://"+u.Host); stopped {
			httpx.JSON(w, 200, map[string]any{"ok": false, "error": siteStoppedReason})
			return
		}
	}
	var page *webfetch.FetchedPage
	var ferr error
	if clipFetchOverride != nil {
		page, ferr = clipFetchOverride(raw)
	} else {
		page, ferr = webfetch.SafeFetch(r.Context(), raw, true)
	}
	if ferr != nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": ferr.Error()})
		return
	}
	finalRaw := raw
	if page.FinalURL != nil {
		finalRaw = page.FinalURL.String()
	}
	if wall := detectWall(finalRaw, page.Text); wall != "" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": wall})
		return
	}
	looksHTML := strings.Contains(strings.ToLower(page.ContentType), "html") || strings.HasPrefix(strings.TrimSpace(page.Text), "<")
	var art extractedArticle
	if looksHTML {
		art = extractArticleGo(page.Text, clipMaxStoreChars)
	} else {
		t := page.Text
		if len([]rune(t)) > clipMaxStoreChars {
			t = string([]rune(t)[:clipMaxStoreChars])
		}
		art = extractedArticle{Text: t, Chars: len([]rune(t))}
	}
	if len([]rune(art.Text)) < clipMinChars {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "这个链接没解析出正文（可能需要登录、是纯视频页，或站点做了反爬）。可以把正文直接粘到群里发给我。"})
		return
	}
	// 摘要：走租户网关；无渠道/失败 → 正文照存、degraded 如实（不编造摘要）。mode=rival 时切拆解 prompt 并附竞对读者提问。
	mode := body.Mode
	if mode != "rival" {
		mode = "note"
	}
	rivalQs := ""
	if mode == "rival" && body.RivalHandle != "" && body.RivalPlatform != "" {
		if rs, ok := a.Store.(store.ClipRivalStore); ok {
			if qs, err := rs.RivalReaderQuestions(r.Context(), s.WorkspaceID, body.RivalPlatform, body.RivalHandle); err == nil && len(qs) > 0 {
				var qb strings.Builder
				qb.WriteString("\n\n【它的读者在评论区问什么】（来自评论采集的聚合提问，按被问次数排序；这是正文之外唯一的补充证据）")
				for i, q := range qs {
					qb.WriteString("\n" + itoaClip(i+1) + ". 「" + q.Text + "」— 被问 " + itoaClip(q.Count) + " 次")
					if q.Works > 1 {
						qb.WriteString("，出现在 " + itoaClip(q.Works) + " 条作品下")
					}
				}
				rivalQs = qb.String()
			}
		}
	}
	summary, points, analysis, degraded := "", []string{}, "", true
	if text, mocked, ready := a.clipCompleteMode(r, s, art, mode, body.RivalName, rivalQs); ready {
		var parsed struct {
			Summary  string   `json:"summary"`
			Points   []string `json:"points"`
			Takeaway string   `json:"takeaway"`
		}
		if json.Unmarshal([]byte(extractJSONObj(text)), &parsed) == nil && (parsed.Summary != "" || len(parsed.Points) > 0) {
			summary = truncRunes(parsed.Summary, 300)
			for _, p := range parsed.Points {
				if strings.TrimSpace(p) != "" && len(points) < 5 {
					points = append(points, truncRunes(p, 60))
				}
			}
			analysis = truncRunes(parsed.Takeaway, 200)
			degraded = mocked
		}
	}
	title := art.Title
	if title == "" {
		title = truncRunes(summary, 40)
	}
	if title == "" {
		title = "未命名剪藏"
	}
	pointsJSON, _ := json.Marshal(points)
	id, dup, err := ms.ClipUpsert(r.Context(), store.ClipUpsertInput{
		WorkspaceID: s.WorkspaceID, AccountID: &s.AccountID, Title: truncRunes(title, 200),
		URL: &finalRaw, Platform: plat.Key, Author: trimPtr(art.Author), Note: trimPtr(body.Note),
		Content: art.Text, Summary: trimPtr(summary), PointsJSON: string(pointsJSON), Analysis: trimPtr(analysis),
	})
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "id": id, "title": title, "author": art.Author, "url": finalRaw,
		"summary": summary, "points": points, "analysis": analysis, "chars": art.Chars,
		"mode": mode, "rivalName": body.RivalName,
		"duplicate": dup, "degraded": degraded,
		"note": "正文只存进你自己的资讯库供学习，不进生成语料池；摘要为 AI 归纳，勿直接复用原文文字",
	})
}

func extractJSONObj(text string) string {
	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return text
	}
	return text[start : end+1]
}

func itoaClip(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// clipComplete 对位 clip 的 llmComplete(tenantId,'generation',…,json,0.3)。
func (a *App) clipComplete(r *http.Request, s *store.Session, art extractedArticle) (string, bool, bool) {
	return a.clipCompleteMode(r, s, art, "note", "", "")
}

// clipCompleteMode rival 模式切拆解 prompt（对位 TS summarizeAndStore 的 mode 分支），rivalQs 为读者提问证据段。
func (a *App) clipCompleteMode(r *http.Request, s *store.Session, art extractedArticle, mode, rivalName, rivalQs string) (string, bool, bool) {
	var lines []string
	if mode == "rival" {
		who := "同行"
		if rivalName != "" {
			who = "同行「" + rivalName + "」"
		}
		lines = []string{
			"你在帮一位内容创作者拆解**" + who + "的一篇作品**。基于给定正文输出拆解结论。",
			"硬要求：",
			"1. 只根据正文写，正文里没有的信息一个字都不许加；拿不准就不写。",
			"2. summary：120 字以内说清这篇讲了什么。",
			"3. points：3–5 条「它凭什么能跑起来」——选题角度、标题钩子、开头怎么抓人、结构怎么排、情绪或利益点在哪。每条 30 字以内，要指出具体做法。",
			"4. takeaway：结合这个账号，说「这一层他能不能借鉴、怎么借鉴」。只借鉴方法，不搬文字。80 字以内。",
			"5. 若给了「它的读者在评论区问什么」：points 里加一条指出它没接住的读者需求。没给这段就不提。",
		}
	} else {
		lines = []string{
			"你在帮一位内容创作者读一篇文章。基于**给定正文**输出结构化笔记。",
			"硬要求：",
			"1. 只根据正文写，正文里没有的信息一个字都不许加；拿不准就不写。",
			"2. summary：120 字以内说清这篇讲了什么、结论是什么。",
			"3. points：3–5 条要点，每条 30 字以内，要具体（含数字/案例/方法名就带上）。",
			"4. takeaway：结合这个账号，说「这篇对他有什么用」——可切入的角度、可借鉴的结构、或明确说「跟他的方向关系不大」。不要建议照抄原文文字，那是洗稿；说的是思路层面怎么用。80 字以内。",
		}
	}
	lines = append(lines, "严格输出 JSON：{\"summary\":\"\",\"points\":[\"\",\"\"],\"takeaway\":\"\"}")
	sys := strings.Join(lines, "\n")
	usr := "标题：" + art.Title + "\n"
	if art.Author != "" {
		usr += "作者：" + art.Author + "\n"
	}
	body := []rune(art.Text)
	if len(body) > clipMaxLLMChars {
		body = body[:clipMaxLLMChars]
	}
	usr += "正文：\n" + string(body) + rivalQs
	// 与 advisorComplete 同口径：override 优先、否则租户网关 Fn=generation。
	return a.personaLLMComplete(r, s, "generation", sys, usr, 0.3)
}

// clipCapturedText 正文直存（clipCaptured/clipText）：截 20000、<120 拒；标题缺省取首行（captured 200/text 120 口径近似合并）。
func (a *App) clipCapturedText(w http.ResponseWriter, r *http.Request, s *store.Session, ms store.MediaPagesStore, mode, rivalName, rivalHandle, rivalPlatform, text, title, author, platform, rawURL, note string) {
	text = strings.TrimSpace(text)
	if rr := []rune(text); len(rr) > clipMaxStoreChars {
		text = string(rr[:clipMaxStoreChars])
	}
	if len([]rune(text)) < clipMinChars {
		msg := "正文太短，没必要剪藏"
		if rawURL != "" || platform != "" {
			msg = "这一页没抓到足够的正文"
		}
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": msg})
		return
	}
	firstLine := text
	if i := strings.Index(firstLine, "\n"); i >= 0 {
		firstLine = firstLine[:i]
	}
	ttl := strings.TrimSpace(title)
	if ttl == "" {
		ttl = truncRunes(strings.TrimSpace(firstLine), 200)
	}
	art := extractedArticle{Title: ttl, Author: truncRunes(author, 80), Text: text, Chars: len([]rune(text))}
	if mode != "rival" {
		mode = "note"
	}
	rivalQs := ""
	if mode == "rival" && rivalHandle != "" && rivalPlatform != "" {
		if rs, ok := a.Store.(store.ClipRivalStore); ok {
			if qs, err := rs.RivalReaderQuestions(r.Context(), s.WorkspaceID, rivalPlatform, rivalHandle); err == nil && len(qs) > 0 {
				var qb strings.Builder
				qb.WriteString("\n\n【它的读者在评论区问什么】（来自评论采集的聚合提问，按被问次数排序；这是正文之外唯一的补充证据）")
				for i, q := range qs {
					qb.WriteString("\n" + itoaClip(i+1) + ". 「" + q.Text + "」— 被问 " + itoaClip(q.Count) + " 次")
					if q.Works > 1 {
						qb.WriteString("，出现在 " + itoaClip(q.Works) + " 条作品下")
					}
				}
				rivalQs = qb.String()
			}
		}
	}
	summary, points, analysis, degraded := "", []string{}, "", true
	if text2, mocked, ready := a.clipCompleteMode(r, s, art, mode, rivalName, rivalQs); ready {
		var parsed struct {
			Summary  string   `json:"summary"`
			Points   []string `json:"points"`
			Takeaway string   `json:"takeaway"`
		}
		if json.Unmarshal([]byte(extractJSONObj(text2)), &parsed) == nil && (parsed.Summary != "" || len(parsed.Points) > 0) {
			summary = truncRunes(parsed.Summary, 300)
			for _, p := range parsed.Points {
				if strings.TrimSpace(p) != "" && len(points) < 5 {
					points = append(points, truncRunes(p, 60))
				}
			}
			analysis = truncRunes(parsed.Takeaway, 200)
			degraded = mocked
		}
	}
	dispTitle := art.Title
	if dispTitle == "" {
		dispTitle = truncRunes(summary, 40)
	}
	if dispTitle == "" {
		dispTitle = "未命名剪藏"
	}
	pointsJSON, _ := json.Marshal(points)
	var urlPtr *string
	if strings.TrimSpace(rawURL) != "" {
		u := strings.TrimSpace(rawURL)
		urlPtr = &u
	}
	var platPtr *string
	if platform != "" {
		platPtr = &platform
	} else if urlPtr != nil {
		platPtr = platformOfLink(*urlPtr).Key
	}
	id, dup, err := ms.ClipUpsert(r.Context(), store.ClipUpsertInput{
		WorkspaceID: s.WorkspaceID, AccountID: &s.AccountID, Title: truncRunes(dispTitle, 200),
		URL: urlPtr, Platform: platPtr, Author: trimPtr(art.Author), Note: trimPtr(note),
		Content: art.Text, Summary: trimPtr(summary), PointsJSON: string(pointsJSON), Analysis: trimPtr(analysis),
	})
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "id": id, "title": dispTitle, "author": art.Author, "url": rawURL,
		"summary": summary, "points": points, "analysis": analysis, "chars": art.Chars,
		"mode": mode, "rivalName": rivalName,
		"duplicate": dup, "degraded": degraded,
		"note": "正文只存进你自己的资讯库供学习，不进生成语料池；摘要为 AI 归纳，勿直接复用原文文字",
	})
}
