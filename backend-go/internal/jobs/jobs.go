// Package jobs 定时表与队列抽象。
// 与 TS 的差距（明标）：BullMQ 的 Redis 协议（Streams+Lua）未复刻；Go worker 用自研调度（Scheduler）
// + JobRun 记账替代，默认关闭（BEACON_GO_WORKER_ENABLED=1 才跑），与 TS worker 不能同开双跑。
// TS 共 17 个 JobName（16 定时 + run_agent_loop 事件型）；handler 代码已全部写完：6 个数据面已迁，
// 其余 11 个经 Deps 通道注入，通道未组装时回带配置名的明确闸门错误（名单见 Schedules），绝不假跑。
package jobs

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

type Schedule struct{ Name, Cron, Note string }

// Schedules 全量定时表：17 个 JobName 中 16 条定时（run_agent_loop 为事件型不在此列），
// cron 与 TS lib/jobs/schedule-config.ts 逐条对位（时区 Asia/Shanghai）。
// Migrated 标已迁 handler（在 BuildRegistry 注册）；其余如实标未迁。
var Schedules = []Schedule{
	{"ingest_hot", "*/10 * * * *", "热榜采集（通道闸门：待热榜外呼联调）"},
	{"cluster_topics", "5,35 * * * *", "跨源聚类（通道闸门：待 llm 渠道）"},
	{"crawl_competitors", "0 */2 * * *", "竞对采集（通道闸门：待平台采集联调）"},
	{"daily_recommend", "0 5 * * *", "今日推荐（通道闸门：待 llm 渠道）"},
	{"push_daily_brief", "*/10 * * * *", "晨报推送（通道闸门：待机器人真发送联调）"},
	{"replenish_evergreen", "20 5 * * *", "常青补货（通道闸门：待 llm 渠道）"},
	{"reconcile_orders", "*/10 * * * *", "待支付对账（已迁：商户查单经 Deps 注入，未接时如实报错）"},
	{"backfill_metrics", "0 */6 * * *", "发布回流（通道闸门：待平台回流联调）"},
	{"optimize_memory", "30 5 * * *", "记忆优化（通道闸门：待 llm 渠道）"},
	{"generate_reviews", "0 9 * * *", "自动复盘（通道闸门：待 llm 渠道）"},
	{"weekly_review", "0 8 * * 1", "运营周报（通道闸门：待 llm/推送联调）"},
	{"plan_expiry_notice", "0 10 * * *", "到期提醒（已迁：站内通知；机器人 push 未迁）"},
	{"purge_retention", "0 4 * * *", "保留期清理（已迁：removal 重扫步未迁，detail 如实标）"},
	{"sweep_local_recipes", "20 */6 * * *", "本机配方巡跑（通道闸门：待本机执行体）"},
	{"run_scheduled_agents", "*/10 * * * *", "定时智能体（编排已迁：窗口/三道闸/抢占/回写；起跑面经 Deps 注入）"},
	{"tick_agent_runs", "5,15,25,35,45,55 * * * *", "AI 执行巡检（已迁 ①②③④⑥；⑤流水线判死/⑦接力清扫未迁）"},
}

// AllJobNames 全部 17 个 JobName（含事件型 run_agent_loop）。
var AllJobNames = []string{
	"ingest_hot", "cluster_topics", "crawl_competitors", "daily_recommend", "push_daily_brief",
	"replenish_evergreen", "backfill_metrics", "optimize_memory", "generate_reviews", "weekly_review",
	"plan_expiry_notice", "reconcile_orders", "purge_retention", "run_scheduled_agents",
	"run_agent_loop", "tick_agent_runs", "sweep_local_recipes",
}

// NextCron 计算下一次触发（5 字段: 分 时 日 月 周；支持 * */n 列表 范围，北京时间由进程 TZ 决定）。
func NextCron(expr string, from time.Time) (time.Time, error) {
	f := strings.Fields(expr)
	if len(f) != 5 {
		return time.Time{}, fmt.Errorf("cron 须 5 字段")
	}
	match := func(spec string, v int) bool {
		for _, part := range strings.Split(spec, ",") {
			if part == "*" {
				return true
			}
			if strings.HasPrefix(part, "*/") {
				n, _ := strconv.Atoi(part[2:])
				if n > 0 && v%n == 0 {
					return true
				}
				continue
			}
			if strings.Contains(part, "-") {
				ab := strings.SplitN(part, "-", 2)
				a, _ := strconv.Atoi(ab[0])
				b, _ := strconv.Atoi(ab[1])
				if v >= a && v <= b {
					return true
				}
				continue
			}
			n, err := strconv.Atoi(part)
			if err == nil && n == v {
				return true
			}
		}
		return false
	}
	t := from.Truncate(time.Minute).Add(time.Minute)
	for i := 0; i < 60*24*366; i++ {
		if match(f[0], t.Minute()) && match(f[1], t.Hour()) && match(f[2], t.Day()) && match(f[3], int(t.Month())) && match(f[4], int(t.Weekday())) {
			return t, nil
		}
		t = t.Add(time.Minute)
	}
	return time.Time{}, fmt.Errorf("一年内无触发")
}

// Queue 是 Go 侧队列接口；一期实现 MemoryQueue，Redis 版用标准库 RESP 的 List 语义（非 BullMQ 协议，见包注释）。
type Queue interface {
	Push(job string, payload []byte) error
	Pop() (job string, payload []byte, ok bool)
}
type MemoryQueue struct {
	items []struct {
		job     string
		payload []byte
	}
}

func (q *MemoryQueue) Push(job string, payload []byte) error {
	q.items = append(q.items, struct {
		job     string
		payload []byte
	}{job, payload})
	return nil
}
func (q *MemoryQueue) Pop() (string, []byte, bool) {
	if len(q.items) == 0 {
		return "", nil, false
	}
	it := q.items[0]
	q.items = q.items[1:]
	return it.job, it.payload, true
}
