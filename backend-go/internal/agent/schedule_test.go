package agent

import (
	"testing"
	"time"
)

func TestSchedulePure(t *testing.T) {
	if got := ParseWeekdays(`[1,3,3,9,"x",2.5]`); len(got) != 2 {
		t.Fatalf("weekdays 过滤不对: %v", got)
	}
	// 2026-10-18 是周日（北京时间）
	now := time.Date(2026, 10, 18, 9, 5, 0, 0, beijing)
	if !ShouldScheduleRun(true, nil, 9, 0, "", now, 10) {
		t.Fatal("9:00 计划在 9:05 窗口内应跑")
	}
	if ShouldScheduleRun(true, nil, 9, 0, "2026-10-18", now, 10) {
		t.Fatal("今天跑过不应再跑")
	}
	if ShouldScheduleRun(true, []int{1}, 9, 0, "", now, 10) {
		t.Fatal("周日不在 [周一] 内")
	}
	if !ShouldScheduleRun(true, []int{0}, 9, 0, "", now, 10) {
		t.Fatal("周日应在 [周日] 内")
	}
	if ShouldScheduleRun(true, nil, 9, 20, "", now, 10) {
		t.Fatal("未到点不应跑")
	}
	if ShouldScheduleRun(false, nil, 9, 0, "", now, 10) {
		t.Fatal("停用不应跑")
	}
}
