package api

// feedback/help 两页（轮10）：TS 侧均为静态内容页（FeedbackCard 飞书群卡、
// help 的章节与「我想做→去哪」路由表），无库读数；Go 读面把同源内容结构化回出，
// SPA 渲染同一份内容。路由表对位 lib/nav.ts HELP_ROUTES，章节对位 help/page.tsx。

import (
	"net/http"

	"iyunci.cn/beacon/internal/httpx"
)

func (a *App) feedbackInfo(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if _, ok := a.requireSession(w, r); !ok {
		return
	}
	// 双语（轮25）：lang=en 时回 TS FeedbackCard 英文字段（原文搬运），note 为样板注记无 TS 对应保持中文。
	if resolveLang(r) == "en" {
		httpx.JSON(w, 200, map[string]any{
			"ok": true, "groupName": "Beacon Community", "org": "Danao Ke Tech",
			"qr": "/feishu-qr.png", "channel": "Feishu Group Support",
			"desc": "Scan the Feishu QR code to join the official community and communicate directly with our team",
			"note": "二维码图片是站点公共资源（/feishu-qr.png），与正式页同一份。",
		})
		return
	}
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "groupName": "烽火台交流群", "org": "大脑壳网络",
		"qr": "/feishu-qr.png", "channel": "飞书群支持",
		"desc": "扫描飞书二维码加入官方交流群，与团队直接沟通",
		"note": "二维码图片是站点公共资源（/feishu-qr.png），与正式页同一份。",
	})
}

var helpRoutes = []struct{ What, Href string }{
	{"装插件采公开数据", "/extension"}, {"生成采集令牌", "/settings/keys"},
	{"配机器人（飞书 / 钉钉 / 企微 / 微信）", "/notifications"}, {"看有什么在跑 / 什么在等我处理", "/runs"},
	{"让一串步骤自己跑完（智能体 / 工作流模板）", "/skills"}, {"让智能体每天定时自己跑", "/skills"},
	{"管 AI 能替我动哪些能力（关掉某项）", "/extension"}, {"让 AI 直接替我做事 / 先问一句再决定", "/"},
	{"看某一次 AI 执行的过程、确认它停下来问的那一步", "/runs"}, {"找回一次停在「等你确认」的 AI 执行", "/runs"},
	{"让 AI 自己挑技能来改稿（不用手动进工坊）", "/skills"}, {"看今天该做什么选题", "/topics"},
	{"存下刷到的灵感 / 从评论挖问题", "/topics"}, {"给一条选题找差异化角度", "/topics"},
	{"自己起稿 / 粘一版旧稿来打磨", "/studio"}, {"要几张图（不绑草稿、不上字）", "/images"},
	{"发之前查一遍平台红线", "/compliance"}, {"写完了要发出去", "/publish"},
	{"看发出去之后跑得怎么样", "/data"}, {"看效果：数据表现 / 什么跑得动 / 平台怎么想", "/data"},
	{"优化记忆 / 看学习建议", "/persona"}, {"让 AI 写得像我自己写的", "/material"},
	{"问题反馈 / 意见交流", "/feedback"}, {"查看隐私与数据安全声明", "/settings/account"},
}

var helpChapters = []string{
	"🚀 第一天 10 分钟跑通", "① 装浏览器采集助手", "② 配机器人（飞书 / 钉钉 / 企微 / 微信）",
	"③ 让记忆越用越懂你", "④ 看懂每天的选题推荐", "⑤ 把转瞬即逝的念头存下来",
	"⑥ 看什么样的内容在你账号真的跑得动", "⑦ 在创作工坊写出不像 AI 写的东西", "一句话总览",
}

// helpTr 英文替换（缺键回中文，同 i18n 回退口径）。
func helpTr(zh string) string {
	if en, ok := helpEN[zh]; ok {
		return en
	}
	return zh
}

func (a *App) helpIndex(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if _, ok := a.requireSession(w, r); !ok {
		return
	}
	routes := []any{}
	for _, rt := range helpRoutes {
		routes = append(routes, map[string]any{"what": rt.What, "href": rt.Href})
	}
	chapters := helpChapters
	full := helpChaptersFull
	note := "章节长文已逐段搬入（对位 help/page.tsx 中文口径）；「最近更新」取自 CHANGELOG.md 动态文件，样板不抄、见正式页。"
	if resolveLang(r) == "en" {
		// 英文（轮25）：helpEN 逐条搬自 TS isEn 分支；routes 的 what 在 TS HELP_ROUTES 无英文（TS 本身缺口）保持中文。
		chapters = make([]string, len(helpChapters))
		for i, c := range helpChapters {
			chapters[i] = helpTr(c)
		}
		full = make([]helpChapter, len(helpChaptersFull))
		for i, c := range helpChaptersFull {
			nc := helpChapter{Title: helpTr(c.Title), Sub: helpTr(c.Sub), Paras: make([]string, len(c.Paras))}
			for j, p := range c.Paras {
				nc.Paras[j] = helpTr(p)
			}
			for _, row := range c.Table {
				nc.Table = append(nc.Table, [2]string{helpTr(row[0]), helpTr(row[1])})
			}
			full[i] = nc
		}
		note = "Chapter texts are carried over verbatim from help/page.tsx (EN branches); What's New comes from CHANGELOG.md on the official page."
	}
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "routes": routes, "chapters": chapters, "chaptersFull": full,
		"note": note,
	})
}
