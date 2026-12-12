package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/secrets"
	"iyunci.cn/beacon/internal/store"
	"iyunci.cn/beacon/internal/studio"
)

// 轮18 第1项：方舟视频理解合成验证（假上游，绝不真调付费渠道）。
func TestVideoAnalyzeSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	old := videoCallOverride
	defer func() { videoCallOverride = old }()

	// 无方舟渠道（override=nil）→ 501 如实闸门，文案对位 TS llmVideo
	videoCallOverride = nil
	if code, b := postJSON(a, h, "/api/video/analyze", `{"url":"https://cdn.example.com/a.mp4"}`); code != 501 || !strings.Contains(b, "火山方舟 API Key") {
		t.Fatalf("无渠道应 501 闸门: %d %s", code, b)
	}
	// 平台作品页 → 400 红线文案；坏 URL → 400
	if code, b := postJSON(a, h, "/api/video/analyze", `{"url":"https://www.douyin.com/video/123"}`); code != 400 || !strings.Contains(b, "不是视频文件") {
		t.Fatalf("平台页应 400: %d %s", code, b)
	}
	if code, _ := postJSON(a, h, "/api/video/analyze", `{"url":"not a url"}`); code != 400 {
		t.Fatalf("坏 URL 应 400: %d", code)
	}
	// viewer → 403
	mem.Sessions["tokV"] = store.Session{MemberID: "m9", TenantID: "t1", WorkspaceID: "ws1", AccountID: "acc1", Role: "viewer"}
	hv := map[string]string{"Cookie": "beacon_session=tokV"}
	if code, _ := postJSON(a, hv, "/api/video/analyze", `{"url":"https://cdn.example.com/a.mp4"}`); code != 403 {
		t.Fatalf("viewer 应 403: %d", code)
	}

	// 假上游给 brief → SSE done、落库、报告由代码渲染（含时间线与依据行）
	var gotCall videoCall
	videoCallOverride = func(ctx context.Context, in videoCall) (string, string, error) {
		gotCall = in
		return `{"summary":"一条讲空调省电的短视频","hook":"开头先报电费数字","beats":[{"at":"0:00-0:03","what":"甩出电费单特写"},{"at":"0:03-0:09","what":"演示温度设定"}],"points":["数字开场抓注意力","步骤拆成三段"],"uncertain":["电费单价没看清"],"takeaway":"下次开头先给结论数字"}`, "doubao-seed-evolving", nil
	}
	rec := do(a, "POST", "/api/video/analyze", h, `{"url":"https://cdn.example.com/a.mp4","mode":"rival","rivalName":"省电哥","originUrl":"https://cdn.example.com/a.mp4"}`)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "event: start") || !strings.Contains(body, "event: done") || !strings.Contains(body, `"channel":"video"`) {
		t.Fatalf("SSE 形状: %d %s", rec.Code, body)
	}
	if gotCall.Channel != "video" || !strings.Contains(gotCall.System, "听不到任何声音") || !strings.Contains(gotCall.Facts, "作者：省电哥") {
		t.Fatalf("prompt 口径: %+v", gotCall)
	}
	if len(mem.ClipsSeed) != 1 {
		t.Fatalf("应落库 1 条，得 %d", len(mem.ClipsSeed))
	}
	row := mem.ClipsSeed[0].Row
	if row.Title != "一条讲空调省电的短视频" || row.Content == nil || !strings.Contains(*row.Content, "## 节奏时间线（画面）") || !strings.Contains(*row.Content, "分析依据：完整视频的逐帧画面") || !strings.Contains(*row.Content, "视频里没说清的") {
		t.Fatalf("报告渲染: %+v", row)
	}
	// brief 空产物 → failed 事件且不落库
	videoCallOverride = func(ctx context.Context, in videoCall) (string, string, error) {
		return `{"summary":"","points":[]}`, "m", nil
	}
	rec = do(a, "POST", "/api/video/analyze", h, `{"url":"https://cdn.example.com/b.mp4"}`)
	if !strings.Contains(rec.Body.String(), "event: failed") || !strings.Contains(rec.Body.String(), "方舟那边取不到") {
		t.Fatalf("空产物应 failed: %s", rec.Body.String())
	}
	if len(mem.ClipsSeed) != 1 {
		t.Fatalf("空产物不应落库")
	}
}

// 封面/文案档纯逻辑口径（studio 包）：cover 档禁 beats、字幕 checked 三档。
func TestVideoPureLogic(t *testing.T) {
	sys := studio.VideoSystemPrompt("rival", "cover", "", "", false)
	if !strings.Contains(sys, "beats 必须是空数组") || !strings.Contains(sys, "看不到视频内容本身") {
		t.Fatalf("cover prompt: %s", sys)
	}
	rep := studio.RenderVideoReport(studio.ParseVideoBrief(`{"summary":"s","beats":[{"at":"0:01","what":"编的"}],"points":["p"]}`),
		studio.VideoReportMeta{Mode: "rival", Channel: "cover", Model: "m"})
	if strings.Contains(rep, "节奏时间线") {
		t.Fatalf("cover 档不得渲染时间线: %s", rep)
	}
	if st, _ := studio.TextCarrierState("", false, false); st != "unknown" {
		t.Fatalf("未查过应 unknown，得 %s", st)
	}
	if st, pl := studio.TextCarrierState("https://www.youtube.com/watch?v=1", true, false); st != "missing" || pl != "YouTube" {
		t.Fatalf("查过为空应 missing/YouTube，得 %s/%s", st, pl)
	}
}

// 插件一键拆解（文案档）：令牌鉴权 → analyzeVideoGo text 档 → 落库 + basis 回执。
func TestIngestVideoAnalyzeTextSynthetic(t *testing.T) {
	a, mem := testApp(t)
	old := videoCallOverride
	defer func() { videoCallOverride = old }()
	var got videoCall
	videoCallOverride = func(ctx context.Context, in videoCall) (string, string, error) {
		got = in
		return `{"summary":"文案拆解结论","points":["标题给了数字"],"takeaway":"借鉴标题结构"}`, "fake-model", nil
	}
	h := map[string]string{ingestH: "bcn_testtoken123"}
	rec := do(a, "POST", "/api/ingest/analyze", h, `{"url":"https://www.youtube.com/watch?v=abc","title":"省电实测","text":"这是一段足够长的作品文案，用来走文案档拆解，看看标题和结构。","author":"省电哥","transcript":[{"at":3,"text":"先说结论"},{"at":9,"text":"一度电都不能浪费"}]}`)
	b := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(b, `"channel":"text"`) || !strings.Contains(b, "另有平台字幕轨") {
		t.Fatalf("ingest 文案档: %d %s", rec.Code, b)
	}
	if got.Channel != "text" || !strings.Contains(got.Facts, "字幕文字稿") {
		t.Fatalf("facts 口径: %+v", got)
	}
	if len(mem.ClipsSeed) != 1 || mem.ClipsSeed[0].Row.Content == nil || !strings.Contains(*mem.ClipsSeed[0].Row.Content, "口播时间线（平台字幕轨原文）") {
		t.Fatalf("应落库且代码渲染口播时间线")
	}
	// 封面外链拒收（只收内联 data URI）
	rec = do(a, "POST", "/api/ingest/analyze", h, `{"coverDataUri":"https://evil.example.com/c.jpg","text":"这是一段足够长的作品文案，用来走文案档拆解。"}`)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "不接受外链") {
		t.Fatalf("封面外链应 400: %d %s", rec.Code, rec.Body.String())
	}
	// 无材料 → 400 如实
	rec = do(a, "POST", "/api/ingest/analyze", h, `{"title":"只有标题"}`)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "没读到可分析的东西") {
		t.Fatalf("无材料应 400: %d %s", rec.Code, rec.Body.String())
	}
}

// 轮19-3：cover 第二路盘点闸门——无 env 视觉时按 edition 能力分流，已接 ChatGPT 订阅如实拦截不真调。
func TestVideoCoverChatgptGateSynthetic(t *testing.T) {
	a, mem := testApp(t)
	t.Setenv("BEACON_VISION_LLM_MODEL", "")
	t.Setenv("BEACON_VISION_LLM_BASE_URL", "")
	t.Setenv("BEACON_VISION_LLM_API_KEY", "")
	old := videoCallOverride
	defer func() { videoCallOverride = old }()
	videoCallOverride = nil
	sess := &store.Session{TenantID: "t1", WorkspaceID: "ws1", AccountID: "acc1", Role: "owner"}
	req := httptest.NewRequest("POST", "/api/video/analyze", nil)
	// appliance 形态、无订阅渠道 → TS 长文案（提示可接 ChatGPT 订阅）
	_, _, err := a.runVideoChannel(req, sess, videoCall{Channel: "cover", Cover: "data:image/png;base64,x"})
	if err == nil || !strings.Contains(err.Error(), "接入 ChatGPT 订阅") {
		t.Fatalf("无订阅应提示接入: %v", err)
	}
	// 已接订阅渠道但信封读不出（active）→ 如实报错重新登录、不调用
	mem.KeysProviders = []store.KeysProvider{{ID: "gpt1", TenantID: "t1", Label: "ChatGPT 订阅", Vendor: "chatgpt", Model: "gpt-5", Status: "active", APIKeyEnc: "enc-not-a-key"}}
	_, _, err = a.runVideoChannel(req, sess, videoCall{Channel: "cover", Cover: "data:image/png;base64,x"})
	if err == nil || !strings.Contains(err.Error(), "无法读取") || !strings.Contains(err.Error(), "重新登录") {
		t.Fatalf("信封读不出应如实报错: %v", err)
	}
	if !a.tenantChatgptChannel(req.Context(), "t1") || a.tenantChatgptChannel(req.Context(), "other") {
		t.Fatalf("渠道存在性判定错误")
	}
	// saas 形态不吃订阅回落（edition can=false），即使有渠道行也只提示配 env 视觉
	a.Cfg.Edition = "saas"
	_, _, err = a.runVideoChannel(req, sess, videoCall{Channel: "cover", Cover: "data:image/png;base64,x"})
	if err == nil || !strings.Contains(err.Error(), "需在服务端设置 BEACON_VISION_LLM_MODEL") || strings.Contains(err.Error(), "无法读取") {
		t.Fatalf("saas 应短文案: %v", err)
	}
}

// 轮20-3：ChatGPT 订阅看图组装合成验证（假 Codex/假 auth 服务器，绝不碰真实订阅令牌）。
func TestVideoCoverChatgptVisionSynthetic(t *testing.T) {
	a, mem := testApp(t)
	t.Setenv("BEACON_VISION_LLM_MODEL", "")
	t.Setenv("BEACON_VISION_LLM_BASE_URL", "")
	t.Setenv("BEACON_VISION_LLM_API_KEY", "")
	oldVideo := videoCallOverride
	defer func() { videoCallOverride = oldVideo }()
	videoCallOverride = nil

	authHits := 0
	authSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHits++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`))
	}))
	defer authSrv.Close()
	var gotAuth, gotAcct, gotBody string
	codexSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotAcct = r.Header.Get("chatgpt-account-id")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"type\":\"response.output_text.delta\",\"delta\":\"{\\\"ok\\\":\"}\n\n" +
			"data: {\"type\":\"response.output_text.delta\",\"delta\":\"true}\"}\n\n" +
			"data: {\"type\":\"response.completed\",\"response\":{\"model\":\"gpt-fake-1\",\"usage\":{\"input_tokens\":123,\"output_tokens\":45}}}\n\n"))
	}))
	defer codexSrv.Close()
	oldCodex, oldAuth := chatgptCodexBaseOverride, chatgptAuthBaseOverride
	defer func() { chatgptCodexBaseOverride, chatgptAuthBaseOverride = oldCodex, oldAuth }()
	chatgptCodexBaseOverride, chatgptAuthBaseOverride = codexSrv.URL, authSrv.URL

	envJSON, _ := json.Marshal(llm.ChatGPTSecret{V: 1, Effort: "medium", Tokens: llm.ChatGPTTokens{
		Access: "old-access", Refresh: "fake-refresh", AccountID: "acct-fake", ExpiresAt: 1, LastRefresh: 1,
	}})
	enc, err := secrets.Encrypt(string(envJSON), a.Cfg.MasterKey, a.Cfg.IsProd())
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	mem.KeysProviders = []store.KeysProvider{{ID: "gpt1", TenantID: "t1", Label: "ChatGPT 订阅", Vendor: "chatgpt", Model: "gpt-fake", Status: "active", APIKeyEnc: enc}}
	sess := &store.Session{TenantID: "t1", WorkspaceID: "ws1", AccountID: "acc1", Role: "owner"}
	text, model, err := a.runVideoChannel(httptest.NewRequest("POST", "/api/video/analyze", nil), sess,
		videoCall{Channel: "cover", System: "看封面", Facts: "分析这张封面", Cover: "data:image/png;base64,x"})
	if err != nil || text != `{"ok":true}` || model != "gpt-fake-1" {
		t.Fatalf("订阅看图: text=%q model=%q err=%v", text, model, err)
	}
	if authHits != 1 {
		t.Fatalf("过期令牌应先刷新一次，得 %d", authHits)
	}
	if gotAuth != "Bearer new-access" || gotAcct != "acct-fake" {
		t.Fatalf("请求头: auth=%q acct=%q", gotAuth, gotAcct)
	}
	if !strings.Contains(gotBody, `"input_image"`) || !strings.Contains(gotBody, "data:image/png;base64,x") || !strings.Contains(gotBody, `"store":false`) {
		t.Fatalf("请求体应带 input_image 与 store:false: %s", gotBody[:min(400, len(gotBody))])
	}
	// 刷新回写：渠道行信封已换成新令牌（仍是加密态）
	plain, derr := secrets.Decrypt(mem.KeysProviders[0].APIKeyEnc, a.Cfg.MasterKey, a.Cfg.IsProd())
	if derr != nil {
		t.Fatalf("回写信封解密: %v", derr)
	}
	sec, perr := llm.ParseChatGPTSecret(plain)
	if perr != nil || sec.Tokens.Access != "new-access" || sec.Tokens.Refresh != "new-refresh" {
		t.Fatalf("回写令牌: %+v %v", sec, perr)
	}
	// byok 记账一条
	if len(mem.LlmCalls) != 1 || mem.LlmCalls[0].Source != "byok" || mem.LlmCalls[0].Fn != "vision" || mem.LlmCalls[0].PromptTokens != 123 || mem.LlmCalls[0].CompletionTokens != 45 {
		t.Fatalf("byok 记账: %+v", mem.LlmCalls)
	}
}
