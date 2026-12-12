// Go worker：DB 维护 + 定时调度（批2组装）。
// 调度默认关闭：BEACON_GO_WORKER_ENABLED=1 才跑 Scheduler 并记 JobRun；与 TS worker.ts 不能同开
// （同队列/同 job 双跑会重复推送/重复生成），开启 Go 前必须先停 TS 对应 job。BullMQ 协议未复刻，
// Go 用自研 Scheduler+JobRun 收编，本进程不消费 TS 的 BullMQ 队列。
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"iyunci.cn/beacon/internal/api"
	"iyunci.cn/beacon/internal/config"
	"iyunci.cn/beacon/internal/jobs"
	"iyunci.cn/beacon/internal/pay"
	"iyunci.cn/beacon/internal/store"
	"log/slog"
)

// WorkerEnabled 调度互斥闸纯函数：仅显式 =1 开启（默认关，防与 TS worker 双跑）。
func WorkerEnabled(v string) bool { return v == "1" }

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	cfg := config.Load()
	runOnce := ""
	for i, a := range os.Args {
		if a == "-run-once" && i+1 < len(os.Args) {
			runOnce = os.Args[i+1]
		}
	}
	if cfg.DatabaseURL == "" {
		log.Error("DATABASE_URL 未配置，worker 无法维护任务")
		os.Exit(1)
	}
	pg, err := store.NewPostgres(context.Background(), cfg.DatabaseURL)
	if err != nil {
		log.Error("db", "err", err)
		os.Exit(1)
	}
	defer pg.Close()
	pg.MasterKey, pg.Prod = cfg.MasterKey, cfg.IsProd()

	enabled := WorkerEnabled(os.Getenv("BEACON_GO_WORKER_ENABLED"))
	app := api.New(cfg, pg, log)
	deps := &jobs.Deps{
		PaymentEnabled: cfg.PaymentEnabled(),
		// 承接面（2026-10-19 纯 Go 化收尾步1）：Tick 巡检 DB AgentRun + task 类定时起跑。
		// Runner 渠道按 run 动态解析，已有 LLM 渠道跑真、缺渠道如实失败记账，不假成功。
		Runner:             app.WorkerRunner(),
		IngestHot:          app.JobIngestHot,
		ClusterTopics:      app.JobClusterTopics,
		CrawlCompetitors:   app.JobCrawlCompetitors,
		DailyRecommend:     app.JobDailyRecommend,
		PushDailyBrief:     app.JobPushDailyBrief,
		ReplenishEvergreen: app.JobReplenishEvergreen,
		BackfillMetrics:    app.JobBackfillMetrics,
		OptimizeMemory:     app.JobOptimizeMemory,
		GenerateReviews:    app.JobGenerateReviews,
		WeeklyReview:       app.JobWeeklyReview,
		SweepLocalRecipes:  app.JobSweepLocalRecipes,
		StartScheduled: func(ctx context.Context, row store.ScheduleTickRow) error {
			return app.StartScheduledForWorker(ctx, row)
		},
		// plan_expiry_notice 数据面（轮26 补线）：到期窗口扫描 + 已发去重 + 站内通知（link /billing 同 TS）。
		// 机器人 push 仍未迁（schedule 注记口径不变）；退款对账子项需商户 provider 组装，仍留空（handler 如实不报假数）。
		ExpiryTenants: func(ctx context.Context, lower, upper time.Time) ([]jobs.ExpiryTenant, error) {
			rows, err := pg.ExpiryTenantsInWindow(ctx, lower, upper)
			if err != nil {
				return nil, err
			}
			out := make([]jobs.ExpiryTenant, 0, len(rows))
			for _, r := range rows {
				out = append(out, jobs.ExpiryTenant{ID: r.ID, Plan: r.Plan, ExpiresAt: r.ExpiresAt, WorkspaceIDs: r.WorkspaceIDs})
			}
			return out, nil
		},
		SentRefIDs: func(ctx context.Context, workspaceIDs []string, prefix string) ([]string, error) {
			return pg.SentNotificationRefIDs(ctx, workspaceIDs, "plan_expiry", prefix)
		},
		Notify: func(ctx context.Context, workspaceID, kind, refID, title, body string) error {
			link := "/billing"
			return pg.CreateNotification(ctx, store.NotificationRow{WorkspaceID: workspaceID, Kind: kind, RefID: &refID, Title: title, Body: body, Link: &link}, false)
		},
		PendingOrders: func(ctx context.Context) ([]string, error) {
			return pg.ReconcileOrderNos(ctx, time.Now().Add(-7*24*time.Hour), 100)
		},
		SyncOrder: buildSyncOrder(cfg, pg, log),
		Schedules: pg,
		Retention: pg,
		JobRuns:   pg,
		// 其余通道（热榜/LLM/机器人/平台回流/本机执行体）未组装时 BuildRegistry 回带配置名的闸门错误。
	}
	reg := jobs.BuildRegistry(deps)
	sched := &jobs.Scheduler{Registry: reg, Runs: pg, Enabled: enabled}
	if runOnce != "" {
		detail, rerr := sched.RunOnce(context.Background(), runOnce)
		log.Info("单次触发完成", "job", runOnce, "detail", detail, "err", fmt.Sprint(rerr))
		if rerr != nil {
			os.Exit(1)
		}
		return
	}
	for _, s := range jobs.Schedules {
		if next, err := jobs.NextCron(s.Cron, time.Now()); err == nil {
			log.Info("定时已登记", "name", s.Name, "cron", s.Cron, "next", next.Format(time.RFC3339), "handlerRegistered", reg.Has(s.Name), "schedulerEnabled", enabled)
		}
	}
	if !enabled {
		log.Info("调度默认关闭（BEACON_GO_WORKER_ENABLED 未开）：只跑 DB 维护，不与 TS worker 双跑")
	}
	// 微信 iLink 收信监督者（轮19）：双闸同开才起——调度总闸 + BEACON_ILINK_POLLER_ENABLED。
	// 与 Next 侧监督者（worker.ts / 整机版 web instrumentation）绝不同开：getupdates 游标消费性，
	// 双拉会互相吞消息。切换步骤见 docs/页面Go承接方案.md 第二十三节末（停机口径）。
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if enabled && os.Getenv("BEACON_ILINK_POLLER_ENABLED") == "1" {
		app.StartIlinkSupervisor(ctx)
	} else {
		log.Info("iLink 收信监督者未启动（需 BEACON_GO_WORKER_ENABLED=1 且 BEACON_ILINK_POLLER_ENABLED=1；现仍由 Next 侧监督者收信）")
	}
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	run := func() {
		rel, exp, fail, err := pg.ReleaseExpiredTasks(ctx)
		if err != nil {
			log.Error("维护失败", "err", err)
			return
		}
		if rel+exp+fail > 0 {
			log.Info("浏览器任务维护", "released", rel, "expired", exp, "failed", fail)
		}
		if n, err := sched.RunDue(ctx); err != nil {
			log.Error("调度失败", "err", err)
		} else if n > 0 {
			log.Info("调度执行", "ran", n)
		}
	}
	run()
	for {
		select {
		case <-ctx.Done():
			log.Info("beacon-worker shutting down gracefully")
			return
		case <-tick.C:
			run()
		}
	}
}

// buildSyncOrder 批6组装：仅真 wxpay 商户全配置时接查单兑现；其余情况回 nil，
// reconcile_orders 如实报未接（mock 跨进程无共享态，不假装能对账）。
func buildSyncOrder(cfg config.Config, pg *store.Postgres, log *slog.Logger) func(ctx context.Context, outTradeNo string) bool {
	if cfg.PayVendor != "wxpay" || cfg.WxPayAppID == "" || cfg.WxPayMchID == "" || cfg.WxPaySerialNo == "" || cfg.WxPayPrivateKeyPEM == "" || cfg.WxPayNotifyURL == "" {
		log.Info("reconcile_orders 查单未组装：需 BEACON_PAY_VENDOR=wxpay 与 BEACON_WXPAY_APPID/MCHID/SERIAL_NO/PRIVATE_KEY/NOTIFY_URL（测试商户联调）")
		return nil
	}
	provider := &pay.WxPayClient{AppID: cfg.WxPayAppID, MchID: cfg.WxPayMchID, SerialNo: cfg.WxPaySerialNo, PrivateKeyPEM: cfg.WxPayPrivateKeyPEM, NotifyURL: cfg.WxPayNotifyURL}
	return func(ctx context.Context, outTradeNo string) bool {
		order, err := pg.FindPayOrderByOutTradeNo(ctx, outTradeNo)
		if err != nil || order == nil || order.Status != "created" {
			return false
		}
		q, err := provider.QueryByOutTradeNo(outTradeNo)
		if err != nil {
			return false
		}
		switch q.TradeState {
		case "SUCCESS":
			if q.TransactionID == "" {
				return false
			}
			paidAt := time.Now()
			if q.SuccessTimeISO != "" {
				if t, perr := time.Parse(time.RFC3339, q.SuccessTimeISO); perr == nil {
					paidAt = t
				}
			}
			fulfilled, _, _, _ := pg.FulfillOrder(ctx, outTradeNo, q.TransactionID, q.AmountTotalFen, paidAt)
			return fulfilled
		case "CLOSED", "REVOKED", "PAYERROR":
			closed, _ := pg.ClosePayOrder(ctx, outTradeNo, "微信侧状态 "+q.TradeState)
			return closed
		}
		return false
	}
}
