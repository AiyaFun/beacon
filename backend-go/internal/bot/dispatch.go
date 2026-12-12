package bot

// dispatch 纯逻辑：对位 TS lib/bot/dispatch.ts 的可迁面（回执地址/状态话术/
// 派活人闸）。真派活执行体在 api 层接已迁 agent 队列；成员身份绑定
// （OA 身份→memberId）的存储未迁前，解析面由注入函数提供，未绑定如实回话术。

import "strings"

// ChatRefOf 本群回执地址（chatId 放最后一段，解析只切前两刀）。
func ChatRefOf(provider, integrationID, chatID string) string {
	return provider + ":" + integrationID + ":" + chatID
}

// ParseChatRef 解析回执地址。
func ParseChatRef(ref string) (provider, integrationID, chatID string, ok bool) {
	first := strings.Index(ref, ":")
	if first < 0 {
		return "", "", "", false
	}
	second := strings.Index(ref[first+1:], ":")
	if second < 0 {
		return "", "", "", false
	}
	second += first + 1
	return ref[:first], ref[first+1 : second], ref[second+1:], true
}

var statusLabels = map[string]string{
	"queued":           "排队中",
	"running":          "正在跑",
	"awaiting_confirm": "等确认（要到网页里点头）",
	"waiting_browser":  "等采集执行器",
	"waiting_quota":    "等额度重置",
	"done":             "✅ 跑完了",
	"failed":           "❌ 没跑成",
	"cancelled":        "已终止",
}

// StatusLabel 群里显示的状态话术。
func StatusLabel(status string) string {
	if s, ok := statusLabels[status]; ok {
		return s
	}
	return status
}

var liveStatuses = map[string]bool{
	"queued": true, "running": true, "awaiting_confirm": true,
	"waiting_browser": true, "waiting_quota": true,
}

// IsLiveStatus 还没走到头（可被 /终止）。
func IsLiveStatus(status string) bool { return liveStatuses[status] }

// DispatchMember 派活人解析结果（OA 身份命中的成员）。
type DispatchMember struct {
	MemberID    string
	TenantID    string
	Role        string
	TenantMatch bool
	Active      bool
}

// CanDispatch 角色是否有 content.create（owner/admin/editor）。
func CanDispatch(role string) bool {
	return role == "owner" || role == "admin" || role == "editor"
}

// ResolveDispatch 派活人四道闸的话术判定（纯函数）：每步失败说清下一步。
func ResolveDispatch(senderID string, m *DispatchMember) (memberID, deny string) {
	if senderID == "" {
		return "", "取不到你的企业应用账号，没法确认是谁在派任务（这个通道可能不支持带发送者身份）。"
	}
	if m == nil {
		return "", "还没把你的企业应用账号和烽火台成员对上：在网页「设置 → 成员」里绑定你的企业应用身份后，就能在群里派任务了。"
	}
	if !m.Active || !m.TenantMatch {
		return "", "你的成员身份不在这个团队里（或已停用），没法在这里派任务。"
	}
	if !CanDispatch(m.Role) {
		return "", "你的角色没有创作权限，派不了任务；找团队管理员调整角色后再试。"
	}
	return m.MemberID, ""
}
