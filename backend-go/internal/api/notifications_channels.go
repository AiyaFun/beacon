package api

// 消息渠道读面（轮6 notifications 域）：对位 TS /notifications 页的 BotRow 组装。
// 密钥只回「有没有 + 掩码」，明文不下发（揭示走既有 bots/reveal 单独端点）。

import (
	"encoding/json"
	"net/http"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

func strSliceJSON(s string) []string {
	out := []string{}
	if s != "" {
		_ = json.Unmarshal([]byte(s), &out)
	}
	if out == nil {
		out = []string{}
	}
	return out
}

type senderLite struct {
	Name string `json:"name"`
}

func senderNames(raw string) []string {
	var arr []struct {
		Name *string `json:"name"`
	}
	_ = json.Unmarshal([]byte(raw), &arr)
	out := []string{}
	for _, s := range arr {
		if s.Name != nil && *s.Name != "" {
			out = append(out, *s.Name)
		}
	}
	return out
}

func (a *App) notificationsChannels(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	rs, ok := a.Store.(store.NotificationsReadStore)
	if !ok {
		notMigrated(w, "notifications read store")
		return
	}
	ctx := r.Context()
	bots, err := rs.BotsChannelRows(ctx, s.WorkspaceID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	chats, _ := rs.BotChatsByWorkspace(ctx, s.WorkspaceID)
	chatsByBot := map[string][]map[string]any{}
	for _, c := range chats {
		list := chatsByBot[c.IntegrationID]
		if len(list) >= 200 {
			continue
		}
		var last any
		if c.LastMessageAt != nil {
			last = c.LastMessageAt.Format(time.RFC3339)
		}
		list = append(list, map[string]any{
			"chatId": c.ChatID, "chatType": c.ChatType, "chatName": c.ChatName,
			"msgCount": c.MsgCount, "lastMessageAt": last, "accountName": c.AccountName,
			"senderNames": senderNames(c.Senders),
		})
		chatsByBot[c.IntegrationID] = list
	}
	rows := []map[string]any{}
	active := 0
	for _, b := range bots {
		if b.Enabled {
			active++
		}
		secs := a.readBotSecretsMap(b.SecretsEnc)
		get := func(k string) string { v, _ := secs[k].(string); return v }
		var webhook any
		if b.WebhookURL != nil {
			webhook = *b.WebhookURL
		}
		var inbound any
		if b.InboundKey != nil {
			inbound = *b.InboundKey
		}
		var lastOut, lastIn any
		if b.LastOutboundAt != nil {
			lastOut = b.LastOutboundAt.Format(time.RFC3339)
		}
		if b.LastInboundAt != nil {
			lastIn = b.LastInboundAt.Format(time.RFC3339)
		}
		rows = append(rows, map[string]any{
			"id": b.ID, "provider": b.Provider, "label": b.Label, "enabled": b.Enabled,
			"webhookUrl": webhook, "inboundKey": inbound,
			"pushEvents": strSliceJSON(b.PushEvents), "pushSchedule": b.PushSchedule,
			"allowCommands": strSliceJSON(b.AllowCommands), "agentTemplateId": b.AgentTemplateID,
			"agentId":       nilIfEmpty(get("agentId")),
			"hasSignSecret": get("signSecret") != "", "hasAppSecret": get("appSecret") != "",
			"hasVerificationToken": get("verificationToken") != "", "hasEncryptKey": get("encryptKey") != "",
			"maskedSignSecret": maskKey(get("signSecret")), "maskedAppSecret": maskKey(get("appSecret")),
			"maskedVerificationToken": maskKey(get("verificationToken")), "maskedEncryptKey": maskKey(get("encryptKey")),
			"hasInboundSecrets": get("appSecret") != "" || get("verificationToken") != "" || get("agentId") != "",
			"lastOutboundAt":    lastOut, "lastInboundAt": lastIn, "lastError": b.LastError,
			"chats":       chatsByBot[b.ID],
			"ilinkUserId": nilIfEmpty(get("ilinkUserId")), "ilinkExpired": get("ilinkExpired") == "true" || secs["ilinkExpired"] == true,
		})
	}
	opts, _ := rs.AgentOptions(ctx, s.TenantID)
	if opts == nil {
		opts = []store.AgentOption{}
	}
	httpx.JSON(w, 200, map[string]any{
		"ok":    true,
		"stats": map[string]any{"configured": len(rows), "active": active},
		"bots":  rows, "agentOptions": opts,
	})
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
