package api

// 微信 iLink 扫码绑定向导本体（轮18）：对位 app/(app)/settings/bot-actions.ts 的
// actWechatIlinkQr / actWechatIlinkStatus + components/WechatIlinkConnect.tsx 流程。
// 拿码 → 按序轮询状态（微信 hold 到变化或约 35 秒，前端不叠定时器）→ confirmed 在此落库：
// inboundKey=wxilink_<bot_id>（同号更新同一条、换号换键），token/游标/绑定成员写加密 secrets。
// 只做合成验证（假 iLink 服务器），不真扫码、不真绑真实账号；真扫码是用户本人在微信里完成的那一步。

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/ilink"
	"iyunci.cn/beacon/internal/pay"
	"iyunci.cn/beacon/internal/store"
)

// ilinkClientFn 组装协议客户端（测试可替换为假服务器客户端）；base 只走 env 名，不落值。
var ilinkClientFn = func() *ilink.Client {
	return &ilink.Client{Base: os.Getenv("BEACON_ILINK_BASE_URL")}
}

func (a *App) ilinkQR(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	qr := ilinkClientFn().GetQR(r.Context())
	if !qr.OK {
		setFail(w, qr.ErrMsg)
		return
	}
	svg, err := pay.RenderQrSvg(qr.URL, 220, "微信绑定二维码")
	if err != nil {
		setFail(w, "二维码生成失败")
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "qrcode": qr.Code, "qrSvg": svg})
}

func (a *App) ilinkStatus(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	var body struct {
		Qrcode          string  `json:"qrcode"`
		ID              string  `json:"id"` // 兼容旧调用：只查绑定态
		ExistingID      string  `json:"existingId"`
		AgentTemplateID *string `json:"agentTemplateId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	// 旧口径兼容：无 qrcode 时只回绑定态（notifications 读面另有字段，此处保留行为）。
	if strings.TrimSpace(body.Qrcode) == "" {
		rec, _ := ss.BotGet(r.Context(), s.WorkspaceID, body.ID)
		if rec == nil {
			setFail(w, "机器人不存在")
			return
		}
		secs := a.readBotSecretsMap(rec.SecretsEnc)
		_, bound := secs["ilinkBotToken"]
		expired, _ := secs["ilinkExpired"].(bool)
		httpx.JSON(w, 200, map[string]any{"ok": true, "bound": bound, "expired": expired})
		return
	}
	res := ilinkClientFn().QRStatus(r.Context(), body.Qrcode)
	if !res.OK {
		setFail(w, res.ErrMsg)
		return
	}
	if res.Status != "confirmed" {
		httpx.JSON(w, 200, map[string]any{"ok": true, "status": res.Status})
		return
	}
	if res.BotToken == "" || res.BotID == "" {
		setFail(w, "iLink 已确认但没下发 bot_token / bot_id")
		return
	}
	inboundKey := "wxilink_" + res.BotID
	byKey, _ := ss.BotByInboundKey(r.Context(), inboundKey)
	if byKey != nil && byKey.WorkspaceID != s.WorkspaceID {
		setFail(w, "这个微信已经绑在别的工作区，先去那边解绑")
		return
	}
	var existing *store.BotRec
	if body.ExistingID != "" {
		existing, _ = ss.BotGet(r.Context(), s.WorkspaceID, body.ExistingID)
		if existing == nil || existing.Provider != "wechat" {
			setFail(w, "机器人不存在")
			return
		}
	} else {
		existing = byKey
	}
	if existing != nil && byKey != nil && byKey.ID != existing.ID {
		setFail(w, "这个微信已绑在另一条机器人上，先删掉那条再扫")
		return
	}
	var prev map[string]any
	if existing != nil {
		prev = a.readBotSecretsMap(existing.SecretsEnc)
	} else {
		prev = map[string]any{}
	}
	// 新登录态 = 新会话：游标清空、expired 清掉（微信 -14 后的官方口径）。
	prev["ilinkBotToken"] = res.BotToken
	prev["ilinkBotId"] = res.BotID
	if res.UserID != "" {
		prev["ilinkUserId"] = res.UserID
	}
	if res.BaseURL != "" {
		prev["ilinkBaseUrl"] = res.BaseURL
	}
	prev["ilinkCursor"] = ""
	prev["ilinkExpired"] = false
	prev["boundMemberId"] = s.MemberID
	enc, ok2 := a.writeBotSecretsMap(w, prev)
	if !ok2 {
		return
	}
	var agentTemplateID *string
	agentSet := false
	if body.AgentTemplateID != nil {
		clean := strings.TrimSpace(*body.AgentTemplateID)
		if clean != "" {
			if !a.botTemplateVisible(r, s.TenantID, clean) {
				setFail(w, "选的智能体不存在或不属于当前工作区")
				return
			}
			agentTemplateID = &clean
		}
		agentSet = true
	}
	id := ""
	if existing != nil {
		rec := *existing
		rec.InboundKey = &inboundKey
		rec.SecretsEnc = enc
		if agentSet {
			rec.AgentTemplateID = agentTemplateID
		}
		if err := ss.BotUpdate(r.Context(), existing.ID, rec); err != nil {
			setFail(w, "保存失败")
			return
		}
		_ = ss.BotToggle(r.Context(), s.WorkspaceID, existing.ID, true)
		id = existing.ID
	} else {
		rec := store.BotRec{
			WorkspaceID: s.WorkspaceID, Provider: "wechat", Label: "微信",
			InboundKey: &inboundKey, SecretsEnc: enc,
			PushEvents: "[]", PushSchedule: "09:00", AllowCommands: "[]",
		}
		if agentSet {
			rec.AgentTemplateID = agentTemplateID
		}
		nid, err := ss.BotCreate(r.Context(), rec)
		if err != nil {
			setFail(w, "保存失败")
			return
		}
		id = nid
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "status": "confirmed", "id": id})
}
