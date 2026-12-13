// connector 长连接入站（批5）：飞书 WS（官方 SDK 自重连）/企微 aibot WS/钉钉 Stream。
// 配置闸门：BEACON_CONNECTOR_ENABLED=1 才启动；无 DATABASE_URL 或无启用集成时明确报错退出，
// 绝不假装在线。去重落库走 AgentLedger.MarkSeen（ws_clients Deduper 注入），
// 入站处理复用 bot.InboundService（会话/路由），回复经 PlatformSender/企微流式回复。
// 钉钉 Stream 为按官方协议新研（TS 侧无 Stream 参考，只有 webhook）。
package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"encoding/json"
	"iyunci.cn/beacon/internal/bot"

	"iyunci.cn/beacon/internal/config"
	"iyunci.cn/beacon/internal/secrets"
	"iyunci.cn/beacon/internal/store"
)

// Decide 形态判定（纯函数，保留批前契约）：
func Decide(edition string) (message string, exitCode int) {
	if edition != "appliance" {
		return fmt.Sprintf("当前形态 %s 不使用长连接入站（走 webhook），无需 connector。", edition), 0
	}
	if os.Getenv("BEACON_CONNECTOR_ENABLED") != "1" {
		return "connector 未开启：设 BEACON_CONNECTOR_ENABLED=1 才启动长连接（默认关，防与 TS 双连）。", 0
	}
	if os.Getenv("DATABASE_URL") == "" {
		return "connector 缺 DATABASE_URL：无法读取 BotIntegration 配置，退出。", 2
	}
	return "", -1 // -1=进入真启动
}

func main() {
	cfg := config.Load()
	msg, code := Decide(cfg.Edition)
	if code >= 0 {
		fmt.Fprintln(os.Stderr, msg)
		os.Exit(code)
	}
	ctx := context.Background()
	pg, err := store.NewPostgres(ctx, os.Getenv("DATABASE_URL"))
	if err == nil {
		pg.MasterKey, pg.Prod = cfg.MasterKey, cfg.IsProd()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "connector 建库失败（只报类型）:", err)
		os.Exit(2)
	}
	bots, err := pg.ListEnabledBots(ctx)
	if err != nil || len(bots) == 0 {
		fmt.Fprintln(os.Stderr, "connector 无启用中的 BotIntegration，退出（不假装在线）。")
		os.Exit(2)
	}
	started := 0
	for _, b := range bots {
		b := b
		secs := readSecrets(pg, b)
		get := func(k string) string { v, _ := secs[k].(string); return v }
		dedup := ledgerDeduper(pg, b)
		sender := &bot.PlatformSender{Lookup: func(context.Context, string) (bot.SendCredentials, bool) {
			return bot.SendCredentials{Provider: b.Provider, AppID: get("appId"), AppSecret: get("appSecret"), CorpID: get("corpId"), AgentID: get("agentId"), SessionWebhook: get("sessionWebhook")}, true
		}}
		svc := &bot.InboundService{Store: bot.NewMemoryConversationStore(), AllowOf: func(string) []string { return nil }}
		handler := func(ctx context.Context, platform, integrationID, chatID, senderID, text, msgID, reqID string) error {
			_, err := svc.HandleAndSend(ctx, sender, b.WorkspaceID, text, bot.InboundContext{Provider: platform, IntegrationID: integrationID, ChatID: chatID, SenderID: senderID})
			return err
		}
		sup := &bot.Supervisor{IsAuth: bot.IsAuthErr}
		switch b.Provider {
		case "feishu":
			if get("appId") == "" || get("appSecret") == "" {
				fmt.Fprintln(os.Stderr, "飞书集成缺 appId/appSecret，跳过:", b.ID)
				continue
			}
			ws := &bot.FeishuWS{IntegrationID: b.ID, AppID: get("appId"), AppSecret: get("appSecret"), Deduper: dedup, Handler: handler}
			go func() { _ = sup.Run(ctx, ws.Start) }()
			started++
		case "wecom_aibot", "wecom":
			botID := firstNonEmpty(get("aibotId"), firstNonEmpty(get("botId"), get("appId")))
			secret := firstNonEmpty(get("aibotSecret"), firstNonEmpty(get("secret"), get("appSecret")))
			if botID == "" {
				fmt.Fprintln(os.Stderr, "企微 aibot 集成缺 aibotId/botId，跳过:", b.ID)
				continue
			}
			ws := &bot.WecomAibotWS{IntegrationID: b.ID, BotID: botID, Secret: secret, Deduper: dedup, Handler: handler}
			ws.Handler = func(ctx context.Context, platform, integrationID, chatID, senderID, text, msgID, reqID string) error {
				// 企微只答不推：入站处理后经流式回复（复用入站 req_id）
				reply, err := svc.Handle(ctx, b.WorkspaceID, text, bot.InboundContext{Provider: platform, IntegrationID: integrationID, ChatID: chatID, SenderID: senderID})
				if err != nil {
					return err
				}
				if reply != "" {
					return ws.ReplyStream(chatID, reqID, reply)
				}
				return nil
			}
			go func() { _ = sup.Run(ctx, ws.ConnectOnce) }()
			started++
		case "dingtalk":
			if get("appId") == "" || get("appSecret") == "" {
				fmt.Fprintln(os.Stderr, "钉钉集成缺 appId/appSecret，跳过:", b.ID)
				continue
			}
			ds := &bot.DingtalkStream{IntegrationID: b.ID, ClientID: firstNonEmpty(get("clientId"), get("appId")), ClientSecret: firstNonEmpty(get("clientSecret"), get("appSecret")), Deduper: dedup, Handler: handler}
			go func() { _ = sup.Run(ctx, ds.ConnectOnce) }()
			started++
		}
	}
	if started == 0 {
		fmt.Fprintln(os.Stderr, "connector 无可启动的长连接（配置不全），退出。")
		os.Exit(2)
	}
	fmt.Fprintf(os.Stderr, "connector 已启动 %d 条长连接\n", started)
	select {}
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func readSecrets(pg *store.Postgres, b store.BotRec) map[string]any {
	if b.SecretsEnc == "" {
		return map[string]any{}
	}
	plain, err := secrets.Decrypt(b.SecretsEnc, pg.MasterKey, pg.Prod)
	if err != nil {
		return map[string]any{}
	}
	m := map[string]any{}
	_ = json.Unmarshal([]byte(strings.TrimSpace(plain)), &m)
	return m
}

// ledgerDeduper 去重落库：AgentLedger.MarkSeen（同集成同消息只放行一次）。
func ledgerDeduper(pg *store.Postgres, b store.BotRec) bot.Deduper {
	return bot.DeduperFunc(func(ctx context.Context, key string) bool {
		fresh, _, err := pg.MarkSeen(ctx, b.WorkspaceID, b.ID, []string{key}, "ws-dedup")
		if err != nil {
			return false // 落库失败 fail-closed：当作已见，跳过重复处理
		}
		return len(fresh) > 0 // Seen=true 表示首次见到
	})
}
