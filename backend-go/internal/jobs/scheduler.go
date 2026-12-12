package jobs

// 调度执行 + JobRun 记账（对位 TS withRun）：每分钟扫 Schedules，cron 命中且本分钟未跑过才执行。
// 双跑闸：Enabled=false 时 RunDue 直接返回（worker 默认关，BEACON_GO_WORKER_ENABLED=1 才开），
// 与 TS worker 不能同队列双消费——开启 Go worker 前必须先停 TS worker 的对应 job。

import (
	"context"
	"fmt"
	"time"
)

type Scheduler struct {
	Registry *Registry
	Runs     interface {
		CreateJobRun(ctx context.Context, name, track string) (string, error)
		FinishJobRun(ctx context.Context, id, status string, detail string, finishedAt time.Time, durationMs int) error
	}
	Enabled bool
	last    map[string]string // name -> 已跑分钟（2006-01-02 15:04）
	Now     func() time.Time
}

func (s *Scheduler) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// RunDue 跑当前分钟命中的定时 job，返回执行个数。run_agent_loop 为事件型不在 Schedules，不在此跑。
func (s *Scheduler) RunDue(ctx context.Context) (int, error) {
	if !s.Enabled || s.Registry == nil {
		return 0, nil
	}
	if s.last == nil {
		s.last = map[string]string{}
	}
	now := s.now().In(beijing)
	minuteKey := now.Format("2006-01-02 15:04")
	ran := 0
	for _, sch := range Schedules {
		next, err := NextCron(sch.Cron, now.Add(-time.Minute))
		if err != nil || next.In(beijing).Format("2006-01-02 15:04") != minuteKey {
			continue
		}
		if s.last[sch.Name] == minuteKey {
			continue
		}
		s.last[sch.Name] = minuteKey
		s.runOne(ctx, sch.Name)
		ran++
	}
	return ran, nil
}

func (s *Scheduler) runOne(ctx context.Context, name string) {
	start := s.now()
	var runID string
	if s.Runs != nil {
		runID, _ = s.Runs.CreateJobRun(ctx, name, "broadcast")
	}
	detail, err := s.Registry.Run(ctx, name, nil)
	status := "ok"
	if err != nil {
		status = "failed"
		detail = err.Error()
	}
	if s.Runs != nil && runID != "" {
		end := s.now()
		_ = s.Runs.FinishJobRun(ctx, runID, status, detail, end, int(end.Sub(start).Milliseconds()))
	}
}

// RunOnce 手动单次触发（运维/切换验证用）：不受 Enabled 闸约束（显式人工动作），但同样记 JobRun。
func (s *Scheduler) RunOnce(ctx context.Context, name string) (string, error) {
	if s.Registry == nil || !s.Registry.Has(name) {
		return "", fmt.Errorf("job handler 未迁: %s", name)
	}
	start := s.now()
	var runID string
	if s.Runs != nil {
		runID, _ = s.Runs.CreateJobRun(ctx, name, "broadcast")
	}
	detail, err := s.Registry.Run(ctx, name, nil)
	status := "ok"
	if err != nil {
		status = "failed"
		detail = err.Error()
	}
	if s.Runs != nil && runID != "" {
		end := s.now()
		_ = s.Runs.FinishJobRun(ctx, runID, status, detail, end, int(end.Sub(start).Milliseconds()))
	}
	return detail, err
}

// RunEvent 事件型 job（run_agent_loop）：不走 withRun 记账口径（与 TS 一致，调用方自行推进）。
func (s *Scheduler) RunEvent(ctx context.Context, name string, payload map[string]any) (string, error) {
	if !s.Enabled || s.Registry == nil {
		return "", errSchedulerDisabled
	}
	return s.Registry.Run(ctx, name, payload)
}

var errSchedulerDisabled = &schedErr{"scheduler disabled: BEACON_GO_WORKER_ENABLED 未开启（默认不双跑）"}

type schedErr struct{ msg string }

func (e *schedErr) Error() string { return e.msg }
