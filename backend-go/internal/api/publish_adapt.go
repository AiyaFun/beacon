package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

type platformCoverSpec struct {
	Ratio  string `json:"ratio"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Format string `json:"format"`
	Label  string `json:"label"`
}

type platformAdaptSpec struct {
	DefaultStyle string
	StyleGuide   string
	TagLimit     int
	Cover        platformCoverSpec
}

var platformAdaptSpecs = map[string]platformAdaptSpec{
	"wechat": {
		DefaultStyle: "深度长文体",
		StyleGuide:   "适合微信公众号：标题有洞察力（18-28字）；正文结构清晰，带小标题与首段导语，段间留白舒适，文末加一句关注/在看引导；生成 3-5 个合集/话题标签。",
		TagLimit:     5,
		Cover:        platformCoverSpec{Ratio: "2.35:1", Width: 900, Height: 383, Format: "jpg", Label: "公众号头图 900×383"},
	},
	"xiaohongshu": {
		DefaultStyle: "小红书种草/干货清单体",
		StyleGuide:   "适合小红书：标题 ≤20 字，带 1-2 个精准 emoji 与强痛点/情绪钩子；正文短句分段、多用要点清单与真实分享口吻，结尾附互动提问；生成 6-8 个高搜索流量标签（不带#号，纯词条），并给一条引导评论的首评话术。",
		TagLimit:     8,
		Cover:        platformCoverSpec{Ratio: "3:4", Width: 1080, Height: 1440, Format: "jpg", Label: "小红书竖版 1080×1440"},
	},
	"douyin": {
		DefaultStyle: "短视频强钩子口播体",
		StyleGuide:   "适合抖音：标题强悬念/反常识（≤30字）；正文前 2 句为黄金 3 秒钩子，整体口语化短句、节奏明快，结尾带点赞收藏评论引导；生成 4-5 个热门话题标签与一条置顶首评。",
		TagLimit:     5,
		Cover:        platformCoverSpec{Ratio: "9:16", Width: 1080, Height: 1920, Format: "jpg", Label: "抖音竖屏 1080×1920"},
	},
	"shipinhao": {
		DefaultStyle: "朋友圈熟人分享体",
		StyleGuide:   "适合微信视频号：标题真诚克制不过度标题党；正文温暖有共鸣、适合熟人社交转发，结尾自然引导转发给有需要的朋友；生成 3-5 个标签。",
		TagLimit:     5,
		Cover:        platformCoverSpec{Ratio: "3:4", Width: 1080, Height: 1440, Format: "jpg", Label: "视频号竖版 1080×1440"},
	},
	"zhihu": {
		DefaultStyle: "专业理性洞察体",
		StyleGuide:   "适合知乎：标题偏向问题或深度结论；正文结论前置、逻辑严密、去营销感、多用分点论证与实操细节；生成 3-5 个知乎话题标签。",
		TagLimit:     5,
		Cover:        platformCoverSpec{Ratio: "16:9", Width: 1280, Height: 720, Format: "jpg", Label: "知乎横版 1280×720"},
	},
	"bilibili": {
		DefaultStyle: "B站轻快干货体",
		StyleGuide:   "适合B站：标题有趣味/信息密度高；正文语气自然轻快、分点清晰、适当互动，结尾带一键三连提示；生成 5-8 个分区标签与一条置顶评论。",
		TagLimit:     8,
		Cover:        platformCoverSpec{Ratio: "16:9", Width: 1280, Height: 720, Format: "jpg", Label: "B站横版 1280×720"},
	},
	"toutiao": {
		DefaultStyle: "头条资讯痛点体",
		StyleGuide:   "适合今日头条：标题直击大众痛点与信息增量（20-30字）；正文节奏紧凑、小标题明确、可读性强；生成 3-5 个关键词标签。",
		TagLimit:     5,
		Cover:        platformCoverSpec{Ratio: "16:9", Width: 1280, Height: 720, Format: "jpg", Label: "头条横版 1280×720"},
	},
	"baijiahao": {
		DefaultStyle: "百度搜索科普体",
		StyleGuide:   "适合百家号：标题包含核心搜索关键词；正文结构工整、信息完整、适合搜索阅读；生成 3-5 个搜索关键词标签。",
		TagLimit:     5,
		Cover:        platformCoverSpec{Ratio: "16:9", Width: 1280, Height: 720, Format: "jpg", Label: "百家号横版 1280×720"},
	},
	"weibo": {
		DefaultStyle: "微博短平快热议体",
		StyleGuide:   "适合微博：正文严格控制在 120 字以内，提炼最尖锐的一个核心观点 + 一句互动提问；生成 2-3 个热议话题标签。",
		TagLimit:     3,
		Cover:        platformCoverSpec{Ratio: "1:1", Width: 1080, Height: 1080, Format: "jpg", Label: "微博方图 1080×1080"},
	},
	"kuaishou": {
		DefaultStyle: "快手接地气口语体",
		StyleGuide:   "适合快手：标题直白实在；正文接地气、少术语、重实操结果；生成 3-5 个标签。",
		TagLimit:     5,
		Cover:        platformCoverSpec{Ratio: "3:4", Width: 1080, Height: 1440, Format: "jpg", Label: "快手竖版 1080×1440"},
	},
	"x": {
		DefaultStyle: "X 精炼观点体",
		StyleGuide:   "适合 X (Twitter)：凝练核心洞见（适合单条或 Thread 首条，简短有力）；生成 2-3 个英文或双语 hashtag 标签。",
		TagLimit:     3,
		Cover:        platformCoverSpec{Ratio: "16:9", Width: 1200, Height: 675, Format: "jpg", Label: "X 横图 1200×675"},
	},
	"youtube": {
		DefaultStyle: "YouTube 简介结构化体",
		StyleGuide:   "适合 YouTube：标题含高点击关键词；正文含核心摘要、章节要点与订阅引导；生成 5-8 个搜索标签。",
		TagLimit:     8,
		Cover:        platformCoverSpec{Ratio: "16:9", Width: 1280, Height: 720, Format: "jpg", Label: "YouTube 缩略图 1280×720"},
	},
	"tiktok": {
		DefaultStyle: "TikTok 节奏钩子体",
		StyleGuide:   "适合 TikTok：简短钩子标题 + 轻快短文案；生成 4-6 个趋势标签。",
		TagLimit:     6,
		Cover:        platformCoverSpec{Ratio: "9:16", Width: 1080, Height: 1920, Format: "jpg", Label: "TikTok 竖屏 1080×1920"},
	},
}

func adaptSpecOf(platform string) platformAdaptSpec {
	if sp, ok := platformAdaptSpecs[platform]; ok {
		return sp
	}
	return platformAdaptSpec{
		DefaultStyle: "通用平台适配",
		StyleGuide:   "保持原意，优化标题吸引力与段落节奏，并提取 3-5 个精准标签。",
		TagLimit:     5,
		Cover:        platformCoverSpec{Ratio: "16:9", Width: 1280, Height: 720, Format: "jpg", Label: "通用横图 1280×720"},
	}
}

type adaptedPlatformItem struct {
	Platform      string            `json:"platform"`
	PlatformLabel string            `json:"platformLabel"`
	Style         string            `json:"style"`
	Title         string            `json:"title"`
	Content       string            `json:"content"`
	Tags          []string          `json:"tags"`
	FirstComment  string            `json:"firstComment"`
	CoverSpec     platformCoverSpec `json:"coverSpec"`
	Mocked        bool              `json:"mocked"`
}

func cleanAdaptTags(raw []string, limit int) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, t := range raw {
		t = strings.TrimSpace(strings.Trim(t, "#＃"))
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

func fallbackAdaptPlatform(platform, title, content, style string, baseTags []string) adaptedPlatformItem {
	sp := adaptSpecOf(platform)
	if strings.TrimSpace(style) == "" {
		style = sp.DefaultStyle
	}
	t := strings.TrimSpace(title)
	c := strings.TrimSpace(content)
	tags := cleanAdaptTags(baseTags, sp.TagLimit)
	if len(tags) == 0 {
		tags = cleanAdaptTags([]string{platformNameOf(platform), "干货分享", "实战经验"}, sp.TagLimit)
	}
	firstComment := ""
	switch platform {
	case "xiaohongshu":
		if len([]rune(t)) > 20 {
			t = string([]rune(t)[:19]) + "…"
		}
		if !strings.HasPrefix(t, "✨") && !strings.HasPrefix(t, "💡") {
			t = "💡 " + t
		}
		firstComment = "整理了这份完整清单，有具体问题欢迎评论区留言，我逐条回复～"
	case "weibo":
		rr := []rune(c)
		if len(rr) > 115 {
			c = string(rr[:115]) + "…"
		}
	case "douyin":
		firstComment = "你遇到过类似情况吗？评论区聊聊你的做法👇"
	case "bilibili":
		firstComment = "觉得有帮助的话别忘了一键三连，后续继续拆解更多实战细节！"
	}
	return adaptedPlatformItem{
		Platform:      platform,
		PlatformLabel: platformNameOf(platform),
		Style:         style,
		Title:         t,
		Content:       c,
		Tags:          tags,
		FirstComment:  firstComment,
		CoverSpec:     sp.Cover,
		Mocked:        true,
	}
}

// publishAdapt POST /api/app/publish/adapt
// 一稿多发：按目标平台规范与风格要求并行生成差异化标题、正文、标签与首评。
func (a *App) publishAdapt(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.publishGuard(w, r)
	if !ok {
		return
	}
	var body struct {
		DraftID    string            `json:"draftId"`
		Title      string            `json:"title"`
		Content    string            `json:"content"`
		Platforms  []string          `json:"platforms"`
		StyleHints map[string]string `json:"styleHints"`
		BaseTags   []string          `json:"baseTags"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "参数格式不对"})
		return
	}
	title := strings.TrimSpace(body.Title)
	content := strings.TrimSpace(body.Content)
	if (title == "" || content == "") && body.DraftID != "" {
		if ws, ok := a.Store.(store.PublishWriteStore); ok {
			if d, err := ws.DraftForPlan(r.Context(), s.AccountID, body.DraftID); err == nil && d != nil {
				if title == "" {
					title = d.Title
				}
				if content == "" {
					content = d.Content
				}
			}
		}
	}
	if content == "" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "请先提供正文内容或选择一篇有正文的草稿"})
		return
	}
	seen := map[string]bool{}
	plats := []string{}
	for _, p := range body.Platforms {
		p = strings.TrimSpace(p)
		if p != "" && !seen[p] {
			seen[p] = true
			plats = append(plats, p)
		}
	}
	if len(plats) == 0 {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "请至少选择一个目标平台"})
		return
	}
	if len(plats) > 10 {
		plats = plats[:10]
	}

	// 限制原文长度以控制 token 成本
	srcRunes := []rune(content)
	clippedContent := content
	if len(srcRunes) > 3500 {
		clippedContent = string(srcRunes[:3500]) + "\n...(后略)"
	}

	results := make([]adaptedPlatformItem, len(plats))
	memCtx, memCount := a.buildCreatorMemoryContext(r.Context(), s.WorkspaceID, s.AccountID)
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup

	for i, plat := range plats {
		wg.Add(1)
		go func(idx int, p string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			sp := adaptSpecOf(p)
			style := strings.TrimSpace(body.StyleHints[p])
			if style == "" {
				style = sp.DefaultStyle
			}
			sys := "你是多平台内容运营主编。请把给定母稿改写成目标平台的专属发布版本，严格遵守创作者人设与长期偏好记忆，严格返回合法 JSON，不要输出多余说明。JSON 结构：{\"title\":\"平台专属标题\",\"content\":\"平台专属正文\",\"tags\":[\"标签1\",\"标签2\"],\"firstComment\":\"可选的置顶首评引导语\"}"
			usr := fmt.Sprintf(
				"目标平台：%s (%s)\n期望风格：%s\n平台规范：%s\n参考标签：%s\n%s\n母稿标题：%s\n母稿正文：\n%s\n\n要求：保留核心事实与观点，不要编造虚假数据；针对目标平台调整标题钩子、段落节奏、口吻与 CTA；严格落实创作者人设与长期记忆中的口吻和禁忌；tags 数组返回不超过 %d 个纯词条（不带 #）。",
				platformNameOf(p), p, style, sp.StyleGuide, strings.Join(body.BaseTags, "、"), memCtx, title, clippedContent, sp.TagLimit,
			)
			raw, mocked, called := a.personaLLMComplete(r, s, "generation", sys, usr, 0.7)
			if !called || strings.TrimSpace(raw) == "" {
				results[idx] = fallbackAdaptPlatform(p, title, content, style, body.BaseTags)
				return
			}
			var parsed struct {
				Title        string   `json:"title"`
				Content      string   `json:"content"`
				Tags         []string `json:"tags"`
				FirstComment string   `json:"firstComment"`
			}
			if err := json.Unmarshal([]byte(stripJSONFence(raw)), &parsed); err != nil || strings.TrimSpace(parsed.Content) == "" {
				results[idx] = fallbackAdaptPlatform(p, title, content, style, body.BaseTags)
				return
			}
			finalTitle := strings.TrimSpace(parsed.Title)
			if finalTitle == "" {
				finalTitle = title
			}
			tags := cleanAdaptTags(append(parsed.Tags, body.BaseTags...), sp.TagLimit)
			results[idx] = adaptedPlatformItem{
				Platform:      p,
				PlatformLabel: platformNameOf(p),
				Style:         style,
				Title:         finalTitle,
				Content:       strings.TrimSpace(parsed.Content),
				Tags:          tags,
				FirstComment:  strings.TrimSpace(parsed.FirstComment),
				CoverSpec:     sp.Cover,
				Mocked:        mocked,
			}
		}(i, plat)
	}
	wg.Wait()

	httpx.JSON(w, 200, map[string]any{"ok": true, "items": results, "usedMemories": memCount})
}
