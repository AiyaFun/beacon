package llm

// 配额：对位 TS lib/quota.ts 的分档与 assert/release 口径。
// 档位表逐字移植（含 enterprise 保留档与未知 plan 落 free 的注释口径）；
// 周期按北京时间划日/月；月度先占、日度不过把月度还回去（防名额泄漏）；
// release 与 assert 严格同 (租户, 来源) 分桶。计数器接口隔离：生产应接
// Redis/DB 原子计数（未迁，见文档），本包给内存实现供契约测试与单机形态。

import (
	"fmt"
	"sync"
	"time"
)

type QuotaTier struct{ Daily, Monthly int }

var platformTiers = map[string]QuotaTier{
	"free":       {30, 300},
	"trial":      {200, 3000},
	"personal":   {200, 3000},
	"byok":       {30, 300},
	"enterprise": {5000, 100000},
}

var byokTier = QuotaTier{5000, 100000}

// TierFor 对位 TS tierFor：byok 来源 free/未知 plan 落 free 档，其余护栏档。
func TierFor(plan, source string) QuotaTier {
	if source == "byok" {
		if plan == "free" {
			return platformTiers["free"]
		}
		if _, ok := platformTiers[plan]; !ok {
			return platformTiers["free"]
		}
		return byokTier
	}
	if t, ok := platformTiers[plan]; ok {
		return t
	}
	return platformTiers["free"]
}

// QuotaExceededError 对位 TS 同名错误：文案可直接展示给用户。
type QuotaExceededError struct {
	Scope   string // daily | monthly
	Message string
}

func (e *QuotaExceededError) Error() string { return e.Message }

func monthlyExceededMsg(plan, source string, tier QuotaTier) string {
	if source == "byok" {
		if plan == "free" {
			return fmt.Sprintf("免费版自带 Key 每月限 %d 次。购买「自带 Key 版」后不限量使用（防滥用护栏 100,000 次/月）。", tier.Monthly)
		}
		return fmt.Sprintf("本月 AI 调用次数已达安全上限（%d 次），请联系我们排查是否存在异常调用。", tier.Monthly)
	}
	return fmt.Sprintf("本月 AI 调用额度已用尽（%d 次/月）。可升级套餐，或在「接入与密钥」配置自己的 API Key 后不占用平台额度。", tier.Monthly)
}

func dailyExceededMsg(plan, source string, tier QuotaTier) string {
	if source == "byok" {
		if plan == "free" {
			return fmt.Sprintf("免费版自带 Key 每日限 %d 次。购买「自带 Key 版」后不限量使用（防滥用护栏 5,000 次/天）。", tier.Daily)
		}
		return fmt.Sprintf("今日 AI 调用次数已达安全上限（%d 次），请明日再试或联系我们。", tier.Daily)
	}
	return fmt.Sprintf("今日 AI 调用额度已用尽（%d 次/天），明日 0 点重置。可升级套餐，或在「接入与密钥」配置自己的 API Key。", tier.Daily)
}

var beijing = time.FixedZone("CST", 8*3600)

// BeijingDayStart / BeijingMonthStart 按北京时间划周期（与 TS lib/beijing 同口径）。
func BeijingDayStart(t time.Time) time.Time {
	b := t.In(beijing)
	return time.Date(b.Year(), b.Month(), b.Day(), 0, 0, 0, 0, beijing)
}
func BeijingMonthStart(t time.Time) time.Time {
	b := t.In(beijing)
	return time.Date(b.Year(), b.Month(), 1, 0, 0, 0, 0, beijing)
}

// Counter 是准入计数器（key 首次出现用账本 seed 播种）。
type Counter interface {
	Reserve(key string, seed, limit int) (used int, ok bool)
	Release(key string)
}

// MemoryCounter 进程内计数器（单机/契约测试用；多实例生产须换共享实现）。
type MemoryCounter struct {
	mu sync.Mutex
	m  map[string]int
}

func NewMemoryCounter() *MemoryCounter { return &MemoryCounter{m: map[string]int{}} }

func (c *MemoryCounter) Reserve(key string, seed, limit int) (int, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cur, seen := c.m[key]
	if !seen {
		cur = seed
	}
	if cur >= limit {
		c.m[key] = cur
		return cur, false
	}
	c.m[key] = cur + 1
	return cur + 1, true
}

func (c *MemoryCounter) Release(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if v, ok := c.m[key]; ok && v > 0 {
		c.m[key] = v - 1 // 防御性不减到负数（与 TS 一致）
	}
}

// QuotaGate 汇齐配额判定输入。LedgerCount 按 (tenant, source, since) 数账本非 mock 行。
type QuotaGate struct {
	Enabled     bool
	Counter     Counter
	LedgerCount func(tenantID, source string, since time.Time) (int, error)
	PlanOf      func(tenantID string) string
	Now         func() time.Time
}

func (g *QuotaGate) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

func (g *QuotaGate) dayKey(tenantID, source string) string {
	return "llmq:" + tenantID + ":" + source + ":d:" + g.now().In(beijing).Format("2006-01-02")
}
func (g *QuotaGate) monthKey(tenantID, source string) string {
	return "llmq:" + tenantID + ":" + source + ":m:" + g.now().In(beijing).Format("2006-01")
}

// Assert 对位 assertLlmQuota：tenant 空或未启用直接放行；月先占、日不过还月。
func (g *QuotaGate) Assert(tenantID, source string) error {
	if tenantID == "" || !g.Enabled || g.Counter == nil {
		return nil
	}
	plan := "free"
	if g.PlanOf != nil {
		plan = g.PlanOf(tenantID)
	}
	tier := TierFor(plan, source)
	var dailySeed, monthlySeed int
	if g.LedgerCount != nil {
		var err error
		if dailySeed, err = g.LedgerCount(tenantID, source, BeijingDayStart(g.now())); err != nil {
			dailySeed = 0
		}
		if monthlySeed, err = g.LedgerCount(tenantID, source, BeijingMonthStart(g.now())); err != nil {
			monthlySeed = 0
		}
	}
	mk, dk := g.monthKey(tenantID, source), g.dayKey(tenantID, source)
	if _, ok := g.Counter.Reserve(mk, monthlySeed, tier.Monthly); !ok {
		return &QuotaExceededError{Scope: "monthly", Message: monthlyExceededMsg(plan, source, tier)}
	}
	if _, ok := g.Counter.Reserve(dk, dailySeed, tier.Daily); !ok {
		g.Counter.Release(mk) // 日度拦下，月度名额还回去（防泄漏，与 TS 一致）
		return &QuotaExceededError{Scope: "daily", Message: dailyExceededMsg(plan, source, tier)}
	}
	return nil
}

// Release 对位 releaseLlmQuota：日+月各还一个，同桶。
func (g *QuotaGate) Release(tenantID, source string) {
	if tenantID == "" || !g.Enabled || g.Counter == nil {
		return
	}
	g.Counter.Release(g.dayKey(tenantID, source))
	g.Counter.Release(g.monthKey(tenantID, source))
}
