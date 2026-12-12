package store

// 定时智能体 tick 的数据面（对位 lib/workflow/schedule.ts 的 tickScheduledAgents 查库部分）。

import (
	"context"
	"time"
)

type ScheduleTickRow struct {
	ID, WorkspaceID, AccountID, TargetKind string
	TemplateID, TaskPresetID               *string
	AtHour, AtMinute                       int
	Weekdays                               string
	Enabled                                bool
	FailStreak                             int
	LastRunDay                             *string
}

// ScheduleTickStore 扫描/抢占/回写面（PG/内存双实现）。
type ScheduleTickStore interface {
	// ListSchedulesForHours 取启用且 atHour 命中给定小时集合的计划（窗口跨小时口径）。
	ListSchedulesForHours(ctx context.Context, hours []int, limit int) ([]ScheduleTickRow, error)
	// CountScheduleRunsToday 闸①：今日已跑数（lastRunDay=今天的条数）。
	CountScheduleRunsToday(ctx context.Context, workspaceID, dayKey string) (int, error)
	// ClaimScheduleRun 抢占：写 lastRunDay/lastRunAt/lastStatus=running（先占再跑防双开）。
	ClaimScheduleRun(ctx context.Context, id, dayKey string, at time.Time) error
	// MarkScheduleOutcome 回写结果：成功清 failStreak；失败累加，达上限自动停用（回 paused=true）。
	MarkScheduleOutcome(ctx context.Context, id string, ok bool, errMsg string, autoPauseAt int) (paused bool, err error)
	// MarkScheduleSkipped 超限跳过回写。
	MarkScheduleSkipped(ctx context.Context, id, why string) error
}
