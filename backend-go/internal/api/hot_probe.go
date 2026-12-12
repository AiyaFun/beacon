package api

// 热榜通道实时探测（轮6，对位 TS hotSourceHealth/rssHubStatus）：真发 HTTP、60 秒缓存、
// 失败如实回 ok:false + 原因，绝不假报。env 只读现行名（BEACON_DAILYHOT_BASE_URL 等），
// 值只在进程内拼请求、不进响应与日志。

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

type hotHealth struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	OK         bool   `json:"ok"`
	Configured bool   `json:"configured"`
	Detail     string `json:"detail,omitempty"`
}

var hotProbeHTTP = func(ctx context.Context, url string, timeout time.Duration) (int, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	client := &http.Client{Timeout: timeout}
	res, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	return res.StatusCode, nil
}

var hotHealthCache struct {
	sync.Mutex
	at    time.Time
	value []hotHealth
	rss   hotHealth
}

func probeOne(ctx context.Context, name, kind, url string, timeout time.Duration, anyStatusOK bool) hotHealth {
	code, err := hotProbeHTTP(ctx, url, timeout)
	if err != nil {
		return hotHealth{Name: name, Kind: kind, OK: false, Configured: true, Detail: truncRunes(err.Error(), 80)}
	}
	ok := code >= 200 && code < 300
	if anyStatusOK {
		ok = true // RSSHub：够得着就算活（未知路径 404 正常）
	}
	return hotHealth{Name: name, Kind: kind, OK: ok, Configured: true, Detail: fmt.Sprintf("HTTP %d", code)}
}

// hotHealthBoard 组装与 TS hotAdapters 同序的通道板 + RSSHub 独立行（带 60 秒缓存）。
func (a *App) hotHealthBoard(ctx context.Context) ([]hotHealth, hotHealth) {
	hotHealthCache.Lock()
	defer hotHealthCache.Unlock()
	if !hotHealthCache.at.IsZero() && time.Since(hotHealthCache.at) < 60*time.Second {
		return hotHealthCache.value, hotHealthCache.rss
	}
	var out []hotHealth
	out = append(out, probeOne(ctx, "baidu-web", "opensource", "https://top.baidu.com/board?tab=realtime", 6*time.Second, false))
	if a.Cfg.YouTubeAPIKey != "" {
		out = append(out, probeOne(ctx, "youtube-official", "official",
			"https://www.googleapis.com/youtube/v3/videos?part=id&chart=mostPopular&maxResults=1&key="+a.Cfg.YouTubeAPIKey, 6*time.Second, false))
	}
	if a.Cfg.DailyHotBaseURL != "" {
		out = append(out, probeOne(ctx, "dailyhot-opensource", "opensource", strings.TrimSuffix(a.Cfg.DailyHotBaseURL, "/")+"/all", 5*time.Second, false))
	}
	if !a.Cfg.Hot60sDisabled {
		base := a.Cfg.SixtyBaseURL
		if base == "" {
			base = "https://60s.viki.moe/v2"
		}
		out = append(out, probeOne(ctx, "60s-public", "opensource", strings.TrimSuffix(base, "/")+"/weibo", 6*time.Second, false))
	}
	out = append(out, hotHealth{Name: "mock-hot", Kind: "mock", OK: true, Configured: true, Detail: "mock always healthy"})

	var rss hotHealth
	if a.Cfg.RssHubBaseURL == "" {
		rss = hotHealth{Name: "rsshub", Kind: "opensource", OK: false, Configured: false,
			Detail: "没有配 BEACON_RSSHUB_BASE_URL —— 这条备用通道不在链上（不是故障）"}
	} else {
		rss = probeOne(ctx, "rsshub", "opensource", strings.TrimSuffix(a.Cfg.RssHubBaseURL, "/")+"/healthz", 3*time.Second, true)
		if !rss.OK && rss.Detail != "" && !strings.HasPrefix(rss.Detail, "HTTP") {
			rss.Detail = "连不上：" + rss.Detail
		}
	}
	hotHealthCache.at = time.Now()
	hotHealthCache.value = out
	hotHealthCache.rss = rss
	return out, rss
}
