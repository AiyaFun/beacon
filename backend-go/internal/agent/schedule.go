package agent

// 定时智能体的纯判定面（对位 lib/workflow/schedule.ts 的 parseWeekdays/shouldRun）。
// 时区一律北京时间；到点判定用窗口而非相等（扫描抖动不整天跳过）。

import (
	"encoding/json"
	"time"
)

const (
	MaxRunsPerDay   = 5
	AutoPauseFails  = 3
	ScheduleTickMin = 10
)

var beijing = time.FixedZone("CST", 8*3600)

// ParseWeekdays 周几列表：空=每天；非法值丢掉（不让脏数据变永远不跑/天天跑）。
func ParseWeekdays(raw string) []int {
	var arr []any
	if json.Unmarshal([]byte(raw), &arr) != nil {
		return []int{}
	}
	seen := map[int]bool{}
	out := []int{}
	for _, v := range arr {
		f, ok := v.(float64)
		if !ok || f != float64(int(f)) {
			continue
		}
		n := int(f)
		if n < 0 || n > 6 || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	return out
}

// BeijingDayKey 北京时间 YYYY-MM-DD。
func BeijingDayKey(t time.Time) string {
	return t.In(beijing).Format("2006-01-02")
}

// ShouldScheduleRun 这条计划在此刻该不该跑。
func ShouldScheduleRun(enabled bool, weekdays []int, atHour, atMinute int, lastRunDay string, now time.Time, tickMinutes int) bool {
	if !enabled {
		return false
	}
	if lastRunDay == BeijingDayKey(now) {
		return false
	}
	if len(weekdays) > 0 {
		b := now.In(beijing)
		dow := int(b.Weekday())
		found := false
		for _, d := range weekdays {
			if d == dow {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	b := now.In(beijing)
	target := atHour*60 + atMinute
	nowMin := b.Hour()*60 + b.Minute()
	return nowMin >= target && nowMin < target+tickMinutes
}
