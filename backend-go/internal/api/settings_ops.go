package api

// 批4 settings 真连通/短信/注销/chatgpt/ilink/desktop：
// 统一口径：先 RBAC，再真调用（LLM ping / bot token / 短信网关 / device-code），
// 配置不齐时回 501 并写明缺的配置名，绝不假装测过/发过/登录过。

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/bot"
	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/jobs"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/secrets"
	"iyunci.cn/beacon/internal/sms"
	"iyunci.cn/beacon/internal/store"
)

// llmPingOverride 供契约测试注入（生产 nil → 真客户端）。
var llmPingOverride func(ctx context.Context, row store.KeysProvider, key string) (string, error)

func (a *App) pingProvider(ctx context.Context, row store.KeysProvider) (bool, string, int) {
	start := time.Now()
	key := ""
	if row.APIKeyEnc != "" {
		if plain, err := secrets.Decrypt(row.APIKeyEnc, a.Cfg.MasterKey, a.Cfg.IsProd()); err == nil {
			key = plain
		}
	}
	if llmPingOverride != nil {
		model, err := llmPingOverride(ctx, row, key)
		if err != nil {
			return false, truncRunes(err.Error(), 160), int(time.Since(start).Milliseconds())
		}
		return true, model, int(time.Since(start).Milliseconds())
	}
	if key == "" {
		return false, "未配置或无法解密密钥（BEACON_MASTER_KEY）", 0
	}
	client := &llm.OpenAIClient{Name: row.Label, Model: row.Model, BaseURL: row.BaseURL, APIKey: key, UseResponses: row.Vendor == "chatgpt"}
	_, err := client.Complete(ctx, llm.Request{Fn: "chat", Temperature: 0, TimeoutMS: 10000,
		Messages: []llm.Message{{Role: "user", Content: "ping，只回复 ok"}}})
	if err != nil {
		return false, truncRunes(err.Error(), 160), int(time.Since(start).Milliseconds())
	}
	return true, row.Model, int(time.Since(start).Milliseconds())
}

func (a *App) settingsProviderTest(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	var body struct {
		ProviderID string `json:"providerId"`
		ID         string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	rows, _ := ss.ProvidersForLLM(r.Context(), s.TenantID)
	want := firstNonEmpty(body.ProviderID, body.ID)
	for _, row := range rows {
		if want == "" || row.ID == want || (want == "" && row.IsDefault) {
			pass, detail, ms := a.pingProvider(r.Context(), row)
			httpx.JSON(w, 200, map[string]any{"ok": pass, "providerId": row.ID, "model": row.Model, "latencyMs": ms, "detail": detail})
			return
		}
	}
	httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_migrated", "error": "无可用模型渠道可测：需先配置渠道或 BEACON_DEFAULT_LLM_API_KEY"})
}

// ── bots 真连通 ──

// botTestSenderOverride 供契约测试注入（生产 nil → PlatformSender 真发送，但受测试发送闸控制）。
var botTestSenderOverride bot.ReplySender

// botsDiagnose 配置完整性诊断（本地检查，不外呼）：provider/启用/入站 key/secrets 必填项。
func (a *App) botsDiagnose(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok || !a.requireAction(w, s, "byok.manage") || !demoGuard(w, s) {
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
	rec, _ := ss.BotGet(r.Context(), s.WorkspaceID, body.ID)
	if rec == nil {
		setFail(w, "机器人不存在")
		return
	}
	secs := a.readBotSecretsMap(rec.SecretsEnc)
	checks := []map[string]any{}
	add := func(name string, pass bool, detail string) {
		checks = append(checks, map[string]any{"name": name, "ok": pass, "detail": detail})
	}
	add("已启用", rec.Enabled, map[bool]string{true: "启用中", false: "已停用"}[rec.Enabled])
	add("平台", botSupported[rec.Provider] != "", rec.Provider)
	required := map[string][]string{
		"feishu": {"appId", "appSecret"}, "dingtalk": {"appId", "appSecret"},
		"wecom": {"corpId", "appSecret", "agentId"}, "wecom_aibot": {"aibotId", "aibotSecret"},
	}
	for _, k := range required[rec.Provider] {
		v, _ := secs[k].(string)
		if strings.TrimSpace(v) == "" && k == "aibotId" {
			v, _ = secs["botId"].(string)
		}
		if strings.TrimSpace(v) == "" && k == "aibotSecret" {
			v, _ = secs["secret"].(string)
		}
		add("配置 "+k, strings.TrimSpace(v) != "", map[bool]string{true: "已填", false: "未填"}[strings.TrimSpace(v) != ""])
	}
	if rec.Provider == "wechat" {
		_, hasTok := secs["ilinkBotToken"]
		add("微信绑定", hasTok, "ilink 绑定态见 ilink/status")
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "provider": rec.Provider, "checks": checks})
}

// botsTest 真发一条测试消息：双闸——BEACON_BOT_TEST_SEND=1 且 body 带 chatId；否则明确闸门，绝不向正式群发。
func (a *App) botsTest(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok || !a.requireAction(w, s, "byok.manage") || !demoGuard(w, s) {
		return
	}
	var body struct {
		ID     string `json:"id"`
		ChatID string `json:"chatId"`
		Text   string `json:"text"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if os.Getenv("BEACON_BOT_TEST_SEND") != "1" {
		httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_migrated", "error": "bot 测试发送闸未开：需 BEACON_BOT_TEST_SEND=1 且使用测试应用/测试群（防误发正式群）"})
		return
	}
	if strings.TrimSpace(body.ChatID) == "" {
		setFail(w, "需指定测试群 chatId")
		return
	}
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	rec, _ := ss.BotGet(r.Context(), s.WorkspaceID, body.ID)
	if rec == nil {
		setFail(w, "机器人不存在")
		return
	}
	secs := a.readBotSecretsMap(rec.SecretsEnc)
	get := func(k string) string { v, _ := secs[k].(string); return v }
	sender := botTestSenderOverride
	if sender == nil {
		sender = &bot.PlatformSender{Lookup: func(context.Context, string) (bot.SendCredentials, bool) {
			return bot.SendCredentials{Provider: rec.Provider, AppID: get("appId"), AppSecret: get("appSecret"),
				CorpID: get("corpId"), AgentID: get("agentId"), SessionWebhook: get("sessionWebhook")}, true
		}}
	}
	text := firstNonEmpty(body.Text, "烽火台 Go 测试消息（可忽略）")
	if err := sender.Send(r.Context(), bot.ChatKey{IntegrationID: rec.ID, ChatID: body.ChatID}, text); err != nil {
		setFail(w, "测试发送失败："+truncRunes(err.Error(), 160))
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "detail": "已向测试群发送一条测试消息"})
}

// botsSyncChats 飞书群列表同步（GET /im/v1/chats）；其余平台回具体闸门（平台无同口径列表 API）。
func (a *App) botsSyncChats(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok || !a.requireAction(w, s, "byok.manage") || !demoGuard(w, s) {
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
	rec, _ := ss.BotGet(r.Context(), s.WorkspaceID, body.ID)
	if rec == nil {
		setFail(w, "机器人不存在")
		return
	}
	if rec.Provider != "feishu" {
		httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_migrated",
			"error": rec.Provider + " 无群列表同步口径：需该平台会话列表 API 联调（钉钉/企微待平台通道）"})
		return
	}
	secs := a.readBotSecretsMap(rec.SecretsEnc)
	appID, _ := secs["appId"].(string)
	appSecret, _ := secs["appSecret"].(string)
	if appID == "" || appSecret == "" {
		httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_migrated", "error": "飞书机器人未配 appId/appSecret，无法同步群列表"})
		return
	}
	fc := bot.NewFeishuClient(feishuBaseOverride, nil)
	token, errText := fc.TenantAccessToken(r.Context(), appID, appSecret)
	if errText != "" {
		setFail(w, "飞书换 token 失败："+errText)
		return
	}
	chats, err := fc.ListChats(r.Context(), token)
	if err != nil {
		setFail(w, "同步群列表失败："+truncRunes(err.Error(), 160))
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "chats": chats, "count": len(chats)})
}

// feishuBaseOverride 供契约测试注入 fake 飞书（生产空 → 官方域名）。
var feishuBaseOverride string

// ── automation run-now ──

func (a *App) automationRunNow(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	if os.Getenv("BEACON_GO_WORKER_ENABLED") != "1" {
		httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_migrated", "error": "自动化立即执行闸未开：需 BEACON_GO_WORKER_ENABLED=1（防与 TS worker 双跑）"})
		return
	}
	var body struct {
		JobName string `json:"jobName"`
		Name    string `json:"name"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	name := firstNonEmpty(body.JobName, body.Name)
	if name == "" {
		setFail(w, "需指定 jobName")
		return
	}
	detail, err := jobs.BuildRegistry(&jobs.Deps{}).Run(r.Context(), name, nil)
	if err != nil {
		setFail(w, err.Error())
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "jobName": name, "detail": detail})
}

// ── 短信发码 ──

// smsSenderOverride 供契约测试注入（生产 nil → sms.FromEnv）。
var smsSenderOverride sms.Sender

func (a *App) requestBindCode(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok || !demoGuard(w, s) {
		return
	}
	var body struct {
		Phone string `json:"phone"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	phone := strings.TrimSpace(body.Phone)
	if !phoneRe.MatchString(phone) {
		setFail(w, "手机号格式不对")
		return
	}
	sender := smsSenderOverride
	if sender == nil {
		cfg, missing := sms.FromEnv()
		if cfg == nil {
			httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_migrated",
				"error": "短信发码未配置：缺 " + strings.Join(missing, "/") + "（只列配置名，待联调）"})
			return
		}
		sender = cfg
	}
	if !authRateOK("bind-sms-ip:"+clientIP(r), 10, 15*time.Minute) || !authRateOK("bind-sms-phone:"+phone, 5, 24*time.Hour) || !authRateOK("bind-sms-cool:"+phone, 1, 60*time.Second) {
		httpx.JSON(w, 429, map[string]any{"ok": false, "error": "发送过于频繁，请稍后再试"})
		return
	}
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	n, _ := rand.Int(rand.Reader, big.NewInt(900000))
	code := fmt.Sprintf("%06d", 100000+int(n.Int64()))
	if err := sender.SendCode(r.Context(), phone, code); err != nil {
		setFail(w, "短信发送失败："+truncRunes(err.Error(), 160))
		return
	}
	if err := ss.CreateCode(r.Context(), phone, code, "bind", time.Now().Add(10*time.Minute)); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "detail": "验证码已发送"})
}

// ── 注销执行（双闸） ──

func (a *App) accountDeleteExecute(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok || !demoGuard(w, s) {
		return
	}
	if s.Role != "owner" {
		httpx.JSON(w, 403, map[string]any{"ok": false, "error": "仅组织所有者可执行整租户注销"})
		return
	}
	var body struct {
		Confirm string `json:"confirm"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if os.Getenv("BEACON_GO_DELETION_ENABLED") != "1" || (a.Cfg.IsProd() && os.Getenv("BEACON_GO_DELETION_ALLOW_PROD") != "1") {
		httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_migrated",
			"error": "注销执行默认关闭：需 BEACON_GO_DELETION_ENABLED=1（生产另需 BEACON_GO_DELETION_ALLOW_PROD=1），只允许在可写副本/测试租户演练"})
		return
	}
	if body.Confirm != "DELETE" {
		setFail(w, "需传 confirm=DELETE 确认注销（不可撤销）")
		return
	}
	ex, ok := a.Store.(store.DeletionExecutor)
	if !ok {
		notMigrated(w, "deletion executor store")
		return
	}
	counts, err := ex.ExecuteDeletion(r.Context(), s.TenantID, s.WorkspaceID, s.AccountID, s.MemberID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "counts": counts})
}

// ── chatgpt device-code 五路由 ──

// chatgptAuthBaseOverride 供契约测试注入（生产空 → https://auth.openai.com）。
var chatgptAuthBaseOverride string

func chatgptBase() string {
	if chatgptAuthBaseOverride != "" {
		return strings.TrimRight(chatgptAuthBaseOverride, "/")
	}
	return "https://auth.openai.com"
}

func (a *App) chatgptStartLogin(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok || !a.requireAction(w, s, "byok.manage") || !demoGuard(w, s) {
		return
	}
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, chatgptBase()+"/api/accounts/deviceauth/usercode", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		setFail(w, "设备码申请失败："+truncRunes(err.Error(), 120))
		return
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var v struct {
		DeviceAuthID string `json:"device_auth_id"`
		UserCode     string `json:"user_code"`
		Interval     int    `json:"interval"`
	}
	_ = json.Unmarshal(data, &v)
	if v.DeviceAuthID == "" || v.UserCode == "" {
		setFail(w, "OpenAI 返回的设备码不完整")
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "deviceAuthId": v.DeviceAuthID, "userCode": v.UserCode,
		"verifyUrl": chatgptBase() + "/codex/device", "intervalSec": v.Interval})
}

func (a *App) chatgptPollLogin(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok || !a.requireAction(w, s, "byok.manage") || !demoGuard(w, s) {
		return
	}
	var body struct {
		DeviceAuthID string `json:"deviceAuthId"`
		UserCode     string `json:"userCode"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	payload, _ := json.Marshal(map[string]string{"device_auth_id": body.DeviceAuthID, "user_code": body.UserCode})
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, chatgptBase()+"/api/accounts/deviceauth/token", strings.NewReader(string(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		setFail(w, "轮询失败："+truncRunes(err.Error(), 120))
		return
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	var v struct {
		AuthorizationCode string `json:"authorization_code"`
		CodeVerifier      string `json:"code_verifier"`
		Error             string `json:"error"`
	}
	_ = json.Unmarshal(data, &v)
	if v.AuthorizationCode == "" {
		// 未完成授权是正常中间态，如实回 pending 不假装 done。
		httpx.JSON(w, 200, map[string]any{"ok": true, "status": "pending"})
		return
	}
	// 拿到 authorization_code 后需再换 token 并加密落渠道行；换 token 的 redirect/客户端口径待测试账号联调，
	// 此处明确回 need_exchange，不把 code 当成已登录。
	httpx.JSON(w, 200, map[string]any{"ok": true, "status": "need_exchange", "detail": "已授权，待换 token 落库（需 ChatGPT 测试账号联调）"})
}

func (a *App) chatgptImportCLI(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if _, ok := a.requireSession(w, r); !ok {
		return
	}
	// 读本机 Codex CLI 凭据属整机本机面：服务器形态明确闸门，本机 token 绝不经此接口外传到远端。
	if a.Cfg.Edition == "saas" {
		httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_migrated", "error": "import-cli 仅整机版可用（需本机 Codex CLI 登录态，待整机联调）"})
		return
	}
	httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_migrated", "error": "import-cli 未组装本机 CLI 读取：需整机测试环境与 ChatGPT 测试账号联调"})
}

func (a *App) chatgptSetModel(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok || !a.requireAction(w, s, "byok.manage") || !demoGuard(w, s) {
		return
	}
	var body struct {
		Model string `json:"model"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if strings.TrimSpace(body.Model) == "" {
		setFail(w, "模型为空")
		return
	}
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	rows, _ := ss.ProvidersForLLM(r.Context(), s.TenantID)
	for _, row := range rows {
		if row.Vendor == "chatgpt" {
			// 借 ProviderSetRouting 落 model 选择（routing.model），渠道行本身的 model 更新待渠道写面扩展。
			_ = ss.ProviderSetRouting(r.Context(), row.ID, fmt.Sprintf(`{"model":%q}`, body.Model))
			httpx.JSON(w, 200, map[string]any{"ok": true, "model": body.Model})
			return
		}
	}
	httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_migrated", "error": "尚无 chatgpt 渠道：需先完成 device-code 登录（待 ChatGPT 测试账号联调）"})
}

func (a *App) chatgptDisconnect(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok || !a.requireAction(w, s, "byok.manage") || !demoGuard(w, s) {
		return
	}
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	rows, _ := ss.ProvidersForLLM(r.Context(), s.TenantID)
	for _, row := range rows {
		if row.Vendor == "chatgpt" {
			if err := ss.ProviderDelete(r.Context(), s.TenantID, row.ID); err == nil {
				httpx.JSON(w, 200, map[string]any{"ok": true})
				return
			}
		}
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "detail": "无 chatgpt 渠道可断开"})
}

// ── desktop update ──

func (a *App) desktopCheckUpdate(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if _, ok := a.requireSession(w, r); !ok {
		return
	}
	var body struct {
		CurrentVersion string `json:"currentVersion"`
		Version        string `json:"version"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	latest := a.desktopLatestVersion()
	cur := firstNonEmpty(body.CurrentVersion, body.Version)
	httpx.JSON(w, 200, map[string]any{"ok": true, "latest": latest, "current": cur, "updateAvailable": latest != "" && cur != "" && latest != cur})
}

func (a *App) desktopStartUpdate(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if _, ok := a.requireSession(w, r); !ok {
		return
	}
	httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_migrated",
		"error": "整机更新执行（下载/校验/重启）未组装：需整机更新通道 BEACON_APPLIANCE_UPDATE_*（待整机联调，绝不在 SaaS 远端触发重启）"})
}

func (a *App) desktopLatestVersion() string {
	// 与 ingest/version 同源：读 downloads 清单。
	data, err := os.ReadFile(a.Cfg.DownloadsDir + "/downloads.manifest.json")
	if err != nil {
		return ""
	}
	var m struct {
		Latest string `json:"latest"`
	}
	_ = json.Unmarshal(data, &m)
	return m.Latest
}

var _ = bot.ErrSendNotMigrated

// ── test-publish-credential wechat 分支 ──

// wechatTokenBaseOverride 供契约测试注入（生产空 → https://api.weixin.qq.com）。
var wechatTokenBaseOverride string

func (a *App) testWechatPublishCred(w http.ResponseWriter, r *http.Request, cred *store.PublishCred) {
	if cred.TokenEnc == nil || *cred.TokenEnc == "" {
		setFail(w, "还没配置微信凭证")
		return
	}
	secret, err := secrets.Decrypt(*cred.TokenEnc, a.Cfg.MasterKey, a.Cfg.IsProd())
	if err != nil || secret == "" {
		setFail(w, "凭证无法解密（BEACON_MASTER_KEY）")
		return
	}
	base := wechatTokenBaseOverride
	if base == "" {
		base = "https://api.weixin.qq.com"
	}
	u := base + "/cgi-bin/token?grant_type=client_credential&appid=" + url.QueryEscape(cred.AppID) + "&secret=" + url.QueryEscape(secret)
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, u, nil)
	if err != nil {
		setFail(w, "微信换 token 失败：请求构造失败")
		return
	}
	cli := &http.Client{Timeout: 15 * time.Second}
	resp, err := cli.Do(req)
	if err != nil {
		setFail(w, "微信换 token 失败：网络错误")
		return
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var v struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		ErrCode     int    `json:"errcode"`
		ErrMsg      string `json:"errmsg"`
	}
	_ = json.Unmarshal(data, &v)
	if v.AccessToken == "" {
		setFail(w, fmt.Sprintf("微信换 token 失败：%d %s", v.ErrCode, v.ErrMsg))
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "detail": fmt.Sprintf("微信 access_token 换取成功（有效期 %d 秒，token 不回显）", v.ExpiresIn)})
}
