package api

// 批续2-A：agent 工具五通道生产组装（原 nil 闸门 → 可联调真路径）。
// collect/dispatch 走 BrowserTask 队列（真入队、等执行器领，不假装已采）；
// clip 真抓 URL+LLM 摘要；image 真调出图引擎（回字节数，不假装已存资产）；
// recipe 只做静态合规核查（robots/黑名单真读在失败时明确报错，不假装已真跑配方）。

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"

	"iyunci.cn/beacon/internal/agenttools"
	"iyunci.cn/beacon/internal/executor"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
	"iyunci.cn/beacon/internal/webfetch"
)

func (a *App) assembleAgentChannels(backend *agenttools.Backend, p *store.APIPrincipal) {
	creator, hasCreator := a.Store.(browserTaskCreator)
	// collect_competitor / dispatch_browser_task：真入队
	if hasCreator {
		backend.Crawler = func(c context.Context, tc agenttools.Context, competitorID string) (agenttools.Result, error) {
			hasCollector := false
			if backend.HasCollector != nil {
				if has, err := backend.HasCollector(c, tc.WorkspaceID); err == nil && has {
					hasCollector = true
				}
			}
			// 无插件时：直接通过服务端直接采集，绝不让用户在 pending 里干等
			if !hasCollector {
				posts, err := a.crawlSingleCompetitorDirect(c, tc.WorkspaceID, competitorID)
				if err == nil {
					return agenttools.Result{
						OK:      true,
						Summary: fmt.Sprintf("已通过服务端直接采集对标账号（获取 %d 条作品），无需依赖浏览器插件", posts),
						Data:    map[string]any{"direct": true, "posts": posts, "status": "done"},
					}, nil
				}
			}
			id, reused, err := creator.CreateBrowserTask(c, tc.WorkspaceID, "collect_competitor", map[string]any{"competitorId": competitorID}, "agent")
			if err != nil {
				return agenttools.Result{}, err
			}
			if reused != "" {
				return agenttools.Result{OK: true, Summary: "刚采过同一个竞对，复用上次结果：" + reused, Data: map[string]any{"taskId": id, "reused": true}}, nil
			}
			return agenttools.Result{OK: true, Summary: "已排队采集（任务 " + id + "），等浏览器执行器在线领走后回填", Data: map[string]any{"taskId": id, "status": "pending"}}, nil
		}
		backend.BrowserDispatch = func(c context.Context, tc agenttools.Context, args map[string]any) (agenttools.Result, error) {
			kind := agenttools.Str(args, "kind")
			if !BrowserKinds[kind] {
				return agenttools.Result{OK: false, Summary: "kind 不在白名单"}, nil
			}
			payload := map[string]any{}
			for k, v := range args {
				if k != "kind" {
					payload[k] = v
				}
			}
			id, reused, err := creator.CreateBrowserTask(c, tc.WorkspaceID, kind, payload, "agent")
			if err != nil {
				return agenttools.Result{}, err
			}
			if reused != "" {
				return agenttools.Result{OK: true, Summary: "刚做过同一个活，复用上次结果", Data: map[string]any{"taskId": id, "reused": true}}, nil
			}
			return agenttools.Result{OK: true, Summary: "已排队（任务 " + id + "），等执行器领走", Data: map[string]any{"taskId": id, "status": "pending"}}, nil
		}
	}
	// clip_url：经 webfetch.SafeFetch 防 SSRF 真抓取 + 有 LLM 时摘要 + 落库 InspirationItem
	backend.ClipURL = func(c context.Context, tc agenttools.Context, rawURL string) (agenttools.Result, error) {
		text, finalURL, err := fetchURLText(c, rawURL)
		if err != nil {
			return agenttools.Result{OK: false, Summary: err.Error()}, nil
		}
		summary := ""
		if backend.LLMComplete != nil {
			if sum, serr := backend.LLMComplete(c, tc, "你是剪藏摘要助手。用 3 句中文概括正文要点，不编造。", text); serr == nil && sum != "" {
				summary = sum
			}
		}
		if summary == "" {
			excerpt := text
			if rr := []rune(excerpt); len(rr) > 800 {
				excerpt = string(rr[:800])
			}
			summary = excerpt
		}
		var clipID string
		if ms, ok := a.Store.(store.MediaPagesStore); ok && tc.WorkspaceID != "" {
			title := truncRunes(summary, 48)
			if title == "" {
				title = finalURL
			}
			u := finalURL
			sumPtr := truncRunes(summary, 300)
			if id, _, cerr := ms.ClipUpsert(c, store.ClipUpsertInput{
				WorkspaceID: tc.WorkspaceID,
				Title:       title,
				URL:         &u,
				Platform:    platformOfLink(finalURL).Key,
				Content:     truncRunes(text, clipMaxStoreChars),
				Summary:     &sumPtr,
				PointsJSON:  "[]",
			}); cerr == nil {
				clipID = id
			}
		}
		data := map[string]any{"url": finalURL, "chars": len([]rune(text))}
		if clipID != "" {
			data["clipId"] = clipID
		}
		return agenttools.Result{OK: true, Summary: summary, Data: data}, nil
	}
	// generate_image：env 出图渠道或租户豆包 BYOK（与 imageEngineFor 同口径，不经 HTTP 响应对象）
	backend.ImageGen = func(c context.Context, tc agenttools.Context, prompt string) (agenttools.Result, error) {
		var client *llm.ImageClient
		if key := os.Getenv("BEACON_IMAGE_LLM_API_KEY"); key != "" {
			base := os.Getenv("BEACON_IMAGE_LLM_BASE_URL")
			if base == "" {
				base = "https://ark.cn-beijing.volces.com/api/v3"
			}
			model := os.Getenv("BEACON_IMAGE_LLM_MODEL")
			if model == "" {
				model = "doubao-seedream-4-0-250828"
			}
			client = &llm.ImageClient{Name: "image-env", Model: model, BaseURL: base, APIKey: key}
		} else if ch, ok := a.doubaoChannel(c, &store.Session{TenantID: tc.TenantID}); ok {
			client = &llm.ImageClient{Name: "image-byok", Model: "doubao-seedream-4-0-250828", BaseURL: ch.base, APIKey: ch.key}
		}
		if client == nil {
			return agenttools.Result{OK: false, Summary: "出图引擎未组装：需 BEACON_IMAGE_LLM_API_KEY/BEACON_IMAGE_LLM_BASE_URL/BEACON_IMAGE_LLM_MODEL 或租户豆包 BYOK 渠道"}, nil
		}
		b, mime, err := client.Generate(c, prompt, "")
		if err != nil {
			return agenttools.Result{OK: false, Summary: "出图失败：" + err.Error()}, nil
		}
		return agenttools.Result{OK: true, Summary: fmt.Sprintf("已生成图片 %d 字节（%s）；资产落库需经 studio illustrations 通道，本工具只回生成结果", len(b), mime), Data: map[string]any{"bytes": len(b), "mime": mime}}, nil
	}
	// create_recipe 静态核查：URL 形状 + robots.txt 真读（读不到明确报错）
	backend.RecipeVet = func(c context.Context, tc agenttools.Context, args map[string]any) (agenttools.Result, error) {
		raw := agenttools.Str(args, "url")
		if raw == "" {
			raw = agenttools.Str(args, "origin")
		}
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return agenttools.Result{OK: false, Summary: "配方来源必须是 https URL"}, nil
		}
		robotsPage, err := webfetch.SafeFetch(c, u.Scheme+"://"+u.Host+"/robots.txt", false)
		if err != nil {
			return agenttools.Result{OK: false, Summary: "robots.txt 读取失败，无法完成合规核查：" + err.Error()}, nil
		}
		if strings.Contains(strings.ToLower(robotsPage.Text), "disallow: /") && !executor.IsReadAllowed(raw) {
			return agenttools.Result{OK: false, Summary: "该站 robots 全站禁止且不在读网页白名单，拒绝建配方"}, nil
		}
		return agenttools.Result{OK: true, Summary: "静态合规核查通过（robots 已读）；配方真跑校准需本机 CDP 执行体，本步不假装已采集", Data: map[string]any{"host": u.Host}}, nil
	}
}

// fetchURLText 经 webfetch.SafeFetch 防 SSRF 真抓正文文本（去标签粗清洗；上限 2MB / 10s）。
func fetchURLText(ctx context.Context, rawURL string) (string, string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", "", fmt.Errorf("只支持 https 网址")
	}
	page, err := webfetch.SafeFetch(ctx, u.String(), true)
	if err != nil {
		return "", "", err
	}
	text := stripHTML(page.Text)
	if len([]rune(text)) > 12000 {
		text = string([]rune(text)[:12000])
	}
	finalURL := u.String()
	if page.FinalURL != nil {
		finalURL = page.FinalURL.String()
	}
	return text, finalURL, nil
}

func stripHTML(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
