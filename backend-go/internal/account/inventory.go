// Package account 是账号注销的纯逻辑面：数据清单口径与注销计划判定。
// 与 TS lib/account/inventory.ts + delete.ts 的 planAccountDeletion 同口径：
// 清单三处共用（预览/导出/存根），顺序即界面展示顺序。
package account

import "time"

type InventoryRow struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

// inventoryLabels 清单顺序与文案（逐字对位 TS rows）。
var inventoryLabels = []struct{ Key, Label string }{
	{"members", "团队成员"},
	{"accounts", "创作者账号（含人设卡）"},
	{"personaVersions", "人设历史版本"},
	{"materials", "素材库条目"},
	{"ownPosts", "历史作品"},
	{"topics", "选题"},
	{"drafts", "草稿"},
	{"draftVersions", "草稿版本"},
	{"complianceChecks", "合规检测记录"},
	{"publishRecords", "发布记录"},
	{"snapshots", "表现快照"},
	{"dailyStats", "账号逐日数据"},
	{"audience", "受众画像"},
	{"reviews", "AI 复盘报告"},
	{"advisorSessions", "智囊团会诊"},
	{"advisorOpinions", "智囊团发言"},
	{"advisorPersonas", "智囊团人物卡"},
	{"memories", "记忆条目"},
	{"inspirations", "灵感收集箱"},
	{"readerComments", "读者原声（评论正文 · 90 天自动删）"},
	{"mediaAssets", "封面与形象素材（图片 · 可在封面工位删除）"},
	{"watchlist", "竞对订阅"},
	{"tasks", "待办"},
	{"notifications", "站内通知"},
	{"providers", "模型渠道（含加密的 API Key）"},
	{"bots", "机器人集成（含加密密钥）"},
	{"ingestTokens", "已授权的插件设备（采集令牌）"},
	{"skills", "技能安装 / 自建技能"},
	{"workflows", "智能体（工作流模板安装 / 自建）"},
	{"schedules", "定时智能体计划"},
	{"taskPresets", "一键任务卡"},
	{"coverStyles", "封面风格库"},
	{"browserTasks", "派给插件的任务"},
	{"agentLedgers", "智能体台账（bot 自己记的盯单与进度）"},
	{"orders", "支付订单"},
	{"llmLogs", "AI 调用日志"},
}

// InventoryRows 把计数 map 拼成有序清单（缺失键记 0；skills/workflows 为两项之和，
// 由 store 层先合成到 skills/workflows 键）。
func InventoryRows(counts map[string]int) []InventoryRow {
	rows := make([]InventoryRow, 0, len(inventoryLabels))
	for _, l := range inventoryLabels {
		rows = append(rows, InventoryRow{Key: l.Key, Label: l.Label, Count: counts[l.Key]})
	}
	return rows
}

// InventoryToCounts 清单转扁平计数（注销存根用）。
func InventoryToCounts(rows []InventoryRow) map[string]int {
	out := map[string]int{}
	for _, r := range rows {
		out[r.Key] = r.Count
	}
	return out
}

type MemberLite struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

type PlanData struct {
	Plan          string
	PlanExpiresAt *time.Time
	Others        []MemberLite
	Counts        map[string]int
}

type Plan struct {
	Scope        string // tenant | member
	Inventory    []InventoryRow
	OtherMembers []MemberLite
	Blocked      string // 空=不拦
	Plan         string
	PaidUntil    *time.Time
}

// PlanDeletion 对位 planAccountDeletion：owner 注销连带全租户；
// 有其他成员硬拦（先移除/转让）；成员 scope 不出清单；付费未到期回 paidUntil。
func PlanDeletion(role string, data PlanData, now time.Time) Plan {
	scope := "member"
	if role == "owner" {
		scope = "tenant"
	}
	plan := data.Plan
	if plan == "" {
		plan = "free"
	}
	p := Plan{Scope: scope, OtherMembers: data.Others, Plan: plan, Inventory: []InventoryRow{}}
	if p.OtherMembers == nil {
		p.OtherMembers = []MemberLite{}
	}
	if scope == "tenant" && len(data.Others) > 0 {
		p.Blocked = "工作区还有 " + itoa(len(data.Others)) + " 位其他成员，注销会一并删除他们的全部数据。请先在「团队成员」页移除他们，或把所有权转让出去。"
	}
	if scope == "tenant" && p.Blocked == "" {
		p.Inventory = InventoryRows(data.Counts)
	}
	if data.Plan != "free" && data.Plan != "" && data.PlanExpiresAt != nil && data.PlanExpiresAt.After(now) {
		p.PaidUntil = data.PlanExpiresAt
	}
	return p
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}
