// Package executor 是本机执行体（publisher/connector 的 Go 替代面）。
// 已迁：任务领取/回执的 HTTP 契约、读网页域名白名单、发布选择器与按钮判定、
// 自检。未迁（接口闸门）：浏览器驱动（Playwright 等价物）与飞书长连接 WS——
// 驱动未注入时执行体绝不领取任何任务（领了做不了比不领更坏）。
package executor

import (
	"net/url"
	"strings"
)

// AllowedReadOrigins 允许代读的站点（origin 全等；与 TS BROWSER_READ_ALLOWED_ORIGINS、
// 插件端 read-allowlist.js 三方同口径，改一处必须三处齐改）。
var AllowedReadOrigins = []string{
	"https://www.douyin.com",
	"https://www.bilibili.com",
	"https://www.kuaishou.com",
	"https://www.tiktok.com",
	"https://www.xiaohongshu.com",
	"https://www.zhihu.com",
	"https://zhuanlan.zhihu.com",
	"https://weibo.com",
	"https://www.weibo.com",
	"https://mp.weixin.qq.com",
	"https://www.toutiao.com",
	"https://baijiahao.baidu.com",
	"https://x.com",
	"https://twitter.com",
	"https://www.youtube.com",
}

var allowedSet = func() map[string]bool {
	m := map[string]bool{}
	for _, o := range AllowedReadOrigins {
		m[o] = true
	}
	return m
}()

// IsReadAllowed 这个 URL 允许让本机浏览器去读吗（只认 https + origin 全等，
// 绝不做子串/后缀匹配；落地后必须用最终 URL 再验一次）。
func IsReadAllowed(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return false
	}
	host := u.Host
	if strings.HasSuffix(host, ":443") {
		host = strings.TrimSuffix(host, ":443")
	}
	return allowedSet["https://"+host]
}

// ReadAllowlistLabels 给用户看的清单（去掉协议头）。
func ReadAllowlistLabels() []string {
	out := make([]string, 0, len(AllowedReadOrigins))
	for _, o := range AllowedReadOrigins {
		out = append(out, strings.TrimPrefix(o, "https://"))
	}
	return out
}
