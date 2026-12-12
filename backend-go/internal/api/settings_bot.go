package api

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/secrets"
	"iyunci.cn/beacon/internal/store"
)

// ── bot 集成保存/开关/删除/绑智能体 ──

var botSupported = map[string]string{"feishu": "飞书 / Lark", "dingtalk": "钉钉", "wecom": "企业微信", "wechat": "微信", "wechat_kf": "微信客服（企业微信）", "wecom_aibot": "企微智能机器人", "telegram": "Telegram", "slack": "Slack"}
var botReplyOnly = map[string]bool{"wechat": true, "wechat_kf": true, "wecom_aibot": true}
var pushEventKeys = map[string]bool{"daily_recommend": true, "hot_ready": true, "compliance_alert": true, "learning_summary": true, "performance_alert": true, "review_ready": true, "plan_expiry": true, "agent_done": true}
var botCommandKeys = map[string]bool{"chat": true, "analyze": true, "clip": true, "topic": true, "crawl": true, "hot": true, "optimize": true, "account": true, "dispatch": true, "help": true}

func sanitizeAllowCommands(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, k := range in {
		if botCommandKeys[k] && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}

func (a *App) readBotSecretsMap(enc string) map[string]any {
	out := map[string]any{}
	if enc == "" {
		return out
	}
	plain, err := secrets.Decrypt(enc, a.Cfg.MasterKey, a.Cfg.IsProd())
	if err != nil || plain == "" {
		return out
	}
	_ = json.Unmarshal([]byte(plain), &out)
	return out
}

func (a *App) writeBotSecretsMap(w http.ResponseWriter, m map[string]any) (string, bool) {
	b, _ := json.Marshal(m)
	return a.encryptSecret(w, string(b))
}

func (a *App) botTemplateVisible(r *http.Request, tenantID, id string) bool {
	if ws, ok := a.Store.(store.WorkflowsStore); ok {
		t, _ := ws.TemplateVisible(r.Context(), tenantID, id, false)
		return t != nil
	}
	return false
}

type botSaveBody struct {
	ID                string    `json:"id"`
	Provider          string    `json:"provider"`
	Label             string    `json:"label"`
	BotMode           string    `json:"botMode"`
	WebhookURL        string    `json:"webhookUrl"`
	SignSecret        string    `json:"signSecret"`
	PushEvents        []string  `json:"pushEvents"`
	PushSchedule      string    `json:"pushSchedule"`
	AllowCommands     *[]string `json:"allowCommands"`
	AppID             string    `json:"appId"`
	AppSecret         string    `json:"appSecret"`
	VerificationToken string    `json:"verificationToken"`
	EncryptKey        string    `json:"encryptKey"`
	AgentID           string    `json:"agentId"`
	AgentTemplateID   *string   `json:"agentTemplateId"`
}

func (a *App) botAgentTemplateCheck(w http.ResponseWriter, r *http.Request, s *store.Session, body botSaveBody) (*string, bool) {
	// 返回 (值, 是否继续)：AgentTemplateID 为 nil 表示不改动（返回 nil 且继续，调用方按 existing 保留）。
	if body.AgentTemplateID == nil {
		return nil, true
	}
	clean := strings.TrimSpace(*body.AgentTemplateID)
	if clean == "" {
		var np *string
		return np, true
	}
	if !a.botTemplateVisible(r, s.TenantID, clean) {
		setFail(w, "选的智能体不存在或不属于当前工作区")
		return nil, false
	}
	return &clean, true
}

func (a *App) settingsBotSave(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	var body botSaveBody
	_ = json.NewDecoder(r.Body).Decode(&body)
	provider := strings.TrimSpace(body.Provider)
	if _, known := botSupported[provider]; !known {
		setFail(w, "暂不支持该平台机器人")
		return
	}
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	var existing *store.BotRec
	if body.ID != "" {
		existing, _ = ss.BotGet(r.Context(), s.WorkspaceID, body.ID)
		if existing == nil {
			setFail(w, "集成不存在")
			return
		}
	}
	agentVal, cont := a.botAgentTemplateCheck(w, r, s, body)
	if !cont {
		return
	}
	// wechat iLink：只改名称/智能体/白名单，凭据来自扫码。
	if provider == "wechat" {
		if existing == nil {
			setFail(w, "微信机器人要先扫码绑定（在渠道卡点「接入」）")
			return
		}
		rec := *existing
		if strings.TrimSpace(body.Label) != "" {
			rec.Label = strings.TrimSpace(body.Label)
		}
		if body.AllowCommands != nil {
			cmds := append(sanitizeAllowCommands(*body.AllowCommands), "help")
			b, _ := json.Marshal(dedupStr(cmds))
			rec.AllowCommands = string(b)
		}
		if body.AgentTemplateID != nil {
			rec.AgentTemplateID = agentVal
		}
		_ = ss.BotUpdate(r.Context(), rec.ID, rec)
		httpx.JSON(w, 200, map[string]any{"ok": true})
		return
	}
	prevSecrets := map[string]any{}
	if existing != nil {
		prevSecrets = a.readBotSecretsMap(existing.SecretsEnc)
	}
	// wecom_aibot：BotID+Secret，长连接。
	if provider == "wecom_aibot" {
		botID := strings.TrimPrefix(strings.TrimSpace(body.AppID), "wxaibot_")
		getStr := func(k string) string { v, _ := prevSecrets[k].(string); return v }
		if botID == "" {
			botID = getStr("aibotId")
		}
		secretIn := strings.TrimSpace(body.AppSecret)
		if secretIn == "" {
			secretIn = getStr("aibotSecret")
		}
		if botID == "" {
			setFail(w, "填企微智能机器人的 BotID（管理后台「智能机器人 → API 模式 → 长连接」）")
			return
		}
		if secretIn == "" {
			setFail(w, "填 Secret（与 BotID 同一处复制）")
			return
		}
		inbound := "wxaibot_" + botID
		if dup, _ := ss.BotByInboundKey(r.Context(), inbound); dup != nil && (existing == nil || dup.ID != existing.ID) {
			setFail(w, "这个 BotID 已经接在别的记录上了——同一个机器人只能有一条连接")
			return
		}
		prevSecrets["aibotId"] = botID
		prevSecrets["aibotSecret"] = secretIn
		if _, has := prevSecrets["boundMemberId"]; !has {
			prevSecrets["boundMemberId"] = s.MemberID
		}
		enc, ok2 := a.writeBotSecretsMap(w, prevSecrets)
		if !ok2 {
			return
		}
		rec := store.BotRec{WorkspaceID: s.WorkspaceID, Provider: provider, SecretsEnc: enc, PushEvents: "[]", PushSchedule: "09:00", AllowCommands: `["help"]`}
		if existing != nil {
			rec = *existing
			rec.SecretsEnc = enc
			rec.PushEvents = "[]"
		}
		if strings.TrimSpace(body.Label) != "" {
			rec.Label = strings.TrimSpace(body.Label)
		} else if rec.Label == "" {
			rec.Label = "企微智能机器人"
		}
		rec.WebhookURL = nil
		rec.InboundKey = &inbound
		if body.AllowCommands != nil {
			b, _ := json.Marshal(dedupStr(append(sanitizeAllowCommands(*body.AllowCommands), "help")))
			rec.AllowCommands = string(b)
		}
		if body.AgentTemplateID != nil {
			rec.AgentTemplateID = agentVal
		}
		if existing != nil {
			_ = ss.BotUpdate(r.Context(), rec.ID, rec)
		} else {
			_, _ = ss.BotCreate(r.Context(), rec)
		}
		httpx.JSON(w, 200, map[string]any{"ok": true})
		return
	}
	// 通用路：webhook 与 app 互斥。
	mode := body.BotMode
	if provider == "wechat_kf" {
		mode = "app"
	}
	webhookURL := ""
	if mode != "app" {
		webhookURL = strings.TrimSpace(body.WebhookURL)
	}
	appID := ""
	if mode != "webhook" {
		appID = strings.TrimSpace(body.AppID)
	}
	if provider == "wechat_kf" {
		appID = strings.TrimSuffix(appID, "_kf")
	}
	if webhookURL == "" && appID == "" {
		setFail(w, "至少填一项：出站 webhook 地址，或入站 App ID")
		return
	}
	if webhookURL != "" && provider == "feishu" && !regexp.MustCompile(`^https://open\.feishu\.cn/open-apis/bot/v2/hook/`).MatchString(webhookURL) {
		setFail(w, "webhook 地址应形如 https://open.feishu.cn/open-apis/bot/v2/hook/xxxx")
		return
	}
	if webhookURL != "" && provider == "dingtalk" && !regexp.MustCompile(`^https://oapi\.dingtalk\.com/robot/send\?`).MatchString(webhookURL) {
		setFail(w, "webhook 地址应形如 https://oapi.dingtalk.com/robot/send?access_token=xxxx")
		return
	}
	if webhookURL != "" && provider == "wecom" && !regexp.MustCompile(`^https://qyapi\.weixin\.qq\.com/cgi-bin/webhook/send\?`).MatchString(webhookURL) {
		setFail(w, "webhook 地址应形如 https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=xxxx")
		return
	}
	pushEvents := []string{}
	if !botReplyOnly[provider] {
		for _, e := range body.PushEvents {
			if pushEventKeys[e] {
				pushEvents = append(pushEvents, e)
			}
		}
	}
	pushSchedule := strings.TrimSpace(body.PushSchedule)
	if pushSchedule == "" {
		pushSchedule = "09:00"
	}
	setOrKeep := func(cur any, in string) any {
		if strings.TrimSpace(in) != "" {
			return strings.TrimSpace(in)
		}
		return cur
	}
	if v := setOrKeep(prevSecrets["signSecret"], body.SignSecret); v != nil {
		prevSecrets["signSecret"] = v
	}
	if v := setOrKeep(prevSecrets["appSecret"], body.AppSecret); v != nil {
		prevSecrets["appSecret"] = v
	}
	if v := setOrKeep(prevSecrets["verificationToken"], body.VerificationToken); v != nil {
		prevSecrets["verificationToken"] = v
	}
	if v := setOrKeep(prevSecrets["encryptKey"], body.EncryptKey); v != nil {
		prevSecrets["encryptKey"] = v
	}
	if provider == "wecom" || provider == "wechat_kf" {
		if appID != "" {
			prevSecrets["corpId"] = appID
		}
	}
	if v := setOrKeep(prevSecrets["agentId"], body.AgentID); v != nil {
		prevSecrets["agentId"] = v
	}
	var inbound *string
	if appID != "" {
		inbound = &appID
	}
	agentIDVal := strings.TrimSpace(body.AgentID)
	if provider == "wecom" && appID != "" && agentIDVal != "" {
		k := appID + "_" + agentIDVal
		inbound = &k
	}
	if provider == "wechat_kf" {
		if appID == "" {
			setFail(w, "微信客服需要填企业 CorpID")
			return
		}
		k := appID + "_kf"
		inbound = &k
	}
	enc, ok2 := a.writeBotSecretsMap(w, prevSecrets)
	if !ok2 {
		return
	}
	evJSON, _ := json.Marshal(pushEvents)
	rec := store.BotRec{
		WorkspaceID: s.WorkspaceID, Provider: provider, SecretsEnc: enc,
		PushEvents: string(evJSON), PushSchedule: pushSchedule, AllowCommands: "[]",
	}
	if existing != nil {
		rec = *existing
		rec.Provider = provider
		rec.SecretsEnc = enc
		rec.PushEvents = string(evJSON)
		rec.PushSchedule = pushSchedule
	}
	label := strings.TrimSpace(body.Label)
	if label != "" {
		rec.Label = label
	} else if rec.Label == "" {
		rec.Label = botSupported[provider]
	}
	if webhookURL != "" {
		rec.WebhookURL = &webhookURL
	} else {
		rec.WebhookURL = nil
	}
	rec.InboundKey = inbound
	if body.AllowCommands != nil {
		b, _ := json.Marshal(dedupStr(append(sanitizeAllowCommands(*body.AllowCommands), "help")))
		rec.AllowCommands = string(b)
	}
	if body.AgentTemplateID != nil {
		rec.AgentTemplateID = agentVal
	}
	if existing != nil {
		if err := ss.BotUpdate(r.Context(), rec.ID, rec); err != nil {
			setFail(w, "保存失败")
			return
		}
	} else {
		if _, err := ss.BotCreate(r.Context(), rec); err != nil {
			// inboundKey 全局唯一冲突（同 TS 文案近似：PG 唯一违例）
			if strings.Contains(err.Error(), "unique") || strings.Contains(err.Error(), "duplicate") || strings.Contains(err.Error(), "23505") {
				setFail(w, "该 App ID 已被其它工作区绑定")
				return
			}
			setFail(w, "保存失败")
			return
		}
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func dedupStr(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, v := range in {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func (a *App) settingsBotToggle(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	var body struct {
		ID      string `json:"id"`
		Enabled bool   `json:"enabled"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	_ = ss.BotToggle(r.Context(), s.WorkspaceID, body.ID, body.Enabled)
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) settingsBotDelete(w http.ResponseWriter, r *http.Request, _ map[string]string) {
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
	_ = ss.BotDelete(r.Context(), s.WorkspaceID, body.ID)
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) settingsBotSetAgent(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	var body struct {
		ID         string  `json:"id"`
		TemplateID *string `json:"templateId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	var clean *string
	if body.TemplateID != nil && strings.TrimSpace(*body.TemplateID) != "" {
		c := strings.TrimSpace(*body.TemplateID)
		if !a.botTemplateVisible(r, s.TenantID, c) {
			setFail(w, "这个智能体不存在或不属于当前工作区")
			return
		}
		clean = &c
	}
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	done, _ := ss.BotSetAgent(r.Context(), s.WorkspaceID, body.ID, clean)
	if !done {
		setFail(w, "机器人不存在")
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}
