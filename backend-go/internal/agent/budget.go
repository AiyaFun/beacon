package agent

import "fmt"

// 预算（对位 budget.ts）：单位是「模型调用次数」而非轮数（理由见 TS 注释）。
var PlanBudget = map[string]int{
	"free": 15, "trial": 60, "personal": 60, "byok": 60, "enterprise": 120,
}

const FallbackBudget = 15

// MaxConfigurableBudget 自主智能体可配预算上限。
const MaxConfigurableBudget = 100

// PerRunToolCap 单次执行里 costly 工具的调用上限（没列的不限次，总预算兜底）。
var PerRunToolCap = map[string]int{
	"run_advisor": 1, "generate_topics": 2, "run_agent": 2, "generate_image": 4,
}

// BudgetForPlan 对位 budgetForTenant 的策略面（到期降档由调用方先算 effectivePlan）。
func BudgetForPlan(plan string) int {
	if b, ok := PlanBudget[plan]; ok {
		return b
	}
	return FallbackBudget
}

// ToolCapReason 对位 toolCapReason：used 含当前这一次（tool_call 流水在闸前已写），
// used > cap 才拒；拒绝理由是说给模型听的（让它换做法或如实告诉用户）。
func ToolCapReason(used int, tool string) string {
	capN, ok := PerRunToolCap[tool]
	if !ok || used <= capN {
		return ""
	}
	return fmt.Sprintf("这一步在本次任务里已经用到上限了（单次任务最多 %d 次），不能再调。", capN) +
		"如果确实还需要，请告诉用户让他另外发起一次。"
}
