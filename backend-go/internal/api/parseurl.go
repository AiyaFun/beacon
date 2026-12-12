package api

import (
	"net/url"
	"regexp"
	"strings"
)

// 发布链接解析，与 TS lib/publish/parse-url.ts 逐平台对齐（纯函数、不发网络、认不出不猜）。
// 只移植 resolvePlatformItemId 所需部分；canonical/publicItemUrl 未迁（data 域暂不用）。

type parsedURL struct {
	platform, itemID string
	failMsg          string
	failPlatform     string
	isShortlink      bool
}

var (
	reDouyinID  = regexp.MustCompile(`^\d{6,25}$`)
	reXHSID     = regexp.MustCompile(`^[0-9a-f]{24}$`)
	reBiliBV    = regexp.MustCompile(`^BV[0-9A-Za-z]{10}$`)
	reBiliAV    = regexp.MustCompile(`(?i)^av\d+$`)
	reXID       = regexp.MustCompile(`^\d{1,25}$`)
	reYTID      = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	reWXToken   = regexp.MustCompile(`^[A-Za-z0-9_-]{10,64}$`)
	reSPHID     = regexp.MustCompile(`^[A-Za-z0-9_=-]{8,128}$`)
	reWeiboMID  = regexp.MustCompile(`^[A-Za-z0-9]{9,32}$`)
	reURLInText = regexp.MustCompile(`(?i)https?://[^\s"'<>，,。；;、】）)]+`)
	reBareHost  = regexp.MustCompile(`(?i)^[\w.-]+\.[a-z]{2,}([/?#]|$)`)
)

var shortlinkHosts = map[string]string{"v.douyin.com": "douyin", "xhslink.com": "xiaohongshu", "b23.tv": "bilibili", "t.co": "x", "vm.tiktok.com": "tiktok", "vt.tiktok.com": "tiktok", "v.kuaishou.com": "kuaishou"}

var shortlinkMsg = map[string]string{
	"douyin":      "这是抖音的分享短链，解析不出作品 ID（我们不会替你跟随跳转）。请在抖音里打开作品，用「复制链接」拿到 https://www.douyin.com/video/... 的完整链接再贴过来。",
	"xiaohongshu": "这是小红书的分享短链，解析不出笔记 ID。请在小红书网页版打开笔记，贴 https://www.xiaohongshu.com/explore/... 的完整链接。",
	"bilibili":    "这是 B站 的分享短链，解析不出稿件 ID。请打开视频页，贴 https://www.bilibili.com/video/BV... 的完整链接。",
	"x":           "这是 t.co 短链，解析不出推文 ID。请打开推文，贴 https://x.com/.../status/... 的完整链接。",
	"wechat":      "这是短链，解析不出文章 ID。请贴 https://mp.weixin.qq.com/s/... 的完整链接。",
	"shipinhao":   "这是短链，解析不出作品 ID。请贴 https://channels.weixin.qq.com/web/pages/feed?eid=... 的完整链接。",
	"youtube":     "这是短链，解析不出视频 ID。请贴 https://www.youtube.com/watch?v=... 的完整链接。",
	"tiktok":      "这是 TikTok 的分享短链（vm./vt.tiktok.com），解析不出作品 ID（我们不会替你跟随跳转）。请在浏览器里打开这条作品，贴地址栏里 https://www.tiktok.com/@.../video/... 的完整链接。",
	"kuaishou":    "这是快手的分享短链（v.kuaishou.com），解析不出作品 ID（我们不会替你跟随跳转）。请在浏览器里打开这条作品，贴 https://www.kuaishou.com/short-video/... 的完整链接。",
	"weibo":       "这是短链，解析不出博文 ID。请贴 https://weibo.com/detail/... 的完整链接。",
	"zhihu":       "这是短链，解析不出内容 ID。请贴 https://zhuanlan.zhihu.com/p/... 或回答的完整链接。",
	"toutiao":     "这是短链，解析不出内容 ID。请贴 https://www.toutiao.com/article/... 的完整链接。",
	"baijiahao":   "这是短链，解析不出文章 ID。请贴 https://baijiahao.baidu.com/s?id=... 的完整链接。",
}

func extractURL(raw string) *url.URL {
	text := strings.TrimSpace(raw)
	if text == "" {
		return nil
	}
	candidate := reURLInText.FindString(text)
	if candidate == "" {
		candidate = strings.Fields(text)[0]
	}
	if !regexp.MustCompile(`(?i)^https?://`).MatchString(candidate) {
		if !reBareHost.MatchString(candidate) {
			return nil
		}
		candidate = "https://" + candidate
	}
	u, err := url.Parse(candidate)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil
	}
	return u
}

func normHost(h string) string {
	h = strings.ToLower(h)
	h = strings.TrimPrefix(h, "www.")
	h = strings.TrimPrefix(h, "m.")
	return h
}

func pathSegs(u *url.URL) []string {
	var out []string
	for _, s := range strings.Split(u.Path, "/") {
		if s == "" {
			continue
		}
		if d, err := url.PathUnescape(s); err == nil {
			s = d
		}
		out = append(out, s)
	}
	return out
}

func hostPlatform(host string) string {
	if p, ok := shortlinkHosts[host]; ok {
		return p
	}
	suffix := func(dom string) bool { return host == dom || strings.HasSuffix(host, "."+dom) }
	switch {
	case suffix("douyin.com") || suffix("iesdouyin.com"):
		return "douyin"
	case suffix("xiaohongshu.com") || suffix("xhscdn.com"):
		return "xiaohongshu"
	case suffix("bilibili.com"):
		return "bilibili"
	case host == "mp.weixin.qq.com":
		return "wechat"
	case host == "channels.weixin.qq.com":
		return "shipinhao"
	case suffix("x.com") || suffix("twitter.com"):
		return "x"
	case suffix("youtube.com") || host == "youtu.be":
		return "youtube"
	case suffix("tiktok.com"):
		return "tiktok"
	case suffix("weibo.com") || suffix("weibo.cn"):
		return "weibo"
	case suffix("zhihu.com"):
		return "zhihu"
	case suffix("toutiao.com"):
		return "toutiao"
	case host == "baijiahao.baidu.com":
		return "baijiahao"
	case suffix("kuaishou.com"):
		return "kuaishou"
	}
	return ""
}

func findSeg(segs []string, names ...string) int {
	for i, s := range segs {
		for _, n := range names {
			if s == n {
				return i
			}
		}
	}
	return -1
}
func segAt(segs []string, i int) string {
	if i >= 0 && i < len(segs) {
		return segs[i]
	}
	return ""
}

func parsePublishURL(raw string) parsedURL {
	if strings.TrimSpace(raw) == "" {
		return parsedURL{failMsg: "请粘贴发布链接。"}
	}
	u := extractURL(raw)
	if u == nil {
		return parsedURL{failMsg: "没认出这是个链接，请贴作品详情页的完整链接（以 http:// 或 https:// 开头）。"}
	}
	host := normHost(u.Hostname())
	platform := hostPlatform(host)
	if platform == "" {
		return parsedURL{failMsg: "没认出「" + u.Hostname() + "」这个站点。目前支持抖音 / 小红书 / B站 / 公众号 / 视频号 / X / YouTube / TikTok 的作品详情页链接。"}
	}
	segs := pathSegs(u)
	q := u.Query()
	fail := func(msg string) parsedURL { return parsedURL{failMsg: msg, failPlatform: platform} }
	var res parsedURL
	switch platform {
	case "douyin":
		id := ""
		if i := findSeg(segs, "video", "note", "slides"); i >= 0 {
			id = segAt(segs, i+1)
		}
		if id == "" {
			id = q.Get("modal_id")
		}
		if id == "" {
			id = q.Get("vid")
		}
		if id != "" && reDouyinID.MatchString(id) {
			res = parsedURL{platform: platform, itemID: id}
		} else {
			res = fail("这是抖音的链接，但没认出作品 ID。请贴作品详情页的完整链接（形如 https://www.douyin.com/video/7123456789012345678）。")
		}
	case "xiaohongshu":
		id := ""
		if len(segs) >= 2 && segs[0] == "explore" {
			id = segs[1]
		} else if len(segs) >= 3 && segs[0] == "discovery" && segs[1] == "item" {
			id = segs[2]
		} else if len(segs) >= 4 && segs[0] == "user" && segs[1] == "profile" {
			id = segs[3]
		}
		if id != "" && reXHSID.MatchString(id) {
			res = parsedURL{platform: platform, itemID: id}
		} else {
			res = fail("这是小红书的链接，但没认出笔记 ID。请贴笔记详情页的完整链接（形如 https://www.xiaohongshu.com/explore/65a1b2c3000000001e03a1b2）。")
		}
	case "bilibili":
		id := ""
		if i := findSeg(segs, "video"); i >= 0 {
			id = segAt(segs, i+1)
		}
		if id == "" {
			id = q.Get("bvid")
		}
		if id == "" && len(segs) == 1 {
			id = segs[0]
		}
		switch {
		case id != "" && reBiliBV.MatchString(id):
			res = parsedURL{platform: platform, itemID: id}
		case id != "" && reBiliAV.MatchString(id):
			res = fail("这是 av 号链接，暂不支持。请打开作品页，贴地址栏里的 BV 号链接（形如 https://www.bilibili.com/video/BV1xx411c7mD）。")
		default:
			res = fail("这是 B站 的链接，但没认出稿件 ID。请贴视频详情页的完整链接（形如 https://www.bilibili.com/video/BV1xx411c7mD）。")
		}
	case "wechat":
		if len(segs) >= 1 && segs[0] == "s" {
			if len(segs) >= 2 && reWXToken.MatchString(segs[1]) {
				c := "https://mp.weixin.qq.com/s/" + segs[1]
				res = parsedURL{platform: platform, itemID: c}
			} else if q.Get("__biz") != "" && q.Get("mid") != "" && q.Get("idx") != "" && q.Get("sn") != "" {
				c := "https://mp.weixin.qq.com/s?__biz=" + q.Get("__biz") + "&mid=" + q.Get("mid") + "&idx=" + q.Get("idx") + "&sn=" + q.Get("sn")
				res = parsedURL{platform: platform, itemID: c}
			}
		}
		if res.itemID == "" {
			res = fail("这是公众号的链接，但没认出文章 ID。请贴文章正文页的完整链接（形如 https://mp.weixin.qq.com/s/AbCdEf...）。")
		}
	case "shipinhao":
		id := ""
		for _, k := range []string{"eid", "exportId", "export_id", "objectId", "object_id"} {
			if v := q.Get(k); v != "" {
				id = v
				break
			}
		}
		if id != "" && reSPHID.MatchString(id) {
			res = parsedURL{platform: platform, itemID: id}
		} else {
			res = fail("这是视频号的链接，但没认出作品 ID。请在视频号网页版打开这条作品后复制地址栏链接（形如 https://channels.weixin.qq.com/web/pages/feed?eid=...），个人主页链接里没有作品 ID。")
		}
	case "x":
		id := ""
		if i := findSeg(segs, "status", "statuses"); i >= 0 {
			id = segAt(segs, i+1)
		}
		if id != "" && reXID.MatchString(id) {
			res = parsedURL{platform: platform, itemID: id}
		} else {
			res = fail("这是 X 的链接，但没认出推文 ID。请贴单条推文的完整链接（形如 https://x.com/someone/status/1712345678901234567）。")
		}
	case "youtube":
		id := ""
		if host == "youtu.be" {
			id = segAt(segs, 0)
		} else {
			id = q.Get("v")
			if id == "" {
				if i := findSeg(segs, "shorts", "live", "embed", "v"); i >= 0 {
					id = segAt(segs, i+1)
				}
			}
		}
		if id != "" && reYTID.MatchString(id) {
			res = parsedURL{platform: platform, itemID: id}
		} else {
			res = fail("这是 YouTube 的链接，但没认出视频 ID。请贴视频页的完整链接（形如 https://www.youtube.com/watch?v=dQw4w9WgXcQ）。")
		}
	case "tiktok":
		id := ""
		if i := findSeg(segs, "video", "photo", "v"); i >= 0 {
			id = strings.TrimSuffix(segAt(segs, i+1), ".html")
		}
		if id == "" {
			if e := findSeg(segs, "embed"); e >= 0 {
				for _, s := range segs[e+1:] {
					if reDouyinID.MatchString(s) {
						id = s
						break
					}
				}
			}
		}
		if id != "" && reDouyinID.MatchString(id) {
			res = parsedURL{platform: platform, itemID: id}
		} else {
			res = fail("这是 TikTok 的链接，但没认出作品 ID。请贴作品详情页的完整链接（形如 https://www.tiktok.com/@someone/video/7123456789012345678），个人主页链接里没有作品 ID。")
		}
	case "weibo":
		id := ""
		if i := findSeg(segs, "detail", "status"); i >= 0 {
			id = segAt(segs, i+1)
		}
		if id == "" && len(segs) >= 2 && regexp.MustCompile(`^\d{6,}$`).MatchString(segs[0]) {
			id = segs[1]
		}
		if id != "" && reWeiboMID.MatchString(id) {
			res = parsedURL{platform: platform, itemID: id}
		} else {
			res = fail("这是微博的链接，但没认出这条博文的 ID。请贴单条微博的详情页链接（形如 https://weibo.com/detail/5012345678901234 或 https://weibo.com/1234567890/PabcDefGh），个人主页链接里没有博文 ID。")
		}
	case "zhihu":
		if a := findSeg(segs, "answer"); a >= 0 && regexp.MustCompile(`^\d{6,}$`).MatchString(segAt(segs, a+1)) {
			res = parsedURL{platform: platform, itemID: "answer_" + segs[a+1]}
		} else if p := findSeg(segs, "p"); p >= 0 && regexp.MustCompile(`^\d{5,}$`).MatchString(segAt(segs, p+1)) {
			res = parsedURL{platform: platform, itemID: "p_" + segs[p+1]}
		} else if pin := findSeg(segs, "pin"); pin >= 0 && regexp.MustCompile(`^\d{6,}$`).MatchString(segAt(segs, pin+1)) {
			res = parsedURL{platform: platform, itemID: "pin_" + segs[pin+1]}
		} else {
			res = fail("这是知乎的链接，但没认出内容 ID。文章请贴 https://zhuanlan.zhihu.com/p/... ，回答请贴 https://www.zhihu.com/question/.../answer/... 。")
		}
	case "toutiao":
		id := ""
		if i := findSeg(segs, "article", "item", "w", "video"); i >= 0 {
			id = segAt(segs, i+1)
		}
		if id == "" && len(segs) >= 1 && regexp.MustCompile(`^a\d{10,}$`).MatchString(segs[0]) {
			id = segs[0][1:]
		}
		if id != "" && regexp.MustCompile(`^\d{10,}$`).MatchString(id) {
			res = parsedURL{platform: platform, itemID: id}
		} else {
			res = fail("这是头条的链接，但没认出内容 ID。请贴文章详情页链接（形如 https://www.toutiao.com/article/7234567890123456789/）。")
		}
	case "baijiahao":
		id := q.Get("id")
		if regexp.MustCompile(`^\d{10,}$`).MatchString(id) {
			res = parsedURL{platform: platform, itemID: id}
		} else {
			res = fail("这是百家号的链接，但没认出文章 ID。请贴 https://baijiahao.baidu.com/s?id=... 的完整链接（ID 在 ?id= 后面）。")
		}
	case "kuaishou":
		id := ""
		if i := findSeg(segs, "short-video", "video", "f"); i >= 0 {
			id = segAt(segs, i+1)
		}
		if id != "" && regexp.MustCompile(`^[A-Za-z0-9_-]{8,}$`).MatchString(id) {
			res = parsedURL{platform: platform, itemID: id}
		} else {
			res = fail("这是快手的链接，但没认出作品 ID。请贴作品详情页链接（形如 https://www.kuaishou.com/short-video/3xabcdefg...）。")
		}
	}
	if res.itemID != "" {
		return res
	}
	if _, isShort := shortlinkHosts[host]; isShort {
		return parsedURL{failMsg: shortlinkMsg[platform], failPlatform: platform, isShortlink: true}
	}
	return res
}

// resolvePlatformItemID 与 TS 同口径：解析失败或平台不一致不回 ID，只回 warning。
func resolvePlatformItemID(raw, selected string) (string, string) {
	r := parsePublishURL(raw)
	if r.itemID == "" {
		return "", r.failMsg + "（已登记，但这条记录的数据自动回流将不可用，需手动回填）"
	}
	if r.platform != selected {
		return "", "链接解析出的平台是「" + r.platform + "」，与所选平台「" + selected + "」不一致，已忽略该链接（已登记，但这条记录的数据自动回流将不可用）。请确认平台选择或链接是否贴错。"
	}
	return r.itemID, ""
}
