package agenttools

// 批3：原 20 个 Unavailable 全部换成真 Run。统一口径：
// - 能靠已组装通道（LLM/数据/采集/本机沙箱）做完的直接做完并落库；
// - 通道未组装时回 tool_unavailable + 具体缺什么（配置名/通道名），不再是笼统未迁。

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"iyunci.cn/beacon/internal/store"
)

// PublishMetric 是数据口径工具的统一行（由组装方从 PublishRecord/OwnPost 指标 JSON 解析后注入）。
type PublishMetric struct {
	ID, Title, Platform, Source string
	Views, Likes, Comments      int64
	PublishedHour               int // -1 未知
	CommentSamples              []string
}

var hookedSchemas = map[string]string{
	"collect_competitor":    `{"type":"object","properties":{"competitorId":{"type":"string","description":"竞对账号 ID"}},"required":["competitorId"]}`,
	"generate_topics":       `{"type":"object","properties":{"count":{"type":"integer","description":"生成条数，默认 6"},"focus":{"type":"string","description":"可选选题侧重方向"}}}`,
	"clip_url":              `{"type":"object","properties":{"url":{"type":"string","description":"要剪藏读取的 https 网页地址"}},"required":["url"]}`,
	"generate_image":        `{"type":"object","properties":{"prompt":{"type":"string","description":"封面或配图的详细画面描述"}},"required":["prompt"]}`,
	"run_advisor":           `{"type":"object","properties":{"brief":{"type":"string","description":"要请智囊团会诊的选题背景或草稿要点"}},"required":["brief"]}`,
	"dispatch_browser_task": `{"type":"object","properties":{"kind":{"type":"string","description":"任务类型: collect_competitor|collect_self_profile|collect_self_backend|open_and_read"},"platform":{"type":"string","description":"平台标识"},"competitorId":{"type":"string"},"url":{"type":"string"}},"required":["kind"]}`,
	"account_performance":   `{"type":"object","properties":{"days":{"type":"integer","description":"统计天数，默认 30"}}}`,
	"work_metrics":          `{"type":"object","properties":{"platform":{"type":"string","description":"可选按平台过滤"},"limit":{"type":"integer","description":"返回条数"}}}`,
	"list_comments":         `{"type":"object","properties":{"scope":{"type":"string","description":"own|rival"},"limit":{"type":"integer"}}}`,
	"genes_summary":         `{"type":"object","properties":{"platform":{"type":"string"}}}`,
	"algorithm_hint":        `{"type":"object","properties":{"platform":{"type":"string","description":"目标平台，如 douyin/xiaohongshu/wechat/bilibili"}},"required":["platform"]}`,
	"run_shell":             `{"type":"object","properties":{"command":{"type":"string","description":"要执行的命令"}},"required":["command"]}`,
	"read_file":             `{"type":"object","properties":{"path":{"type":"string","description":"工作目录内相对路径"}},"required":["path"]}`,
	"write_file":            `{"type":"object","properties":{"path":{"type":"string"},"content":{"type":"string"}},"required":["path","content"]}`,
	"list_dir":              `{"type":"object","properties":{"path":{"type":"string","description":"相对目录，默认 ."}}}`,
	"export_scrape_script":  `{"type":"object","properties":{"url":{"type":"string"},"fields":{"type":"string"}}}`,
	"browse_local":          `{"type":"object","properties":{"url":{"type":"string"}},"required":["url"]}`,
	"record_ai_citation":    `{"type":"object","properties":{"engine":{"type":"string"},"question":{"type":"string"},"sourceUrl":{"type":"string"}},"required":["engine","sourceUrl"]}`,
	"operate_browser":       `{"type":"object","properties":{"action":{"type":"string","description":"read|navigate|click|type|scroll|wait|done"},"url":{"type":"string"},"ref":{"type":"string"},"text":{"type":"string"}},"required":["action"]}`,
	"create_recipe":         `{"type":"object","properties":{"url":{"type":"string","description":"目标站点 https URL"},"origin":{"type":"string"},"name":{"type":"string"}}}`,
}

// hooked 与 Unavailable 同签名，最后一参 reason 用作通道未组装时的具体卡点说明。
func hooked(b Backend, name, label, action string, write, costly, contract bool, timeoutMs int, desc, reason string) Spec {
	schema := hookedSchemas[name]
	if schema == "" {
		schema = `{"type":"object","properties":{}}`
	}
	return spec(name, label, action, write, costly, contract, timeoutMs, desc, schema,
		func(ctx context.Context, tc Context, args map[string]any) (Result, error) {
			return runHooked(ctx, b, name, reason, tc, args)
		})
}

func unavailable(reason string) Result {
	return Result{OK: false, Error: "tool_unavailable: " + reason, Summary: "这个工具的通道还没组装好，已如实报错"}
}

func runHooked(ctx context.Context, b Backend, name, reason string, tc Context, args map[string]any) (Result, error) {
	switch name {
	// ── 采集/生成 5 ──
	case "collect_competitor":
		if b.Crawler == nil {
			return unavailable("竞对采集通道未组装：需平台抓取通道或浏览器插件转派（BEACON 采集通道待联调）；" + reason), nil
		}
		return b.Crawler(ctx, tc, Str(args, "competitorId"))
	case "generate_topics":
		if b.LLMComplete == nil {
			return unavailable("选题推荐未接 LLM 渠道：需 BEACON_DEFAULT_LLM_* 或租户 BYOK 渠道；" + reason), nil
		}
		hot, _ := b.Data.ListAgentHot(ctx, 20)
		var hb strings.Builder
		for _, h := range hot {
			hb.WriteString("- " + h.Title + "\n")
		}
		raw, err := b.LLMComplete(ctx, tc, "你是选题策划。只输出 JSON：{\"topics\":[{\"title\":\"\",\"angle\":\"\",\"totalScore\":0}]}，给 6 条不编造热度。",
			"热点：\n"+hb.String())
		if err != nil {
			return fail("选题生成失败：%v", err), nil
		}
		topics := parseTopics(raw)
		if len(topics) == 0 {
			return fail("模型没生成可用选题"), nil
		}
		created, err := b.Data.CreateAgentTopics(ctx, tc.AccountID, topics)
		if err != nil {
			return fail("%v", err), nil
		}
		return Result{OK: true, Data: map[string]any{"created": len(created)}, Summary: fmt.Sprintf("已生成并落库 %d 条选题", len(created))}, nil
	case "clip_url":
		if b.ClipURL == nil {
			return unavailable("剪藏抓取通道未组装：需网页抓取+AI 摘要通道（待联调）；" + reason), nil
		}
		return b.ClipURL(ctx, tc, Str(args, "url"))
	case "generate_image":
		if b.ImageGen == nil {
			return unavailable("出图引擎未组装：需 BEACON_IMAGE_LLM_* 或租户豆包 BYOK 渠道；" + reason), nil
		}
		return b.ImageGen(ctx, tc, Str(args, "prompt"))
	case "run_advisor":
		if b.LLMComplete == nil {
			return unavailable("选题会诊未接 LLM 渠道：需 BEACON_DEFAULT_LLM_* 或租户 BYOK 渠道；" + reason), nil
		}
		out, err := b.LLMComplete(ctx, tc, "你是选题会诊主持人。综合热点与账号定位，给出 3 个选题方向、各自切入角与风险。只输出结论正文。",
			Str(args, "brief"))
		if err != nil {
			return fail("会诊失败：%v", err), nil
		}
		return Result{OK: true, Summary: out}, nil
	// ── 浏览器派发 1 ──
	case "dispatch_browser_task":
		if b.BrowserDispatch == nil {
			return unavailable("浏览器任务派发后叫醒链未组装：需 BrowserTask 回执→wake 通道（批5联调）；" + reason), nil
		}
		return b.BrowserDispatch(ctx, tc, args)
	// ── 数据口径 5 ──
	case "account_performance", "work_metrics", "list_comments", "genes_summary", "algorithm_hint":
		return runMetricTool(ctx, b, name, tc, args)
	// ── 本机执行 9 ──
	case "run_shell", "read_file", "write_file", "list_dir", "export_scrape_script", "browse_local", "record_ai_citation", "operate_browser", "create_recipe":
		return runLocalTool(ctx, b, name, reason, tc, args)
	}
	return unavailable(reason), nil
}

func parseTopics(raw string) []store.AgentTopicRow {
	t := strings.TrimSpace(raw)
	if i, j := strings.Index(t, "{"), strings.LastIndex(t, "}"); i >= 0 && j > i {
		t = t[i : j+1]
	}
	var parsed struct {
		Topics []struct {
			Title      string  `json:"title"`
			Angle      string  `json:"angle"`
			TotalScore float64 `json:"totalScore"`
		} `json:"topics"`
	}
	if err := json.Unmarshal([]byte(t), &parsed); err != nil {
		return nil
	}
	var out []store.AgentTopicRow
	for _, tp := range parsed.Topics {
		if strings.TrimSpace(tp.Title) != "" {
			out = append(out, store.AgentTopicRow{Title: tp.Title, Angle: tp.Angle, TotalScore: tp.TotalScore, State: "recommended"})
		}
	}
	return out
}

// ── 数据口径 ──

func runMetricTool(ctx context.Context, b Backend, name string, tc Context, args map[string]any) (Result, error) {
	if b.Metrics == nil {
		return unavailable("作品指标数据源未组装：需发布回流数据面（PublishRecord/OwnPost 指标同步，待联调）"), nil
	}
	rows, err := b.Metrics(ctx, tc)
	if err != nil {
		return fail("%v", err), nil
	}
	switch name {
	case "account_performance":
		var views, likes, comments int64
		for _, r := range rows {
			views += r.Views
			likes += r.Likes
			comments += r.Comments
		}
		return Result{OK: true, Data: map[string]any{"count": len(rows), "views": views, "likes": likes, "comments": comments},
			Summary: fmt.Sprintf("近 %d 条作品：播放 %d、点赞 %d、评论 %d", len(rows), views, likes, comments)}, nil
	case "work_metrics":
		id := Str(args, "publishId")
		for _, r := range rows {
			if r.ID == id {
				return Result{OK: true, Data: r, Summary: fmt.Sprintf("《%s》播放 %d、点赞 %d、评论 %d", r.Title, r.Views, r.Likes, r.Comments)}, nil
			}
		}
		return fail("找不到这条作品"), nil
	case "list_comments":
		var samples []string
		total := int64(0)
		for _, r := range rows {
			total += r.Comments
			samples = append(samples, r.CommentSamples...)
		}
		if len(samples) > 10 {
			samples = samples[:10]
		}
		return Result{OK: true, Data: map[string]any{"total": total, "samples": samples},
			Summary: fmt.Sprintf("共 %d 条评论，例句 %d 条", total, len(samples))}, nil
	case "genes_summary":
		type agg struct{ n, win int }
		bySrc := map[string]*agg{}
		var totalViews int64
		for _, r := range rows {
			totalViews += r.Views
		}
		avg := float64(0)
		if len(rows) > 0 {
			avg = float64(totalViews) / float64(len(rows))
		}
		for _, r := range rows {
			a := bySrc[r.Source]
			if a == nil {
				a = &agg{}
				bySrc[r.Source] = a
			}
			a.n++
			if float64(r.Views) >= avg {
				a.win++
			}
		}
		var parts []string
		for src, a := range bySrc {
			parts = append(parts, fmt.Sprintf("%s：%d 条、胜率 %.0f%%", src, a.n, float64(a.win)*100/float64(a.n)))
		}
		sort.Strings(parts)
		return Result{OK: true, Summary: "爆款基因（按来源胜率）：" + strings.Join(parts, "；")}, nil
	case "algorithm_hint":
		platform := Str(args, "platform")
		var views int64
		n := 0
		for _, r := range rows {
			if platform == "" || r.Platform == platform {
				views += r.Views
				n++
			}
		}
		if n == 0 {
			return fail("该平台暂无作品数据可诊断"), nil
		}
		avg := views / int64(n)
		hint := "bad：平均播放偏低，先改开头钩子与标题信息量"
		if avg >= 10000 {
			hint = "good：平均播放健康，保持选题与节奏，放大胜率最高的来源"
		} else if avg >= 1000 {
			hint = "warn：平均播放中等，优先复刻高播放作品的结构与发布时间"
		}
		return Result{OK: true, Data: map[string]any{"platform": platform, "sample": n, "avgViews": avg},
			Summary: fmt.Sprintf("%s 诊断 %s（样本 %d 条，均播 %d）", platform, hint, n, avg)}, nil
	}
	return unavailable(name), nil
}

// ── 本机执行 ──

func runLocalTool(ctx context.Context, b Backend, name, reason string, tc Context, args map[string]any) (Result, error) {
	l := b.Local
	failGate := func(err error) (Result, error) { return unavailable(err.Error()), nil }
	switch name {
	case "run_shell":
		out, err := l.RunShell(ctx, Str(args, "command"))
		if err != nil {
			return failGate(err)
		}
		return Result{OK: true, Summary: out}, nil
	case "read_file":
		out, err := l.ReadFile(ctx, Str(args, "path"))
		if err != nil {
			return failGate(err)
		}
		return Result{OK: true, Summary: out}, nil
	case "write_file":
		out, err := l.WriteFile(ctx, Str(args, "path"), Str(args, "content"))
		if err != nil {
			return failGate(err)
		}
		return Result{OK: true, Summary: out}, nil
	case "list_dir":
		out, err := l.ListDir(ctx, Str(args, "path"))
		if err != nil {
			return failGate(err)
		}
		return Result{OK: true, Summary: out}, nil
	case "export_scrape_script":
		content := Str(args, "content")
		if content == "" {
			content = Str(args, "script")
		}
		out, err := l.WriteFile(ctx, Str(args, "path"), content)
		if err != nil {
			return failGate(err)
		}
		return Result{OK: true, Summary: out}, nil
	case "browse_local":
		out, err := l.Browse(ctx, "browse", Str(args, "url"), "")
		if err != nil {
			return failGate(err)
		}
		return Result{OK: true, Summary: out}, nil
	case "record_ai_citation":
		out, err := l.Browse(ctx, "citation", Str(args, "url"), Str(args, "question"))
		if err != nil {
			return failGate(err)
		}
		return Result{OK: true, Summary: out}, nil
	case "operate_browser":
		if b.OpSessions != nil {
			return runOperateRelay(ctx, b, tc, args)
		}
		out, err := l.Browse(ctx, "operate", Str(args, "url"), Str(args, "instruction"))
		if err != nil {
			return failGate(err)
		}
		return Result{OK: true, Summary: out}, nil
	case "create_recipe":
		if b.RecipeVet == nil {
			return unavailable("建配方前站点合规核查未组装：需 vetOrigin（黑名单+robots 真读）外呼通道（待联调）；" + reason), nil
		}
		return b.RecipeVet(ctx, tc, args)
	}
	return unavailable(reason), nil
}
