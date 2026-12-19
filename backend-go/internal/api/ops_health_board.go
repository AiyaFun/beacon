package api

import (
	"os"
	"sort"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/store"
)

// 竞对数据源健康板（轮16组3）：对位 TS lib/adapters/registry.ts 的
// competitorSourceBoard / competitorSourceChain / realCompetitorAdapter /
// competitorSourceStatus。纯计算、零网络探测（与 TS 同口径）。
// 真适配器环境键读 env（TS 读 process.env 同义）：只看有无，绝不回显值。

type competitorAdapter struct {
	Name, Kind string
}

func competitorRealAdapter(platform string) (competitorAdapter, bool) {
	switch platform {
	case "douyin", "xiaohongshu":
		if strings.TrimSpace(os.Getenv("BEACON_TIKHUB_KEY")) != "" {
			return competitorAdapter{"tikhub", "commercial"}, true
		}
	case "youtube":
		if strings.TrimSpace(os.Getenv("BEACON_YOUTUBE_API_KEY")) != "" {
			return competitorAdapter{"youtube-official", "official"}, true
		}
	case "x":
		if strings.TrimSpace(os.Getenv("BEACON_BLIPBIRD_KEY")) != "" {
			return competitorAdapter{"blipbird", "commercial"}, true
		}
		if strings.TrimSpace(os.Getenv("BEACON_TWITTERAPI_KEY")) != "" {
			return competitorAdapter{"twitterapi-io", "commercial"}, true
		}
	case "wechat":
		if strings.TrimSpace(os.Getenv("BEACON_NEWRANK_KEY")) != "" {
			return competitorAdapter{"newrank", "commercial"}, true
		}
	}
	return competitorAdapter{}, false
}

var competitorRsshubPlatforms = map[string]bool{
	"bilibili": true, "douyin": true, "xiaohongshu": true,
	"youtube": true, "x": true, "tiktok": true,
}

var competitorPlatformList = []string{
	"douyin", "xiaohongshu", "wechat", "bilibili", "shipinhao", "x",
	"youtube", "tiktok", "weibo", "zhihu", "toutiao", "baijiahao", "kuaishou",
}

func competitorSourceBoard(rsshubBase string) []map[string]any {
	out := []map[string]any{}
	for _, platform := range competitorPlatformList {
		chain := []competitorAdapter{}
		if ad, ok := competitorRealAdapter(platform); ok {
			chain = append(chain, ad)
		}
		if strings.TrimSpace(rsshubBase) != "" && competitorRsshubPlatforms[platform] {
			chain = append(chain, competitorAdapter{"rsshub", "opensource"})
		}
		row := map[string]any{"platform": platform}
		if len(chain) > 0 {
			names := make([]string, 0, len(chain))
			ch := make([]string, 0, len(chain))
			for _, a := range chain {
				names = append(names, a.Name)
				ch = append(ch, a.Name)
			}
			row["adapter"] = strings.Join(names, " → ")
			row["kind"] = chain[0].Kind
			row["chain"] = ch
			row["status"] = "server"
		} else {
			row["adapter"] = "mock-competitor"
			row["kind"] = "mock"
			row["chain"] = []string{}
			if pluginCollectable[platform] {
				row["status"] = "plugin"
			} else {
				row["status"] = "none"
			}
		}
		out = append(out, row)
	}
	return out
}

// AI 爬虫来访（轮16组3）：对位 lib/geo/ai-crawler.ts（AI_AGENTS 全表 18 条）
// 与 lib/geo/crawler-log.ts 的 crawlerSummary（近 30 天按 agent 聚合）。
// 口径冻结：token 与 robots.txt 同名；robots_token 不算爬虫不参 neverSeen。

type aiAgentDef struct {
	Token, Operator, Kind, Purpose string
}

var aiAgents = []aiAgentDef{
	{"GPTBot", "OpenAI", "crawler", "training"},
	{"OAI-SearchBot", "OpenAI", "crawler", "search"},
	{"ChatGPT-User", "OpenAI", "crawler", "user_fetch"},
	{"ClaudeBot", "Anthropic", "crawler", "training"},
	{"Claude-User", "Anthropic", "crawler", "user_fetch"},
	{"Claude-SearchBot", "Anthropic", "crawler", "search"},
	{"PerplexityBot", "Perplexity", "crawler", "search"},
	{"Perplexity-User", "Perplexity", "crawler", "user_fetch"},
	{"Google-Extended", "Google", "robots_token", "training"},
	{"Applebot-Extended", "Apple", "robots_token", "training"},
	{"bingbot", "Microsoft", "crawler", "search"},
	{"Baiduspider", "百度", "crawler", "search"},
	{"Googlebot", "Google", "crawler", "search"},
	{"Bytespider", "字节跳动", "crawler", "training"},
	{"CCBot", "Common Crawl", "crawler", "training"},
	{"Amazonbot", "Amazon", "crawler", "training"},
	{"meta-externalagent", "Meta", "crawler", "training"},
	{"Applebot", "Apple", "crawler", "search"},
}

var aiPurposeLabel = map[string]string{
	"training":   "拿去训练模型",
	"search":     "建检索索引（拦了就不可能被引用）",
	"user_fetch": "用户当场提问时实时取回这一页",
}

// 没有公开 UA 的国产引擎：如实列「我们不知道它们用什么名字抓」（AI_ENGINES_WITHOUT_PUBLIC_UA）。
var aiEnginesWithoutPublicUA = []map[string]string{
	{"engine": "腾讯元宝", "operator": "腾讯", "why": "未见腾讯公开披露元宝的独立爬虫 UA。域名与 robots 规则请以腾讯官方文档为准。"},
	{"engine": "DeepSeek", "operator": "深度求索", "why": "未见深度求索公开披露独立爬虫 UA。"},
	{"engine": "Kimi（月之暗面）", "operator": "月之暗面", "why": "未见月之暗面公开披露 Kimi 的独立爬虫 UA。"},
	{"engine": "智谱清言", "operator": "智谱", "why": "未见智谱公开披露独立爬虫 UA。"},
}

// crawlerSummaryFromRows 把近 30 天命中行聚合成 ops 健康板展示结构（TS 同口径）。
func crawlerSummaryFromRows(rows []store.CrawlerHitRow) map[string]any {
	byAgent := map[string]*map[string]any{}
	daysOf := map[string]map[string]bool{}
	for _, r := range rows {
		m, ok := byAgent[r.Agent]
		if !ok {
			mm := map[string]any{"agent": r.Agent, "purpose": r.Purpose, "hits": 0, "days": 0, "lastAt": r.LastAt}
			m = &mm
			byAgent[r.Agent] = m
			daysOf[r.Agent] = map[string]bool{}
		}
		(*m)["hits"] = (*m)["hits"].(int) + r.Count
		daysOf[r.Agent][r.Day] = true
		if r.LastAt.After((*m)["lastAt"].(time.Time)) {
			(*m)["lastAt"] = r.LastAt
		}
	}
	out := []map[string]any{}
	seen := map[string]bool{}
	for agent, m := range byAgent {
		seen[agent] = true
		rowsOut := *m
		rowsOut["days"] = len(daysOf[agent])
		rowsOut["purposeLabel"] = aiPurposeLabel[rowsOut["purpose"].(string)]
		if t, ok := rowsOut["lastAt"].(time.Time); ok {
			if t.IsZero() {
				rowsOut["lastAt"] = nil
			} else {
				rowsOut["lastAt"] = t.Format(time.RFC3339)
			}
		}
		out = append(out, rowsOut)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i]["hits"].(int) != out[j]["hits"].(int) {
			return out[i]["hits"].(int) > out[j]["hits"].(int)
		}
		return out[i]["agent"].(string) < out[j]["agent"].(string)
	})
	never := []string{}
	for _, a := range aiAgents {
		if a.Kind == "crawler" && !seen[a.Token] {
			never = append(never, a.Token)
		}
	}
	total := 0
	engineRows := []map[string]any{}
	for _, a := range aiAgents {
		engineRows = append(engineRows, map[string]any{
			"token": a.Token, "operator": a.Operator, "kind": a.Kind,
			"purpose": a.Purpose, "purposeLabel": aiPurposeLabel[a.Purpose],
			"seen": seen[a.Token],
		})
	}
	for _, m := range out {
		total += m["hits"].(int)
	}
	return map[string]any{
		"rows": out, "totalHits": total, "neverSeen": never,
		"engines":                engineRows,
		"enginesWithoutPublicUA": aiEnginesWithoutPublicUA,
		"version":                "2026-08-29", "nextReview": "2027-02-28", "retentionDays": 180,
		"windowDays": 30,
	}
}
