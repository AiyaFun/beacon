package api

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"iyunci.cn/beacon/internal/bot"
	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// BotStore 由 main 注入（记忆版供测试，PG 版见 store.BotIntegrationLookup——secrets 解密未迁时返回空 secrets）。
type BotLookup interface {
	LookupIntegration(key, provider string) (*bot.Integration, error)
}

var botStore BotLookup

func (a *App) SetBotStore(s BotLookup) { botStore = s }

func (a *App) botWebhook(w http.ResponseWriter, r *http.Request, params map[string]string) {
	// provider 从路径中段取: /api/bot/{provider}/events/{key}
	seg := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	provider := ""
	if len(seg) >= 3 {
		provider = seg[2]
	}
	key := params["key"]
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if botStore == nil {
		notMigrated(w, "bot integration lookup")
		return
	}
	integ, err := botStore.LookupIntegration(key, provider)
	if err != nil || integ == nil {
		httpx.JSON(w, 404, map[string]any{"code": 404, "msg": "unknown app"})
		return
	}
	if !integ.Enabled {
		httpx.JSON(w, 200, map[string]any{"code": 0, "msg": "disabled"})
		return
	}
	if integ.SecretsUnreadable {
		// secretsEnc 解不开（主密钥未配/不符）：强校验字段拿不到，拒绝处理而非跳过验签。
		httpx.JSON(w, 503, map[string]any{"ok": false, "code": "secrets_unavailable", "error": "bot secrets 解密不可用，已拒绝处理"})
		return
	}
	switch provider {
	case "feishu":
		origRaw := raw
		var outer map[string]any
		_ = json.Unmarshal(raw, &outer)
		if enc, ok := outer["encrypt"].(string); ok && enc != "" {
			if integ.EncryptKey == "" {
				httpx.JSON(w, 200, map[string]any{"code": 400, "msg": "encrypt key missing"})
				return
			}
			dec, err := bot.FeishuDecrypt(integ.EncryptKey, enc)
			if err != nil {
				httpx.JSON(w, 200, map[string]any{"code": 400})
				return
			}
			raw = dec
			outer = nil
			_ = json.Unmarshal(raw, &outer)
		}
		if outer["type"] == "url_verification" {
			if integ.VerificationToken != "" && outer["token"] != integ.VerificationToken {
				httpx.JSON(w, 401, map[string]any{"code": 401, "msg": "bad token"})
				return
			}
			httpx.JSON(w, 200, map[string]any{"challenge": outer["challenge"]})
			return
		}
		if integ.EncryptKey != "" {
			sig := r.Header.Get("X-Lark-Signature")
			if sig == "" || !bot.FeishuVerify(r.Header.Get("X-Lark-Request-Timestamp"), r.Header.Get("X-Lark-Request-Nonce"), integ.EncryptKey, origRaw, sig) {
				httpx.JSON(w, 200, map[string]any{"code": 401})
				return
			}
		}
		if integ.VerificationToken != "" {
			hdr, ok := outer["header"].(map[string]any)
			if !ok || hdr["token"] != integ.VerificationToken {
				httpx.JSON(w, 200, map[string]any{"code": 401})
				return
			}
		}
		if hdr, ok := outer["header"].(map[string]any); ok && hdr["event_type"] != "im.message.receive_v1" {
			httpx.JSON(w, 200, map[string]any{"code": 0})
			return
		}
		a.feishuMessage(w, r, integ, outer)
		return
	case "wechat-kf", "wecom":
		a.wecomWebhook(w, r, provider, integ, raw)
		return
	default: // dingtalk
		a.dingtalkWebhook(w, r, integ, raw)
		return
	}
}

// SSE: 框架已就绪（Flusher+心跳+data: 帧与 TS 形状一致），上游 LLM 网关未迁前 501，避免假流。
func (a *App) sseStubReal(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	notMigrated(w, "SSE 上游（LLM 网关） "+r.URL.Path)
}
func WriteSSE(w http.ResponseWriter, events <-chan string) error {
	fl, ok := w.(http.Flusher)
	if !ok {
		return fmt.Errorf("no flusher")
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	for e := range events {
		if _, err := fmt.Fprintf(w, "data: %s\n\n", e); err != nil {
			return err
		}
		fl.Flush()
	}
	_, err := fmt.Fprint(w, "data: [DONE]\n\n")
	fl.Flush()
	return err
}

var _ = strings.TrimSpace

var botSeen = bot.NewSeenSet()

// botInboundSvc 入站服务：会话存储进程内实现（契约/单机），AllowOf/AccountsOf
// 未接线（白名单空=全开；账号类命令走引擎闸门）。
var botInboundSvc = &bot.InboundService{Store: bot.NewMemoryConversationStore()}

// botMemConv 无 PG 时的会话存储兜底（契约/单机）；有 PG 时用 BotConversation 表实现。
var botMemConv = bot.NewMemoryConversationStore()

// botReplySender 飞书/钉钉的主动发送端：生产默认未迁（如实 501），契约测试注入 FakeSender 验证回复文本。
var botReplySender bot.ReplySender = bot.NotMigratedSender{}

func (a *App) botConvStore() bot.ConversationStore {
	if cs, ok := a.Store.(bot.ConversationStore); ok {
		return cs
	}
	return botMemConv
}

// botServiceFor 按集成组装入站服务：会话存储（PG 优先）、白名单与账号表接线、自由对话接 llm 上游层。
// dispatch 不在此接线：派活要成员身份绑定（OA 身份→memberId）后才能按其权限起 run，未就位前回 ErrNeedsEngine。
func (a *App) botServiceFor(integ *bot.Integration) *bot.InboundService {
	svc := &bot.InboundService{
		Store:    a.botConvStore(),
		AllowOf:  func(string) []string { return integ.AllowCommands },
		Chat:     a.botChatFunc(integ),
		Dispatch: botDispatcher{a: a, integ: integ},
	}
	if data, ok := a.Store.(store.AgentData); ok {
		svc.AccountsOf = func(workspaceID string) []bot.AccountChoice {
			rows, err := data.ListAgentAccounts(context.Background(), workspaceID)
			if err != nil {
				return nil
			}
			out := []bot.AccountChoice{}
			for _, acc := range rows {
				out = append(out, bot.AccountChoice{ID: acc.ID, Name: acc.Name, Platform: acc.Platform})
			}
			return out
		}
	}
	return svc
}

// botChatFunc 自由对话：系统提示+账号上下文（指纹/素材/记忆，复用 studioAccountText）+会话轮次，走 llm 上游层。
// 无可用渠道回 ErrNeedsEngine，绝不拿示例内容冒充回复。
func (a *App) botChatFunc(integ *bot.Integration) bot.ChatFunc {
	return func(ctx context.Context, req bot.ChatRequest) (string, error) {
		sys := "你是烽火台的运营助手，在群里和用户对话。回答简短、口语化；不知道就如实说，不要编造数据。"
		if req.AccountID != "" {
			if acct := a.studioAccountText(ctx, &store.Session{WorkspaceID: req.WorkspaceID, AccountID: req.AccountID}, "", 1200); acct != "" {
				sys += "\n\n【账号上下文】\n" + acct
			}
		}
		msgs := []llm.Message{{Role: "system", Content: sys}}
		for _, t := range req.Turns {
			msgs = append(msgs, llm.Message{Role: t.Role, Content: t.Content})
		}
		msgs = append(msgs, llm.Message{Role: "user", Content: req.Text})
		if llmUpstreamOverride != nil {
			return llmUpstreamOverride.Complete(ctx, llm.Request{Fn: "chat", Messages: msgs})
		}
		tws, ok := a.Store.(interface {
			TenantOfWorkspace(context.Context, string) (string, error)
		})
		if !ok {
			return "", bot.ErrNeedsEngine
		}
		tenant, err := tws.TenantOfWorkspace(ctx, req.WorkspaceID)
		if err != nil || tenant == "" {
			return "", bot.ErrNeedsEngine
		}
		sess := &store.Session{TenantID: tenant, WorkspaceID: req.WorkspaceID, AccountID: req.AccountID}
		gw, res, ok := a.gatewayParts(ctx, sess)
		if !ok {
			return "", bot.ErrNeedsEngine
		}
		result, err := gw.Complete(ctx, tenant, res, llm.Request{Fn: "chat", Messages: msgs}, "")
		if err != nil {
			return "", err
		}
		if result.Mocked {
			return "", bot.ErrNeedsEngine
		}
		return result.Text, nil
	}
}

func plainText(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

// wecomWebhook 企业微信/微信客服（WXBizMsgCrypt）：GET 握手验签+解密回明文；
// POST 验签→解密→只认文本→去重→入站引擎闸门（handleInbound 执行体未迁，验过签后 501，不假装已回）。
func (a *App) wecomWebhook(w http.ResponseWriter, r *http.Request, provider string, integ *bot.Integration, raw []byte) {
	q := r.URL.Query()
	msgSignature, timestamp, nonce := q.Get("msg_signature"), q.Get("timestamp"), q.Get("nonce")
	if r.Method == http.MethodGet {
		echostr := q.Get("echostr")
		if integ.VerificationToken == "" || integ.EncryptKey == "" {
			plainText(w, 500, "config missing")
			return
		}
		if bot.WecomSignature(integ.VerificationToken, timestamp, nonce, echostr) != msgSignature {
			plainText(w, 401, "bad signature")
			return
		}
		plain, err := bot.WecomDecrypt(integ.EncryptKey, echostr)
		if err != nil {
			plainText(w, 400, "decrypt failed")
			return
		}
		plainText(w, 200, plain)
		return
	}
	encrypt := bot.WecomExtractXML(string(raw), "Encrypt")
	if encrypt == "" {
		plainText(w, 200, "success")
		return
	}
	if integ.VerificationToken != "" && bot.WecomSignature(integ.VerificationToken, timestamp, nonce, encrypt) != msgSignature {
		plainText(w, 401, "bad signature")
		return
	}
	if integ.EncryptKey == "" {
		plainText(w, 200, "success")
		return
	}
	inner, err := bot.WecomDecrypt(integ.EncryptKey, encrypt)
	if err != nil {
		plainText(w, 200, "success")
		return
	}
	if bot.WecomExtractXML(inner, "MsgType") != "text" {
		plainText(w, 200, "success")
		return
	}
	text := strings.TrimSpace(bot.WecomExtractXML(inner, "Content"))
	if text == "" {
		plainText(w, 200, "success")
		return
	}
	msgID := bot.WecomExtractXML(inner, "MsgId")
	if msgID != "" && !botSeen.MarkSeen(integ.ID, provider+":"+msgID) {
		plainText(w, 200, "success")
		return
	}
	// 入站接线：纯回复（帮助/拒绝/身份安全话术/会话命令）经企微被动回复
	// （响应体加密 XML，无需 access_token）当场回；执行体未迁的回 501。
	// 会话存储为进程内实现（BotConversation PG 未接），账号表未接线时
	// /账号 类命令走 ErrNeedsEngine 闸门——webhook 仍非生产承接（TS 为准）。
	fromUser := bot.WecomExtractXML(inner, "FromUserName")
	toUser := bot.WecomExtractXML(inner, "ToUserName")
	reply, herr := a.botServiceFor(integ).Handle(r.Context(), integ.WorkspaceID, text, bot.InboundContext{
		Provider: provider, IntegrationID: integ.ID, ChatID: fromUser, SenderID: fromUser,
	})
	if herr != nil {
		notMigrated(w, provider+" handleInbound（执行体未迁）")
		return
	}
	replyTs := strconv.FormatInt(time.Now().Unix(), 10)
	nonceB := make([]byte, 8)
	_, _ = rand.Read(nonceB)
	replyNonce := fmt.Sprintf("%x", nonceB)
	rnd := make([]byte, 16)
	_, _ = rand.Read(rnd)
	innerReply := "<xml><ToUserName><![CDATA[" + fromUser + "]]></ToUserName><FromUserName><![CDATA[" + toUser +
		"]]></FromUserName><CreateTime>" + replyTs + "</CreateTime><MsgType><![CDATA[text]]></MsgType><Content><![CDATA[" + reply + "]]></Content></xml>"
	encReply, encErr := bot.WecomEncrypt(integ.EncryptKey, innerReply, toUser, rnd)
	if encErr != nil {
		plainText(w, 200, "success")
		return
	}
	sigReply := bot.WecomSignature(integ.VerificationToken, replyTs, replyNonce, encReply)
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(200)
	_, _ = w.Write([]byte("<xml><Encrypt><![CDATA[" + encReply + "]]></Encrypt><MsgSignature><![CDATA[" + sigReply +
		"]]></MsgSignature><TimeStamp>" + replyTs + "</TimeStamp><Nonce><![CDATA[" + replyNonce + "]]></Nonce></xml>"))
}

// dingtalkWebhook 钉钉 outgoing：header timestamp+sign HMAC 验签（配了 appSecret 才验，同 TS）→
// 只认文本→剥 @ 前缀→去重→入站引擎闸门。
func (a *App) dingtalkWebhook(w http.ResponseWriter, r *http.Request, integ *bot.Integration, raw []byte) {
	if integ.AppSecret != "" {
		timestamp, sign := r.Header.Get("timestamp"), r.Header.Get("sign")
		if timestamp == "" || sign == "" || !bot.DingtalkVerifySign(timestamp, integ.AppSecret, sign) {
			httpx.JSON(w, 401, map[string]any{"code": 401, "msg": "bad sign"})
			return
		}
	}
	var payload struct {
		MsgType        string `json:"msgtype"`
		MsgID          string `json:"msgId"`
		ConversationID string `json:"conversationId"`
		SenderStaffID  string `json:"senderStaffId"`
		Text           struct {
			Content string `json:"content"`
		} `json:"text"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		httpx.JSON(w, 400, map[string]any{"code": 400})
		return
	}
	if payload.MsgType != "text" {
		httpx.JSON(w, 200, map[string]any{"code": 0})
		return
	}
	text := bot.StripDingtalkAtPrefix(payload.Text.Content)
	if text == "" {
		httpx.JSON(w, 200, map[string]any{"code": 0})
		return
	}
	if payload.MsgID != "" && !botSeen.MarkSeen(integ.ID, "dingtalk:"+payload.MsgID) {
		httpx.JSON(w, 200, map[string]any{"code": 0})
		return
	}
	ictx := bot.InboundContext{
		Provider: "dingtalk", IntegrationID: integ.ID, ChatID: payload.ConversationID, SenderID: payload.SenderStaffID,
	}
	reply, herr := a.botServiceFor(integ).Handle(r.Context(), integ.WorkspaceID, text, ictx)
	if herr != nil {
		notMigrated(w, "dingtalk handleInbound（执行体未迁）")
		return
	}
	key := bot.ChatKey{WorkspaceID: integ.WorkspaceID, IntegrationID: integ.ID, ChatID: payload.ConversationID}
	if serr := botReplySender.Send(r.Context(), key, reply); serr != nil {
		// 主动发送（sessionWebhook 回复 API）未迁：回复文本已算出也不假装发出去。
		httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_migrated", "error": "钉钉主动发送未就位：需集成配置 appId/appSecret 或 sessionWebhook（BotIntegration secrets），或开启 BEACON_BOT_TEST_SEND 用测试群验证"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"code": 0})
}

var feishuMentionRe = regexp.MustCompile(`@_user_\d+\s*`)

// feishuMessage 飞书文本消息入站：解析→去重→Decide/会话纯接线→纯文本回复契约。
// 主动发送（回复 API）未迁：生产 sender 为 NotMigratedSender 时回 501，不假装已发。
func (a *App) feishuMessage(w http.ResponseWriter, r *http.Request, integ *bot.Integration, outer map[string]any) {
	event, _ := outer["event"].(map[string]any)
	message, _ := event["message"].(map[string]any)
	if message == nil {
		httpx.JSON(w, 200, map[string]any{"code": 0})
		return
	}
	if mt, _ := message["message_type"].(string); mt != "text" {
		httpx.JSON(w, 200, map[string]any{"code": 0})
		return
	}
	contentStr, _ := message["content"].(string)
	var content struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal([]byte(contentStr), &content)
	text := strings.TrimSpace(feishuMentionRe.ReplaceAllString(content.Text, ""))
	if text == "" {
		httpx.JSON(w, 200, map[string]any{"code": 0})
		return
	}
	msgID, _ := message["message_id"].(string)
	if msgID != "" && !botSeen.MarkSeen(integ.ID, "feishu:"+msgID) {
		httpx.JSON(w, 200, map[string]any{"code": 0})
		return
	}
	chatID, _ := message["chat_id"].(string)
	chatType, _ := message["chat_type"].(string)
	sender, _ := event["sender"].(map[string]any)
	senderID, _ := sender["sender_id"].(map[string]any)
	openID, _ := senderID["open_id"].(string)
	ictx := bot.InboundContext{
		Provider: "feishu", IntegrationID: integ.ID, ChatID: chatID, SenderID: openID,
		IsGroup: chatType == "group", GroupKnown: chatType != "",
	}
	reply, herr := a.botServiceFor(integ).Handle(r.Context(), integ.WorkspaceID, text, ictx)
	if herr != nil {
		notMigrated(w, "feishu handleInbound（执行体未迁）")
		return
	}
	key := bot.ChatKey{WorkspaceID: integ.WorkspaceID, IntegrationID: integ.ID, ChatID: chatID}
	if serr := botReplySender.Send(r.Context(), key, reply); serr != nil {
		httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_migrated", "error": "飞书主动发送未就位：需集成配置 appId/appSecret（BotIntegration secrets），或开启 BEACON_BOT_TEST_SEND 用测试群验证"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"code": 0})
}

// AssembleBotSender 生产组装（批5）：把 botReplySender 从默认 NotMigratedSender 换成 PlatformSender。
// 凭据未就位时 PlatformSender 仍回 ErrSendNotMigrated（配置闸门），绝不假发；组装动作本身不外呼。
func (a *App) AssembleBotSender() {
	bs, ok := a.Store.(interface {
		BotByID(context.Context, string) (*store.BotRec, error)
	})
	if !ok {
		return
	}
	botReplySender = &bot.PlatformSender{Lookup: func(ctx context.Context, integrationID string) (bot.SendCredentials, bool) {
		rec, err := bs.BotByID(ctx, integrationID)
		if err != nil || rec == nil || !rec.Enabled {
			return bot.SendCredentials{}, false
		}
		secs := a.readBotSecretsMap(rec.SecretsEnc)
		get := func(k string) string { v, _ := secs[k].(string); return v }
		return bot.SendCredentials{Provider: rec.Provider, AppID: get("appId"), AppSecret: get("appSecret"),
			CorpID: get("corpId"), AgentID: get("agentId"), SessionWebhook: get("sessionWebhook")}, true
	}}
}

// SetBotReplySenderForTest 供契约测试注入（生产用 AssembleBotSender）。
func SetBotReplySenderForTest(s bot.ReplySender) { botReplySender = s }
