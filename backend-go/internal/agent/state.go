// Package agent 是智能体执行引擎的可迁层：状态机常量与迁移守卫、预算、
// 队列决策、消息折叠（对位 TS lib/agent/run.ts|budget.ts|queue.ts），以及
// 以 llm.FullUpstream 接口驱动的最小执行环（engine.go）。
// 真实工具集（tools*.ts 近四千行）与 DB/租约/kick 链未迁，执行环只对
// 注入的 Tool 接口工作——不得声称 agent 已能真实派活。
package agent

import (
	"fmt"
	"strings"
	"time"
)

// 状态（对位 AgentRunStatus）。
const (
	StatusQueued          = "queued"
	StatusRunning         = "running"
	StatusAwaitingConfirm = "awaiting_confirm"
	StatusWaitingBrowser  = "waiting_browser"
	StatusWaitingQuota    = "waiting_quota"
	StatusDone            = "done"
	StatusFailed          = "failed"
	StatusCancelled       = "cancelled"
)

// LiveStatuses 还没结束的状态（加挂起态必须同步收编，理由见 TS 注释）。
var LiveStatuses = []string{StatusQueued, StatusRunning, StatusAwaitingConfirm, StatusWaitingBrowser, StatusWaitingQuota}

// TerminalStatuses 终态。
var TerminalStatuses = []string{StatusDone, StatusFailed, StatusCancelled}

// NotRunningStatuses 离开 running 名额的状态（终态+挂起态）。
var NotRunningStatuses = []string{StatusDone, StatusFailed, StatusCancelled, StatusAwaitingConfirm, StatusWaitingBrowser, StatusWaitingQuota}

func in(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// IsLive / IsTerminal 对位 LIVE_STATUSES / TERMINAL 判定。
func IsLive(s string) bool     { return in(LiveStatuses, s) }
func IsTerminal(s string) bool { return in(TerminalStatuses, s) }

// TransitionStore 是 transition 的存储面：带 from 条件的乐观锁写。
// 返回 false = 状态已被人动过，调用方应安静退出（绝不复活状态）。
type TransitionStore interface {
	Transition(runID string, from []string, to string, patch map[string]any) bool
}

// WaitingText 对位 waitingText：按挂在什么上分开写（用户该做的事完全不同）。
func WaitingText(status string, quotaResumeAt *time.Time, queuePosition int, waitingOn string) string {
	switch status {
	case StatusWaitingBrowser:
		if strings.HasPrefix(waitingOn, "workflow:") {
			return "派出去的智能体正在跑，它跑完就自动接着做"
		}
		if strings.HasPrefix(waitingOn, "run:") {
			return "派出去的子任务正在跑，它跑完就自动接着做"
		}
		return "已把活排给你的采集执行器（桌面客户端几秒内领走；浏览器插件等它下次醒来），跑完就自动接着做"
	case StatusWaitingQuota:
		at := "北京时间 0 点"
		if quotaResumeAt != nil {
			at = beijingClock(*quotaResumeAt, time.Now())
		}
		return fmt.Sprintf("今日 AI 额度用完了，%s重置后会自动接着跑，你不用管它", at)
	case StatusQueued:
		where := "在排队"
		if queuePosition > 0 {
			where = fmt.Sprintf("排在第 %d 位", queuePosition)
		}
		return fmt.Sprintf("同时在跑的任务已经满了，这一条%s，前面的跑完就自动开始", where)
	}
	return ""
}

var beijingZone = time.FixedZone("CST", 8*3600)

// beijingClock 对位 beijingClock：恢复时刻讲成北京时间人话。
func beijingClock(d, now time.Time) string {
	n := now.In(beijingZone)
	endToday := time.Date(n.Year(), n.Month(), n.Day(), 23, 59, 59, 0, beijingZone)
	if !d.After(endToday) {
		return "今晚 24 点（北京时间）"
	}
	return "北京时间次日 0 点"
}
