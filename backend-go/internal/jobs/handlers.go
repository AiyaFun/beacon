package jobs

// handler 注册表与已迁 handler（对位 lib/jobs/handlers.ts 的 withRun 语义由调用方记 JobRun）。
// 未迁的 handler 不注册：Run 回明确错误，绝不假装跑了。真实外呼（商户查单、平台采集、
// 机器人推送）一律经 Deps 注入，nil 即在 detail 里如实回「未接」。

import (
	"context"
	"fmt"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/agent"
	"iyunci.cn/beacon/internal/pay"
	"iyunci.cn/beacon/internal/store"
)

// Handler 跑一次任务，返回 detail 人话（记进 JobRun.detail）。
type Handler func(ctx context.Context, payload map[string]any) (string, error)

// Registry 已迁 handler 表。
type Registry struct {
	handlers map[string]Handler
}

func NewRegistry() *Registry { return &Registry{handlers: map[string]Handler{}} }

func (r *Registry) Register(name string, h Handler) { r.handlers[name] = h }

// Has 该任务是否已迁。
func (r *Registry) Has(name string) bool { _, ok := r.handlers[name]; return ok }

// Names 已迁名单（排序由 Schedules 顺序保证，这里只回集合）。
func (r *Registry) Names() []string {
	out := []string{}
	for n := range r.handlers {
		out = append(out, n)
	}
	return out
}

// Run 执行；未注册回「未迁」错误（调用方记 failed，如实可见）。
func (r *Registry) Run(ctx context.Context, name string, payload map[string]any) (string, error) {
	h, ok := r.handlers[name]
	if !ok {
		return "", fmt.Errorf("job handler 未迁: %s", name)
	}
	return h(ctx, payload)
}

// Deps 已迁 handler 的外部依赖注入面（生产由 worker 组装；测试用 fake）。
type Deps struct {
	PaymentEnabled bool
	// reconcile_orders：待对账订单号与逐单查单兑现（商户真实查单未接时 SyncOrder 为 nil）。
	PendingOrders func(ctx context.Context) ([]string, error)
	SyncOrder     func(ctx context.Context, outTradeNo string) bool
	// plan_expiry_notice 顺带的退款对账（失败按 -1 口径进 detail，不连累主业）。
	ReconcileRefunds func(ctx context.Context) (scanned, settled int, err error)
	// plan_expiry_notice 数据面。
	ExpiryTenants func(ctx context.Context, lower, upper time.Time) ([]ExpiryTenant, error)
	SentRefIDs    func(ctx context.Context, workspaceIDs []string, prefix string) ([]string, error)
	Notify        func(ctx context.Context, workspaceID, kind, refID, title, body string) error
	// tick_agent_runs / run_agent_loop。
	Runner *agent.Runner
	// run_scheduled_agents：计划扫描面与起跑面（起跑接 workflow/agent 执行，未接时 nil 如实报错）。
	Schedules      store.ScheduleTickStore
	StartScheduled func(ctx context.Context, row store.ScheduleTickRow) error
	// purge_retention。
	Retention store.RetentionSteps
	Now       func() time.Time
	// 批2 其余 11 个 handler 的外部通道（nil = 配置闸门明确报错，绝不假跑）：
	// IngestHot 热榜采集通道（BEACON_DAILYHOT_BASE_URL/BEACON_60S_BASE_URL/BEACON_RSSHUB_BASE_URL）。
	IngestHot func(ctx context.Context) (string, error)
	// ClusterTopics LLM 跨源聚类（需 llm 渠道）。
	ClusterTopics func(ctx context.Context) (string, error)
	// CrawlCompetitors 竞对平台采集通道/插件转派。
	CrawlCompetitors func(ctx context.Context) (string, error)
	// DailyRecommend LLM 今日推荐。
	DailyRecommend func(ctx context.Context) (string, error)
	// PushDailyBrief 机器人主动发送（三平台测试应用联调后组装）。
	PushDailyBrief func(ctx context.Context) (string, error)
	// ReplenishEvergreen LLM 常青补货。
	ReplenishEvergreen func(ctx context.Context) (string, error)
	// BackfillMetrics 平台表现数据回流通道。
	BackfillMetrics func(ctx context.Context) (string, error)
	// OptimizeMemory LLM 记忆学习。
	OptimizeMemory func(ctx context.Context) (string, error)
	// GenerateReviews LLM 自动复盘。
	GenerateReviews func(ctx context.Context) (string, error)
	// WeeklyReview LLM 周报 + 机器人推送。
	WeeklyReview func(ctx context.Context) (string, error)
	// SweepLocalRecipes 本机 Chrome 配方巡跑（需本机执行体在线）。
	SweepLocalRecipes func(ctx context.Context) (string, error)
	// JobRuns 记账（worker 组装 PG/内存；nil = 只跑不记，测试用）。
	JobRuns store.JobRunStore
}

type ExpiryTenant struct {
	ID           string
	Plan         string
	ExpiresAt    time.Time
	WorkspaceIDs []string
}

func (d *Deps) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

var beijing = time.FixedZone("CST", 8*3600)

// BuildRegistry 按 Deps 注册已迁 handler（依赖缺失的也注册，在 detail 里如实回未接）。
func BuildRegistry(d *Deps) *Registry {
	r := NewRegistry()
	r.Register("reconcile_orders", func(ctx context.Context, _ map[string]any) (string, error) {
		if !d.PaymentEnabled {
			return "这个版本没有计费面，跳过", nil
		}
		if d.PendingOrders == nil || d.SyncOrder == nil {
			return "", fmt.Errorf("商户查单未接：对账同步面未迁（本轮只登记不假装）")
		}
		nos, err := d.PendingOrders(ctx)
		if err != nil {
			return "", err
		}
		scanned, settled := pay.RunReconcile(nos, func(no string) bool { return d.SyncOrder(ctx, no) })
		return fmt.Sprintf("待支付订单 %d 单，补发 %d 单", scanned, settled), nil
	})
	r.Register("tick_agent_runs", func(ctx context.Context, _ map[string]any) (string, error) {
		if d.Runner == nil {
			return "", fmt.Errorf("agent Runner 未接")
		}
		res := d.Runner.TickAgentRuns(ctx)
		return fmt.Sprintf("额度恢复 %d / 租约接手 %d / 挂起收尾 %d / 提拔 %d / 确认超时取消 %d",
			res.Resumed, res.Rekicked, res.Settled, res.Promoted, res.ExpiredConfirms), nil
	})
	r.Register("run_agent_loop", func(ctx context.Context, payload map[string]any) (string, error) {
		// 事件型：不记 JobRun 的口径在 TS 侧由 withRun 之外保证；这里只推进这一次执行。
		runID, _ := payload["runId"].(string)
		if runID == "" {
			return "缺少 runId", nil
		}
		if d.Runner == nil {
			return "", fmt.Errorf("agent Runner 未接：run_agent_loop 无法推进")
		}
		if err := d.Runner.RunNow(ctx, runID); err != nil {
			return "", err
		}
		return "agent run " + runID, nil
	})
	r.Register("run_scheduled_agents", func(ctx context.Context, _ map[string]any) (string, error) {
		return runScheduledAgents(ctx, d)
	})
	r.Register("plan_expiry_notice", func(ctx context.Context, _ map[string]any) (string, error) {
		return planExpiryNotice(ctx, d)
	})
	r.Register("purge_retention", func(ctx context.Context, _ map[string]any) (string, error) {
		return purgeRetention(ctx, d)
	})
	// 批2：其余 11 个 handler 全部写完——通道经 Deps 注入，nil 时回带配置名的明确闸门错误。
	channel := func(name string, fn func(ctx context.Context) (string, error), gate string) {
		r.Register(name, func(ctx context.Context, _ map[string]any) (string, error) {
			if fn == nil {
				return "", fmt.Errorf("job 通道未接: %s", gate)
			}
			return fn(ctx)
		})
	}
	channel("ingest_hot", d.IngestHot, "热榜采集通道未配置：需 BEACON_DAILYHOT_BASE_URL 或 BEACON_60S_BASE_URL/BEACON_RSSHUB_BASE_URL（真实外呼待联调）")
	channel("cluster_topics", d.ClusterTopics, "LLM 跨源聚类未接 llm 渠道：需 BEACON_DEFAULT_LLM_* 或租户 BYOK 渠道（待联调）")
	channel("crawl_competitors", d.CrawlCompetitors, "竞对平台采集通道未配置：需平台采集通道/插件转派（真实外呼待联调）")
	channel("daily_recommend", d.DailyRecommend, "LLM 今日推荐未接 llm 渠道：需 BEACON_DEFAULT_LLM_* 或租户 BYOK 渠道（待联调）")
	channel("push_daily_brief", d.PushDailyBrief, "机器人主动发送未组装：需飞书/钉钉/企微测试应用与测试群（待联调，见 bot 发送面）")
	channel("replenish_evergreen", d.ReplenishEvergreen, "LLM 常青补货未接 llm 渠道：需 BEACON_DEFAULT_LLM_* 或租户 BYOK 渠道（待联调）")
	channel("backfill_metrics", d.BackfillMetrics, "平台表现数据回流通道未配置：需平台数据通道（真实外呼待联调）")
	channel("optimize_memory", d.OptimizeMemory, "LLM 记忆学习未接 llm 渠道：需 BEACON_DEFAULT_LLM_* 或租户 BYOK 渠道（待联调）")
	channel("generate_reviews", d.GenerateReviews, "LLM 自动复盘未接 llm 渠道：需 BEACON_DEFAULT_LLM_* 或租户 BYOK 渠道（待联调）")
	channel("weekly_review", d.WeeklyReview, "LLM 周报未接 llm 渠道/机器人推送：需 BEACON_DEFAULT_LLM_* 或租户 BYOK 渠道与测试机器人（待联调）")
	channel("sweep_local_recipes", d.SweepLocalRecipes, "本机 Chrome 配方巡跑未组装：需本机执行体（publisher/connector）在线（待联调）")
	return r
}

// runScheduledAgents 对位 tickScheduledAgents：窗口扫描→三道闸→抢占→起跑→回写（含自动停用计数）。
func runScheduledAgents(ctx context.Context, d *Deps) (string, error) {
	if d.Schedules == nil {
		return "", fmt.Errorf("计划扫描面未接")
	}
	if d.StartScheduled == nil {
		return "", fmt.Errorf("定时起跑面未接（workflow/agent 执行接线未迁）")
	}
	now := d.now()
	b := now.In(beijing)
	hours := []int{b.Hour(), (b.Hour() + 23) % 24}
	rows, err := d.Schedules.ListSchedulesForHours(ctx, hours, 500)
	if err != nil {
		return "", err
	}
	scanned, ran, skipped, failed, paused := len(rows), 0, 0, 0, 0
	dayKey := agent.BeijingDayKey(now)
	for _, row := range rows {
		lastDay := ""
		if row.LastRunDay != nil {
			lastDay = *row.LastRunDay
		}
		if !agent.ShouldScheduleRun(row.Enabled, agent.ParseWeekdays(row.Weekdays), row.AtHour, row.AtMinute, lastDay, now, agent.ScheduleTickMin) {
			continue
		}
		today, _ := d.Schedules.CountScheduleRunsToday(ctx, row.WorkspaceID, dayKey)
		if today >= agent.MaxRunsPerDay {
			skipped++
			_ = d.Schedules.MarkScheduleSkipped(ctx, row.ID, "今天这个工作区的定时智能体已跑满 5 次")
			continue
		}
		_ = d.Schedules.ClaimScheduleRun(ctx, row.ID, dayKey, now)
		if err := d.StartScheduled(ctx, row); err != nil {
			failed++
			if p, _ := d.Schedules.MarkScheduleOutcome(ctx, row.ID, false, err.Error(), agent.AutoPauseFails); p {
				paused++
			}
			continue
		}
		ran++
		_, _ = d.Schedules.MarkScheduleOutcome(ctx, row.ID, true, "", agent.AutoPauseFails)
	}
	return fmt.Sprintf("扫 %d 条 · 跑 %d · 跳过 %d（到上限）· 失败 %d · 自动停用 %d", scanned, ran, skipped, failed, paused), nil
}

// planExpiryNotice 对位 handlers.ts 同名：窗口扫描 → 逐租户判定 → 站内通知（pushEvent 未迁，只记通知）。
func planExpiryNotice(ctx context.Context, d *Deps) (string, error) {
	refundsScanned, refundsSettled := 0, 0
	refundFailed := false
	if d.PaymentEnabled && d.ReconcileRefunds != nil {
		s, settled, err := d.ReconcileRefunds(ctx)
		if err != nil {
			refundFailed = true
			refundsScanned = -1
		} else {
			refundsScanned, refundsSettled = s, settled
		}
	}
	if d.ExpiryTenants == nil || d.Notify == nil {
		return "", fmt.Errorf("到期扫描/通知数据面未接")
	}
	now := d.now()
	upper := now.Add(8 * 24 * time.Hour)
	lower := now.Add(-(pay.ExpiredGraceDays + 1) * 24 * time.Hour)
	tenants, err := d.ExpiryTenants(ctx, lower, upper)
	if err != nil {
		return "", err
	}
	notified, failed := 0, 0
	for _, t := range tenants {
		func() {
			defer func() {
				if recover() != nil {
					failed++
				}
			}()
			if len(t.WorkspaceIDs) == 0 {
				return
			}
			exp := t.ExpiresAt
			var sent []pay.ExpiryStage
			if d.SentRefIDs != nil {
				prefix := "plan-expiry:" + exp.UTC().Format("2006-01-02T15:04:05.000Z") + ":"
				refs, rerr := d.SentRefIDs(ctx, t.WorkspaceIDs, prefix)
				if rerr == nil {
					sent = pay.SentStagesFrom(refs, exp)
				}
			}
			notice := pay.ExpiryNoticeFor(t.Plan, &exp, now, sent)
			if notice == nil {
				return
			}
			for _, ws := range t.WorkspaceIDs {
				if nerr := d.Notify(ctx, ws, "plan_expiry", notice.RefID, notice.Title, notice.Body); nerr != nil {
					failed++
					return
				}
			}
			notified++
		}()
	}
	detail := fmt.Sprintf("扫描 %d 个到期窗口内租户 / 提醒 %d 个", len(tenants), notified)
	if failed > 0 {
		detail += fmt.Sprintf(" / 失败 %d", failed)
	}
	if refundFailed {
		detail += " / 退款对账**没跑成**（见日志）"
	} else if refundsScanned > 0 {
		detail += fmt.Sprintf(" / 退款对账 %d 单（落定 %d）", refundsScanned, refundsSettled)
	}
	_ = refundsSettled
	return detail, nil
}

const (
	commentTextPurgeDays = 90
	coverRetentionDays   = 90 // lib/cover/rules.ts COVER_RETENTION_DAYS
	questionStaleDays    = 90
	questionPurgeDays    = 180
	orphanedLogDays      = 190
	runLogDays           = 90
	screenshotDays       = 30
	scrapeRecordDays     = 90
	crawlerHitDays       = 180
	citationDays         = 180
	accountDeletionDays  = 1125
	queuedStaleDays      = 7
)

// purgeRetention 对位 sweepRetention：步间隔离，单步失败进 errors 不连坐；
// removal_resweep（移除申请重扫）依赖 legal/removal 未迁，本步如实记错。
func purgeRetention(ctx context.Context, d *Deps) (string, error) {
	if d.Retention == nil {
		return "", fmt.Errorf("retention 数据面未接")
	}
	now := d.now()
	st := d.Retention
	errs := []string{}
	step := func(name string, fn func() (int, error)) int {
		n, err := fn()
		if err != nil {
			errs = append(errs, name+": "+err.Error())
			return 0
		}
		return n
	}
	day := 24 * time.Hour
	readerComments := step("reader_comments", func() (int, error) { return st.PurgeReaderComments(ctx, now.Add(-commentTextPurgeDays*day)) })
	covers := step("covers", func() (int, error) { return st.PurgeCovers(ctx, now.Add(-coverRetentionDays*day)) })
	var qArchived, qDeleted int
	if a, del, err := st.PruneQuestions(ctx, now.Add(-questionStaleDays*day), now.Add(-questionPurgeDays*day)); err != nil {
		errs = append(errs, "comment_questions: "+err.Error())
	} else {
		qArchived, qDeleted = a, del
	}
	orphaned := step("orphaned_llm_logs", func() (int, error) { return st.PurgeOrphanedLlmLogs(ctx, now.Add(-orphanedLogDays*day)) })
	staleQueued := step("cancel_stale_queued", func() (int, error) { return st.CancelStaleQueued(ctx, now.Add(-queuedStaleDays*day)) })
	var agentRuns, workflowRuns int
	if a, w, err := st.PurgeRunLogs(ctx, now.Add(-runLogDays*day)); err != nil {
		errs = append(errs, "run_logs: "+err.Error())
	} else {
		agentRuns, workflowRuns = a, w
	}
	browserExpired := step("browser_expire", func() (int, error) { return st.ExpireBrowserTasks(ctx, now) })
	browserPurged := step("browser_tasks", func() (int, error) { return st.PurgeBrowserTasks(ctx, now.Add(-runLogDays*day)) })
	screenshots := step("parser_screenshots", func() (int, error) { return st.PurgeParserScreenshots(ctx, now.Add(-screenshotDays*day)) })
	scrape := step("scrape_records", func() (int, error) { return st.PurgeScrapeRecords(ctx, now.Add(-scrapeRecordDays*day)) })
	dayCutoff := now.In(beijing).Add(-crawlerHitDays * day).Format("2006-01-02")
	crawler := step("crawler_hits", func() (int, error) { return st.PurgeCrawlerHits(ctx, dayCutoff) })
	citations := step("ai_citations", func() (int, error) { return st.PurgeCitations(ctx, now.Add(-citationDays*day)) })
	deletions := step("account_deletions", func() (int, error) { return st.PurgeAccountDeletions(ctx, now.Add(-accountDeletionDays*day)) })
	errs = append(errs, "removal_resweep: 移除申请重扫（lib/legal/removal）未迁")
	detail := fmt.Sprintf("评论正文 %d 条 / 封面 %d 张 / 提问归档 %d 删除 %d / 孤儿日志 %d 条 / 运行记录 %d+%d（取消陈旧排队 %d）/ 浏览器任务过期 %d 清理 %d / 截图 %d / 采集记录 %d / 爬虫计数 %d / 引用回执 %d / 注销存根 %d",
		readerComments, covers, qArchived, qDeleted, orphaned, agentRuns, workflowRuns, staleQueued,
		browserExpired, browserPurged, screenshots, scrape, crawler, citations, deletions)
	if len(errs) > 0 {
		detail += " / 失败步：" + strings.Join(errs, "；")
	}
	return detail, nil
}
