package agent

// 定时兜底巡检 tick_agent_runs（对位 lib/agent/tick.ts 的可迁子集）：
// ① 等额度到点 → ResumeIfQuotaReset；② running 租约过期 → 只踢不改状态（Kick 自抢租约）；
// ③ waiting_browser 挂太久 → SettleChildRun（子运行终态/24h 超时收尾）；
// ④ 有排队的工作区逐个提拔（每区一个，提拔再判并发上限）；
// ⑥ awaiting_confirm 超 7 天 → 乐观锁取消（审批超时=拒绝；通知未迁，见文档）。
// ⑤ 跑飞流水线判死与 ⑦ 接力等待清扫不在此（WorkflowRun 心跳判死在 jobs 层另行接）。
// 每步封顶防 0 点踩踏（与 TS 的 MAX_*_PER_TICK 同数）。

import (
	"context"
	"time"

	"iyunci.cn/beacon/internal/store"
)

const (
	maxResumePerTick   = 20
	maxRekickPerTick   = 20
	maxSettlePerTick   = 30
	maxPromotePerTick  = 20
	maxExpirePerTick   = 30
	workflowStaleAfter = 2 * time.Hour
)

type TickResult struct {
	Resumed, Rekicked, Settled, Promoted, ExpiredConfirms int
}

func (r *Runner) TickAgentRuns(ctx context.Context) TickResult {
	now := r.now()
	var res TickResult
	// ① 等额度到点
	if runs, err := r.Store.ListAgentRunsByStatus(ctx, StatusWaitingQuota, 100); err == nil {
		n := 0
		for _, run := range runs {
			if n >= maxResumePerTick {
				break
			}
			if run.QuotaResumeAt != nil && !run.QuotaResumeAt.After(now) {
				if r.ResumeIfQuotaReset(ctx, run.ID, run.QuotaResumeAt) {
					res.Resumed++
					n++
				}
			}
		}
	}
	// ② 租约过期接手（只踢，Kick 抢不到租约会自己退）
	if runs, err := r.Store.ListAgentRunsByStatus(ctx, StatusRunning, 100); err == nil {
		n := 0
		for _, run := range runs {
			if n >= maxRekickPerTick {
				break
			}
			if run.LeaseUntil == nil || run.LeaseUntil.Before(now) {
				r.Kick(run.ID)
				res.Rekicked++
				n++
			}
		}
	}
	// ③ 挂起太久收尾
	if runs, err := r.Store.ListAgentRunsByStatus(ctx, StatusWaitingBrowser, 100); err == nil {
		n := 0
		for _, run := range runs {
			if n >= maxSettlePerTick {
				break
			}
			if run.WaitingOn == nil || *run.WaitingOn == "" {
				continue
			}
			since := run.UpdatedAt
			if r.SettleChildRun(ctx, *run.WaitingOn, &since) {
				res.Settled++
				n++
			}
		}
	}
	// ④ 排队提拔：每个有 queued 的工作区提一个
	if runs, err := r.Store.ListAgentRunsByStatus(ctx, StatusQueued, 200); err == nil {
		seen := map[string]bool{}
		for _, run := range runs {
			if res.Promoted >= maxPromotePerTick {
				break
			}
			if seen[run.WorkspaceID] {
				continue
			}
			seen[run.WorkspaceID] = true
			running, _ := r.Store.CountAgentRunsByStatus(ctx, run.WorkspaceID, StatusRunning)
			if !ShouldPromote(running) {
				continue
			}
			ok, err := r.Store.TransitionAgentRun(ctx, run.ID, []string{StatusQueued}, StatusRunning, store.AgentRunPatch{})
			if err == nil && ok {
				res.Promoted++
				r.Kick(run.ID)
			}
		}
	}
	// ⑥ 等确认超时 = 拒绝
	if runs, err := r.Store.ListAgentRunsByStatus(ctx, StatusAwaitingConfirm, 100); err == nil {
		cutoff := now.Add(-QueuedStaleDays * 24 * time.Hour)
		reason := "等你确认等了 7 天没有回应，已自动取消——那时查到的数据早就过时了，要做请重新派一次。"
		n := 0
		for _, run := range runs {
			if n >= maxExpirePerTick {
				break
			}
			if run.UpdatedAt.Before(cutoff) {
				ok, err := r.Store.TransitionAgentRun(ctx, run.ID, []string{StatusAwaitingConfirm}, StatusCancelled,
					store.AgentRunPatch{Error: &reason, ClearPending: true, ClearWaitingOn: true, ClearLease: true, ClearQuotaResumeAt: true})
				if err == nil && ok {
					res.ExpiredConfirms++
					n++
				}
			}
		}
	}
	return res
}
