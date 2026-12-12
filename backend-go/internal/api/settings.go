package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/secrets"
	"iyunci.cn/beacon/internal/store"
)

// ── settings 其余子域 ──
// 已迁：automation set、password set（scrypt 与 TS 逐格式对齐）、keys providers CRUD/routing（端点白名单锁定）、
// publish-credential save/delete、ingest tokens issue/revoke/legacy/disable、bot save/toggle/delete/set-agent、
// shell policy save + detect-cdp、account bind-phone(consume)/unbind/oa-bind-code。
// 501 闸门：automation run-now（job 引擎）、test-provider / check-all（真实 LLM ping）、test-publish-credential 的 wechat 分支（真实换 token）、
// request-bind-phone-code（短信外发）、bot reveal（明文回显不经 Go REST 扩散）/diagnose/test/sync-chats/ilink（真实平台调用）、
// chatgpt 全部（OAuth/CLI 外部）、deletion preview/execute（不可撤销级联，未迁前不硬切）、toggle-local-browser 的开启支（拉起本机 Chrome）。

func (a *App) settingsStore(w http.ResponseWriter) (store.SettingsStore, bool) {
	ss, ok := a.Store.(store.SettingsStore)
	if !ok {
		notMigrated(w, "settings store")
		return nil, false
	}
	return ss, true
}

func setFail(w http.ResponseWriter, msg string) {
	httpx.JSON(w, 200, map[string]any{"ok": false, "error": msg})
}

// 进程内限流（与 TS checkRateLimit 的窗口语义一致，但 TS 为共享存储；Go 单进程先行，
// 多实例 SaaS 形态下此闸弱于 TS，已在方案文档标注，密码/注销等敏感口不依赖它单独兜底）。
var rlMu sync.Mutex
var rlHits = map[string][]time.Time{}

func rateAllow(key string, limit int, window time.Duration) bool {
	rlMu.Lock()
	defer rlMu.Unlock()
	now := time.Now()
	kept := rlHits[key][:0]
	for _, t := range rlHits[key] {
		if now.Sub(t) < window {
			kept = append(kept, t)
		}
	}
	if len(kept) >= limit {
		rlHits[key] = kept
		return false
	}
	rlHits[key] = append(kept, now)
	return true
}

// ── automation ──

var automationDefaults = []struct {
	Key string
	Def bool
}{
	{"dailyRecommend", true}, {"autoBackfill", true}, {"autoReview", true}, {"weeklyReview", true},
	{"alerts", false}, {"optimizeMemory", true}, {"pluginAutoSubscribe", true},
}

func sanitizeAutomation(current string, patch map[string]any) map[string]bool {
	out := map[string]bool{}
	var cur map[string]any
	_ = json.Unmarshal([]byte(current), &cur)
	for _, it := range automationDefaults {
		out[it.Key] = it.Def
		if cur != nil {
			if v, ok := cur[it.Key].(bool); ok {
				out[it.Key] = v
			}
		}
		if patch != nil {
			if v, ok := patch[it.Key].(bool); ok {
				out[it.Key] = v
			}
		}
	}
	return out
}

func (a *App) settingsAutomationSet(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	var body struct {
		Patch map[string]any `json:"patch"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	cur, _ := ss.GetAutomation(r.Context(), s.WorkspaceID)
	merged := sanitizeAutomation(cur, body.Patch)
	b, _ := json.Marshal(merged)
	_ = ss.SetAutomation(r.Context(), s.WorkspaceID, string(b))
	cfgOut := map[string]any{}
	_ = json.Unmarshal(b, &cfgOut)
	httpx.JSON(w, 200, map[string]any{"ok": true, "config": cfgOut})
}

// ── keys：模型渠道 ──

type llmVendor struct {
	Key, Name, BaseURL, Model, Region string
}

var llmVendors = map[string]llmVendor{
	"deepseek":   {"deepseek", "DeepSeek 深度求索", "https://api.deepseek.com", "deepseek-chat", "cn"},
	"qwen":       {"qwen", "通义千问 Qwen", "https://dashscope.aliyuncs.com/compatible-mode/v1", "qwen-plus", "cn"},
	"kimi":       {"kimi", "Kimi 月之暗面", "https://api.moonshot.cn/v1", "moonshot-v1-8k", "cn"},
	"glm":        {"glm", "智谱 GLM", "https://open.bigmodel.cn/api/paas/v4", "glm-4-plus", "cn"},
	"hunyuan":    {"hunyuan", "腾讯混元 Hunyuan", "https://api.hunyuan.cloud.tencent.com/v1", "hunyuan-pro", "cn"},
	"doubao":     {"doubao", "火山引擎 豆包 Doubao", "https://ark.cn-beijing.volces.com/api/v3", "doubao-pro-32k", "cn"},
	"baichuan":   {"baichuan", "百川智能 Baichuan", "https://api.baichuan-ai.com/v1", "baichuan4", "cn"},
	"minimax":    {"minimax", "MiniMax 稀宇科技", "https://api.minimax.chat/v1", "abab6.5s-chat", "cn"},
	"yi":         {"yi", "零一万物 Yi", "https://api.lingyiwanwu.com/v1", "yi-lightning", "cn"},
	"spark":      {"spark", "讯飞星火 Spark", "https://spark-api-open.xf-yun.com/v1", "spark-v3.5", "cn"},
	"stepfun":    {"stepfun", "阶跃星辰 StepFun", "https://api.stepfun.com/v1", "step-1-8k", "cn"},
	"sensenova":  {"sensenova", "商汤日日新 SenseNova", "https://api.sensenova.cn/v1", "sensechat-5", "cn"},
	"openai":     {"openai", "OpenAI", "https://api.openai.com/v1", "gpt-4o-mini", "overseas"},
	"claude":     {"claude", "Anthropic Claude", "https://api.anthropic.com/v1", "claude-3-5-sonnet-20241022", "overseas"},
	"gemini":     {"gemini", "Google Gemini", "https://generativelanguage.googleapis.com/v1beta/openai", "gemini-1.5-pro", "overseas"},
	"groq":       {"groq", "Groq 超高速推理引擎", "https://api.groq.com/openai/v1", "llama-3.3-70b-versatile", "overseas"},
	"mistral":    {"mistral", "Mistral AI 法国开源顶级", "https://api.mistral.ai/v1", "mistral-large-latest", "overseas"},
	"perplexity": {"perplexity", "Perplexity AI 联网检索", "https://api.perplexity.ai", "sonar-pro", "overseas"},
	"together":   {"together", "Together AI 云算力托管", "https://api.together.xyz/v1", "meta-llama/Llama-3.3-70B-Instruct-Turbo", "overseas"},
	"deepinfra":  {"deepinfra", "DeepInfra 高性能开源模型", "https://api.deepinfra.com/v1/openai", "Qwen/Qwen2.5-72B-Instruct", "overseas"},
}

// canonicalEndpoint 与 TS 同口径：https、无 userinfo、无 query/hash、host+path（去尾斜杠）逐字比对，绝不前缀匹配。
func canonicalEndpoint(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	return "https://" + u.Host + strings.TrimRight(u.EscapedPath(), "/")
}

func (a *App) encryptSecret(w http.ResponseWriter, plain string) (string, bool) {
	enc, err := secrets.Encrypt(plain, a.Cfg.MasterKey, a.Cfg.IsProd())
	if err != nil {
		httpx.JSON(w, 503, map[string]any{"ok": false, "code": "secrets_unavailable", "error": "加密主密钥不可用，保存失败"})
		return "", false
	}
	return enc, true
}

func (a *App) keysAddProvider(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	var body struct {
		Label   string `json:"label"`
		Vendor  string `json:"vendor"`
		BaseURL string `json:"baseUrl"`
		APIKey  string `json:"apiKey"`
		Model   string `json:"model"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	label := strings.TrimSpace(body.Label)
	apiKey := strings.TrimSpace(body.APIKey)
	model := strings.TrimSpace(body.Model)
	if label == "" || apiKey == "" || model == "" {
		setFail(w, "请填全 名称 / API Key / 模型名")
		return
	}
	vendor, known := llmVendors[strings.TrimSpace(body.Vendor)]
	if !known {
		setFail(w, "该供应商不在白名单内。平台只支持从白名单中选择供应商，不开放自定义端点（PRD §10.5 L3）")
		return
	}
	if canonicalEndpoint(strings.TrimSpace(body.BaseURL)) == "" || canonicalEndpoint(strings.TrimSpace(body.BaseURL)) != canonicalEndpoint(vendor.BaseURL) {
		setFail(w, fmt.Sprintf("端点不在白名单内：%s 的 base_url 由平台锁定为 %s，不可修改（PRD §6 F12-1）", vendor.Name, vendor.BaseURL))
		return
	}
	if vendor.Region == "overseas" && s.Plan != "enterprise" {
		setFail(w, "海外模型渠道仅企业版的出海内容场景可用——当前套餐请先选择国内已备案的供应商（DeepSeek/Qwen/Kimi/GLM）")
		return
	}
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	enc, ok2 := a.encryptSecret(w, apiKey)
	if !ok2 {
		return
	}
	existing, _ := ss.ProvidersList(r.Context(), s.TenantID)
	_, err := ss.ProviderCreate(r.Context(), store.KeysProvider{
		TenantID: s.TenantID, Label: label, Vendor: vendor.Key, BaseURL: vendor.BaseURL,
		APIKeyEnc: enc, Model: model, Region: vendor.Region, IsDefault: len(existing) == 0,
	})
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) keysDeleteProvider(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	_ = ss.ProviderDelete(r.Context(), s.TenantID, body.ID)
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) keysSetDefault(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	_ = ss.ProviderSetDefault(r.Context(), s.TenantID, body.ID)
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

var llmFunctions = map[string]bool{"scoring": true, "generation": true, "advisor": true, "compliance": true, "chat": true, "diagnosis": true, "video": true, "image": true, "agent": true}

func (a *App) keysSetRouting(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	var body struct {
		Fn         string `json:"fn"`
		ProviderID string `json:"providerId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if !llmFunctions[body.Fn] {
		setFail(w, "未知的功能")
		return
	}
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	providers, _ := ss.ProvidersList(r.Context(), s.TenantID)
	var target *store.KeysProvider
	for i := range providers {
		if providers[i].ID == body.ProviderID {
			target = &providers[i]
		}
	}
	if body.ProviderID != "" && target == nil {
		setFail(w, "渠道不存在")
		return
	}
	if target != nil && (body.Fn == "image" || body.Fn == "video") && target.Vendor != "doubao" {
		name := "封面生图"
		if body.Fn == "video" {
			name = "视频理解"
		}
		setFail(w, name+"只能用「火山引擎 豆包」渠道")
		return
	}
	for _, p := range providers {
		routing := map[string]string{}
		_ = json.Unmarshal([]byte(p.Routing), &routing)
		shouldHave := target != nil && target.ID == p.ID
		has := routing[body.Fn] == p.ID
		if shouldHave == has {
			continue
		}
		if shouldHave {
			routing[body.Fn] = p.ID
		} else {
			delete(routing, body.Fn)
		}
		b, _ := json.Marshal(routing)
		_ = ss.ProviderSetRouting(r.Context(), p.ID, string(b))
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

// ── 发布通道凭证 ──

var publishAPICredPlatforms = map[string]bool{"wechat": true, "weibo": true}
var linkURLRe = regexp.MustCompile(`^https?://\S+$`)

func (a *App) keysSavePublishCred(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	var body struct {
		Platform  string `json:"platform"`
		AppID     string `json:"appId"`
		AppSecret string `json:"appSecret"`
		LinkURL   string `json:"linkUrl"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if !publishAPICredPlatforms[body.Platform] {
		setFail(w, "这个平台没有官方接口直发通道，填了也用不上")
		return
	}
	appID := strings.TrimSpace(body.AppID)
	appSecret := strings.TrimSpace(body.AppSecret)
	if appID == "" || appSecret == "" {
		setFail(w, "两个凭证字段都要填")
		return
	}
	link := strings.TrimSpace(body.LinkURL)
	if body.Platform == "weibo" && link != "" && !linkURLRe.MatchString(link) {
		setFail(w, "回链地址要是完整链接（http(s):// 开头），且必须在你微博应用的「安全域名」之下")
		return
	}
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	enc, ok2 := a.encryptSecret(w, appSecret)
	if !ok2 {
		return
	}
	var linkPtr *string
	if link != "" {
		linkPtr = &link
	}
	// 改凭证即作废旧 token（同 TS upsert 的 update 语义，store 层已含）。
	_ = ss.PublishCredUpsert(r.Context(), s.AccountID, body.Platform, appID, enc, linkPtr)
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) keysDeletePublishCred(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	var body struct {
		Platform string `json:"platform"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	_ = ss.PublishCredDelete(r.Context(), s.AccountID, body.Platform)
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) keysTestPublishCred(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	var body struct {
		Platform string `json:"platform"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	cred, _ := ss.PublishCredGet(r.Context(), s.AccountID, body.Platform)
	if cred == nil {
		setFail(w, "还没配置这个平台的凭证")
		return
	}
	if body.Platform == "weibo" {
		// 微博无无副作用测试接口：只核对授权状态（纯 DB 读，已迁）。
		if cred.TokenEnc == nil || *cred.TokenEnc == "" {
			setFail(w, "还没授权微博账号，点上面的「授权微博」走一次授权")
			return
		}
		var left *int64
		if cred.TokenExpiresAt != nil {
			d := int64(time.Until(*cred.TokenExpiresAt).Hours() / 24)
			left = &d
			if d <= 0 {
				setFail(w, "微博授权已过期，需要重新授权")
				return
			}
		}
		uid := ""
		if cred.ExternalUID != nil {
			uid = "（微博 uid " + *cred.ExternalUID + "）"
		}
		detail := "已授权" + uid
		if left != nil {
			detail += "，约 " + itoa(int(*left)) + " 天后过期"
		}
		detail += "。微博没有无副作用的测试接口，这里只核对授权状态，不发测试内容。"
		httpx.JSON(w, 200, map[string]any{"ok": true, "detail": detail})
		return
	}
	// wechat 真换 access_token（批4）：解密 secret 真调微信 token 接口，失败带微信原文 errcode/errmsg。
	if body.Platform == "wechat" {
		a.testWechatPublishCred(w, r, cred)
		return
	}
	// 其余平台凭证由浏览器插件登录态托管，服务端无 token 可换测：如实说明，不假装测过。
	setFail(w, "这个平台的发布凭证在浏览器插件的登录态里，服务端没有可测试的 token；请在装了插件的浏览器里打开该平台创作页确认登录态")
}
