package api

// 方舟视频理解（轮18）：对位 app/api/video/analyze/route.ts + lib/video/analyze.ts。
// SSE 而非普通 JSON：视频推理分钟级，心跳防 nginx 读超时掐断（口径见 TS 文件头）。
// 三档（video/cover/text）产出结构与落库共用；video 只走租户豆包 BYOK（TS llmVideo 口径，
// 平台不垫付）；cover 走 env 视觉渠道；text 走租户网关且 mocked/degraded 一律当失败。
// 绝不降级假分析：无渠道如实闸门（会话端 501、SSE 内 failed），不真调付费渠道做验证。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
	"iyunci.cn/beacon/internal/studio"
)

type videoParams struct {
	Mode         string
	Source       string // video 档：直链或 data: 内联源；空 = 无视频
	SourceBytes  int
	CoverDataURI string
	Text         string
	Transcript   []studio.TranscriptLine
	TranscriptIn bool // 原始入参是否带 transcript 数组（checked，不许用清洗后反推）
	Metrics      map[string]float64
	MetricOrder  []string
	Title        string
	OriginURL    string
	RivalName    string
	Note         string
	FPS          *float64
}

type videoResult struct {
	OK       bool     `json:"ok"`
	ID       string   `json:"id,omitempty"`
	Title    string   `json:"title,omitempty"`
	Summary  string   `json:"summary,omitempty"`
	Points   []string `json:"points,omitempty"`
	Analysis string   `json:"analysis,omitempty"`
	Report   string   `json:"report,omitempty"`
	Model    string   `json:"model,omitempty"`
	Channel  string   `json:"channel,omitempty"`
	Error    string   `json:"error,omitempty"`
}

type videoCall struct {
	Channel string
	System  string
	Facts   string
	Source  string
	Cover   string
	FPS     *float64
}

// videoCallOverride 测试注入假上游（生产恒 nil）；返回模型原文与模型名。
var videoCallOverride func(ctx context.Context, in videoCall) (string, string, error)

var errVideoNoChannel = errors.New(studio.VideoNotConfigured)

// runVideoChannel 三档分发（失败语义逐档对 TS runChannel）。
func (a *App) runVideoChannel(r *http.Request, sess *store.Session, in videoCall) (string, string, error) {
	if videoCallOverride != nil {
		return videoCallOverride(r.Context(), in)
	}
	switch in.Channel {
	case "video":
		client, ok := a.arkVideoChannel(r.Context(), sess)
		if !ok {
			return "", "", errVideoNoChannel
		}
		text, err := client.AnalyzeVideo(context.WithoutCancel(r.Context()), in.System, in.Facts, in.Source, studio.ClampFps(in.FPS))
		if err != nil {
			return "", "", err
		}
		return text, client.Model, nil
	case "cover":
		vc := visionClientFromEnv()
		if vc == nil {
			// 轮20-3 组装：TS llmVision 在无 env 视觉时回落租户 ChatGPT 订阅看图（限订阅形态）。
			// 已组装 Codex Responses 通道（信封解密/刷新/input_image/byok 记账）；信封读不出或
			// 调用失败一律如实报错，绝不降级假分析。合成验证走假服务器，生产不拿真令牌试错。
			if a.chatgptSubscriptionCapable() {
				client, found, cerr := a.chatgptVisionClient(r.Context(), sess)
				if cerr != nil {
					return "", "", cerr
				}
				if found {
					res, err := client.CompleteVision(r.Context(), in.System, in.Facts, in.Cover, true)
					if err != nil {
						return "", "", err
					}
					a.recordChatgptVisionUsage(r.Context(), sess, res)
					return res.Text, res.Model, nil
				}
				return "", "", errors.New("未配置视觉模型（在服务端设置 BEACON_VISION_LLM_MODEL，或到「接入与密钥」接入 ChatGPT 订阅，看图会自动走它）")
			}
			return "", "", errors.New("未配置视觉模型（需在服务端设置 BEACON_VISION_LLM_MODEL）")
		}
		res, err := vc.CompleteFull(r.Context(), llm.Request{Fn: "vision", Temperature: 0.3, JSON: true,
			Messages: []llm.Message{{Role: "system", Content: in.System}, {Role: "user", Content: in.Facts, Images: []string{in.Cover}}}})
		if err != nil {
			return "", "", err
		}
		return res.Text, res.Model, nil
	default: // text
		if llmUpstreamOverride != nil {
			t, err := llmUpstreamOverride.Complete(r.Context(), llm.Request{Fn: "generation", Temperature: 0.3, JSON: true,
				Messages: []llm.Message{{Role: "system", Content: in.System}, {Role: "user", Content: in.Facts}}})
			if err != nil {
				return "", "", errors.New("AI 服务当前不可用，这次没有生成真实拆解（不给你存示例内容）。稍后再试。")
			}
			return t, "upstream", nil
		}
		gw, res, ok := a.gatewayParts(r.Context(), sess)
		if !ok {
			return "", "", errors.New("AI 服务当前不可用，这次没有生成真实拆解（不给你存示例内容）。稍后再试。")
		}
		out, err := gw.Complete(r.Context(), sess.TenantID, res, llm.Request{Fn: "generation", Temperature: 0.3, JSON: true,
			Messages: []llm.Message{{Role: "system", Content: in.System}, {Role: "user", Content: in.Facts}}}, "")
		if err != nil || out.Mocked || out.Degraded {
			return "", "", errors.New("AI 服务当前不可用，这次没有生成真实拆解（不给你存示例内容）。稍后再试。")
		}
		return out.Text, out.Model, nil
	}
}

// visionClientFromEnv 对位 visionFromEnv：BEACON_VISION_LLM_* 优先、回落 BEACON_DEFAULT_LLM_*；无 MODEL 视为未配。
// chatgptSubscriptionCapable 对位 lib/edition can(chatgptSubscription)：仅 appliance/private 两形态为 true，saas 为 false。
func (a *App) chatgptSubscriptionCapable() bool {
	return a.Cfg.Edition == "appliance" || a.Cfg.Edition == "private"
}

// tenantChatgptChannel 租户是否已有 vendor=chatgpt 且未 failed 的渠道行；只查存在性，不解密令牌、不发起调用。
func (a *App) tenantChatgptChannel(ctx context.Context, tenantID string) bool {
	ss, ok := a.Store.(interface {
		ProvidersForLLM(context.Context, string) ([]store.KeysProvider, error)
	})
	if !ok {
		return false
	}
	rows, err := ss.ProvidersForLLM(ctx, tenantID)
	if err != nil {
		return false
	}
	for _, r := range rows {
		if r.Vendor == "chatgpt" && r.Status != "failed" {
			return true
		}
	}
	return false
}

func visionClientFromEnv() *llm.OpenAIClient {
	model := os.Getenv("BEACON_VISION_LLM_MODEL")
	if model == "" {
		return nil
	}
	base := os.Getenv("BEACON_VISION_LLM_BASE_URL")
	if base == "" {
		base = os.Getenv("BEACON_DEFAULT_LLM_BASE_URL")
	}
	key := os.Getenv("BEACON_VISION_LLM_API_KEY")
	if key == "" {
		key = os.Getenv("BEACON_DEFAULT_LLM_API_KEY")
	}
	if base == "" || key == "" {
		return nil
	}
	return &llm.OpenAIClient{Name: "platform-vision", Model: model, BaseURL: base, APIKey: key}
}

// videoConfigured 当前会话租户是否有可用方舟渠道（SPA 卡提示用，与 arkVideoChannel 同口径）。
func (a *App) videoConfigured(r *http.Request, sess *store.Session) bool {
	if videoCallOverride != nil {
		return true
	}
	_, ok := a.arkVideoChannel(r.Context(), sess)
	return ok
}

// analyzeVideoGo 对位 analyzeVideo 主流程：选档→事实拼装→调用→解析→报告→落库。
func (a *App) analyzeVideoGo(r *http.Request, sess *store.Session, p videoParams) videoResult {
	mode := p.Mode
	if mode != "self" {
		mode = "rival"
	}
	channel := studio.PickChannel(p.Source != "", p.CoverDataURI != "", p.Text, len(p.Transcript))
	if channel == "" {
		return videoResult{Error: "这条作品没读到可分析的东西（没有视频、没有封面、也没有文案）。"}
	}
	transcript := studio.NormalizeTranscript(p.Transcript)
	ctxText := ""
	if sess.AccountID != "" {
		pt, extra := a.finePersonaContext(r, sess)
		ctxText = strings.TrimSpace(pt + "\n" + extra)
		if rn := []rune(ctxText); len(rn) > 1500 {
			ctxText = string(rn[:1500])
		}
	}
	var facts []string
	if p.Title != "" {
		facts = append(facts, "标题："+p.Title)
	}
	if p.RivalName != "" {
		facts = append(facts, "作者："+p.RivalName)
	}
	if len(p.Metrics) > 0 {
		if fm := studio.FormatVideoMetrics(p.Metrics, p.MetricOrder); fm != "" {
			facts = append(facts, "页面上的公开数据："+fm)
		}
	}
	if strings.TrimSpace(p.Text) != "" {
		t := strings.TrimSpace(p.Text)
		if rn := []rune(t); len(rn) > 6000 {
			t = string(rn[:6000])
		}
		facts = append(facts, "文案/简介：\n"+t)
	}
	if len(transcript) > 0 {
		facts = append(facts, "字幕文字稿（平台字幕轨，时间戳精确）：\n"+studio.FormatTranscript(transcript))
	}
	if p.Note != "" {
		facts = append(facts, "用户想重点看的："+p.Note)
	}
	facts = append(facts, "请按系统提示的 JSON 结构输出拆解。")
	system := studio.VideoSystemPrompt(mode, channel, p.RivalName, ctxText, len(transcript) > 0)
	text, model, err := a.runVideoChannel(r, sess, videoCall{
		Channel: channel, System: system, Facts: strings.Join(facts, "\n"),
		Source: p.Source, Cover: p.CoverDataURI, FPS: p.FPS,
	})
	if err != nil {
		return videoResult{Error: err.Error()}
	}
	brief := studio.ParseVideoBrief(text)
	summary := truncRunes(strings.TrimSpace(brief.Summary), 300)
	var points []string
	for _, x := range brief.Points {
		if strings.TrimSpace(x) != "" {
			points = append(points, truncRunes(x, 80))
		}
	}
	if len(points) > 6 {
		points = points[:6]
	}
	analysis := truncRunes(strings.TrimSpace(brief.Takeaway), 300)
	if summary == "" && len(points) == 0 {
		if channel == "video" {
			return videoResult{Error: "模型没能读出这条视频的内容。如果用的是链接，多半是方舟那边取不到它；换成本地文件上传更稳。"}
		}
		return videoResult{Error: "模型没能从这条作品里读出可用的信息。"}
	}
	tcState, tcPlatform := studio.TextCarrierState(p.OriginURL, p.TranscriptIn, len(transcript) > 0)
	report := studio.RenderVideoReport(brief, studio.VideoReportMeta{
		Mode: mode, Channel: channel, RivalName: p.RivalName, Model: model,
		HasTranscript: len(transcript) > 0, Transcript: transcript,
		TextCarrierState: tcState, TextCarrierPlatform: tcPlatform,
	})
	title := p.Title
	if title == "" {
		title = truncRunes(summary, 40)
	}
	if title == "" {
		title = "作品拆解"
	}
	title = truncRunes(title, 200)
	ms, ok := a.Store.(store.MediaPagesStore)
	if !ok {
		return videoResult{Error: "资讯库未就绪"}
	}
	var originPtr, platPtr, authorPtr, notePtr, summaryPtr, analysisPtr *string
	if p.OriginURL != "" {
		originPtr = &p.OriginURL
		if k := studio.PlatformOfLink(p.OriginURL).Key; k != "" {
			platPtr = &k
		}
	}
	if p.RivalName != "" {
		authorPtr = &p.RivalName
	}
	if p.Note != "" {
		notePtr = &p.Note
	}
	if summary != "" {
		summaryPtr = &summary
	}
	if analysis != "" {
		analysisPtr = &analysis
	}
	pointsJSON, _ := json.Marshal(points)
	if points == nil {
		pointsJSON = []byte("[]")
	}
	tagsJSON, _ := json.Marshal([]string{studio.ChannelTag(channel)})
	var accPtr *string
	if sess.AccountID != "" {
		accPtr = &sess.AccountID
	}
	id, _, err := ms.ClipUpsert(r.Context(), store.ClipUpsertInput{
		WorkspaceID: sess.WorkspaceID, AccountID: accPtr, Title: title, URL: originPtr,
		Platform: platPtr, Author: authorPtr, Note: notePtr, Content: report,
		Summary: summaryPtr, PointsJSON: string(pointsJSON), Analysis: analysisPtr,
		TagsJSON: string(tagsJSON),
	})
	if err != nil {
		return videoResult{Error: "落库失败，请重试"}
	}
	return videoResult{OK: true, ID: id, Title: title, Summary: summary, Points: points,
		Analysis: analysis, Report: report, Model: model, Channel: channel}
}

// videoAnalyze 会话端（SSE）：对位 route.ts 的输入契约与事件形状。
func (a *App) videoAnalyze(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !canRole(s.Role, "content.create") {
		sseJSONErr(w, 403, "当前角色没有创作权限")
		return
	}
	var p videoParams
	hint := ""
	ctype := r.Header.Get("Content-Type")
	if strings.Contains(ctype, "multipart/form-data") {
		// 大小闸先靠 content-length 挡一道（读 body 之前），读完再按真实字节判一次。
		if r.ContentLength > int64(studio.MaxInlineVideoBytes)+2*1024*1024 {
			sseJSONErr(w, 400, fmt.Sprintf("视频超过 %dMB 上限，先压一下再传。", studio.MaxInlineVideoBytes/1024/1024))
			return
		}
		if err := r.ParseMultipartForm(64 << 20); err != nil {
			sseJSONErr(w, 400, "没有收到视频文件")
			return
		}
		file, hdr, ferr := r.FormFile("file")
		if ferr != nil {
			sseJSONErr(w, 400, "没有收到视频文件")
			return
		}
		defer file.Close()
		b, err := io.ReadAll(io.LimitReader(file, int64(studio.MaxInlineVideoBytes)+1))
		if err != nil {
			sseJSONErr(w, 400, "没有收到视频文件")
			return
		}
		mime := hdr.Header.Get("Content-Type")
		dataURI, _, ierr := studio.InlineSource(b, mime)
		if ierr != nil {
			sseJSONErr(w, 400, ierr.Error())
			return
		}
		p.Source = dataURI
		p.SourceBytes = len(b)
		p.Mode = "rival"
		if r.FormValue("mode") == "self" {
			p.Mode = "self"
		}
		p.Title = strings.TrimSpace(r.FormValue("title"))
		if p.Title == "" && hdr.Filename != "" {
			name := hdr.Filename
			if i := strings.LastIndex(name, "."); i > 0 {
				name = name[:i]
			}
			p.Title = name
		}
		p.Note = strForm(r, "note")
		p.OriginURL = strForm(r, "originUrl")
		p.RivalName = strForm(r, "rivalName")
		p.FPS = numForm(r, "fps")
		hint = fmt.Sprintf("已收到 %.1fMB，正在送去分析（视频推理通常要 2–5 分钟）", float64(len(b))/1024/1024)
	} else {
		var body struct {
			URL       string   `json:"url"`
			Mode      string   `json:"mode"`
			Title     string   `json:"title"`
			Note      string   `json:"note"`
			OriginURL *string  `json:"originUrl"`
			RivalName *string  `json:"rivalName"`
			FPS       *float64 `json:"fps"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		url := strings.TrimSpace(body.URL)
		if url == "" {
			sseJSONErr(w, 400, "请提供视频直链，或上传本地文件")
			return
		}
		if err := studio.CheckVideoURL(url); err != nil {
			sseJSONErr(w, 400, err.Error())
			return
		}
		p.Source = url
		p.Mode = "rival"
		if body.Mode == "self" {
			p.Mode = "self"
		}
		p.Title = truncRunes(strings.TrimSpace(body.Title), 200)
		p.Note = truncRunes(strings.TrimSpace(body.Note), 500)
		if body.OriginURL != nil {
			p.OriginURL = truncRunes(*body.OriginURL, 500)
		}
		if body.RivalName != nil {
			p.RivalName = truncRunes(*body.RivalName, 80)
		}
		p.FPS = body.FPS
		hint = "正在让方舟取这条链接并分析（通常要 2–5 分钟）"
	}
	// 无方舟渠道：如实闸门（Go 既有 501 口径），绝不假分析。
	if videoCallOverride == nil {
		if _, ok := a.arkVideoChannel(r.Context(), s); !ok {
			httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_migrated", "error": studio.VideoNotConfigured})
			return
		}
	}
	sw, ok := newSSEWriter(w)
	if !ok {
		return
	}
	sw.event("start", map[string]any{"channel": "video", "hint": hint})
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				sw.event("ping", map[string]any{"t": "alive"})
			}
		}
	}()
	stopPing := sync.OnceFunc(func() {
		close(done)
		wg.Wait()
	})
	defer stopPing()
	// 落库在服务端跑完时发生，不等前端确认（断线不取消分析，同 TS 口径）。
	res := a.analyzeVideoGo(r, s, p)
	stopPing()
	if res.OK {
		sw.event("done", res)
	} else {
		sw.event("failed", map[string]any{"ok": false, "error": truncRunes(res.Error, 300)})
	}
}

func strForm(r *http.Request, k string) string {
	return truncRunes(strings.TrimSpace(r.FormValue(k)), 500)
}

func numForm(r *http.Request, k string) *float64 {
	v := strings.TrimSpace(r.FormValue(k))
	if v == "" {
		return nil
	}
	var f float64
	if _, err := fmt.Sscanf(v, "%g", &f); err != nil {
		return nil
	}
	return &f
}

var coverDataURIRe = regexp.MustCompile(`(?i)^data:image/(jpeg|jpg|png|webp);base64,`)

// ingestVideoAnalyze 插件「一键拆解」：对位 app/api/ingest/analyze/route.ts（cover/text 档）。
func (a *App) ingestVideoAnalyze(w http.ResponseWriter, r *http.Request, au *store.IngestAuth) {
	var body struct {
		URL          *string            `json:"url"`
		Title        string             `json:"title"`
		Text         string             `json:"text"`
		Author       *string            `json:"author"`
		CoverDataURI *string            `json:"coverDataUri"`
		Metrics      map[string]float64 `json:"metrics"`
		Transcript   []struct {
			At   float64 `json:"at"`
			Text string  `json:"text"`
		} `json:"transcript"`
		TranscriptSet bool   `json:"-"`
		IsSelf        bool   `json:"isSelf"`
		Note          string `json:"note"`
	}
	dec := json.NewDecoder(r.Body)
	raw, err := io.ReadAll(r.Body)
	_ = dec
	if err != nil {
		httpx.CORS(w)
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		httpx.CORS(w)
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		httpx.CORS(w)
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "数据格式不合法"})
		return
	}
	_, body.TranscriptSet = probe["transcript"]
	cover := ""
	if body.CoverDataURI != nil {
		cover = strings.TrimSpace(*body.CoverDataURI)
	}
	if cover != "" && !coverDataURIRe.MatchString(cover) {
		httpx.CORS(w)
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "封面必须是内联的 data:image base64，不接受外链"})
		return
	}
	var tr []studio.TranscriptLine
	for _, l := range body.Transcript {
		tr = append(tr, studio.TranscriptLine{At: int(l.At + 0.5), Text: l.Text})
	}
	if len(tr) > 2000 {
		tr = tr[:2000]
	}
	order := make([]string, 0, len(body.Metrics))
	for k := range body.Metrics {
		order = append(order, k)
	}
	sort.Strings(order)
	sess := &store.Session{TenantID: au.Workspace.TenantID, WorkspaceID: au.Workspace.ID, Role: "owner"}
	p := videoParams{
		Mode: "rival", CoverDataURI: cover, Text: body.Text, Transcript: tr,
		TranscriptIn: body.TranscriptSet, Metrics: body.Metrics, MetricOrder: order,
		Title: truncRunes(body.Title, 300), Note: truncRunes(body.Note, 500),
	}
	if body.IsSelf {
		p.Mode = "self"
	}
	if body.URL != nil {
		p.OriginURL = *body.URL
	}
	if body.Author != nil {
		p.RivalName = truncRunes(*body.Author, 80)
	}
	res := a.analyzeVideoGo(r, sess, p)
	httpx.CORS(w)
	if !res.OK {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": res.Error})
		return
	}
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "id": res.ID, "title": res.Title, "summary": res.Summary,
		"points": res.Points, "channel": res.Channel, "basis": studio.BasisOf(res.Channel, len(tr) > 0),
	})
}
