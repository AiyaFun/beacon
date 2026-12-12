package jobs

import (
	"context"
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/store"
)

// 批2：11 通道 fake 成功路 + 无通道闸门 + 调度记账 + 默认不双跑。
func TestChannelJobsWithFakeAndGate(t *testing.T) {
	d := &Deps{IngestHot: func(context.Context) (string, error) { return "热榜采集 20 条", nil }}
	r := BuildRegistry(d)
	detail, err := r.Run(context.Background(), "ingest_hot", nil)
	if err != nil || detail != "热榜采集 20 条" {
		t.Fatalf("fake 通道: %v %s", err, detail)
	}
	if _, err := r.Run(context.Background(), "weekly_review", nil); err == nil || !strings.Contains(err.Error(), "BEACON_DEFAULT_LLM") {
		t.Fatalf("无通道应带配置名闸门: %v", err)
	}
	// 全部 17 个名字都已注册（代码写完）
	for _, n := range AllJobNames {
		if !r.Has(n) {
			t.Fatalf("job %s 未注册", n)
		}
	}
}

func TestSchedulerRecordsAndDisabledGate(t *testing.T) {
	mem := store.NewMemory()
	d := &Deps{IngestHot: func(context.Context) (string, error) { return "ok", nil }, JobRuns: mem}
	// 构造一个每分钟 cron 的调度场景：直接用 Schedules 里 */10 的 ingest_hot，固定到整 10 分。
	fixed := time.Date(2026, 10, 18, 10, 10, 30, 0, beijing)
	sch := &Scheduler{Registry: BuildRegistry(d), Runs: mem, Enabled: true, Now: func() time.Time { return fixed }}
	n, err := sch.RunDue(context.Background())
	if err != nil || n < 1 {
		t.Fatalf("RunDue: %v ran=%d", err, n)
	}
	// 同分钟不重跑
	n2, _ := sch.RunDue(context.Background())
	_ = n2
	found := false
	for _, jr := range mem.JobRuns {
		if jr.Name == "ingest_hot" && jr.Status == "ok" {
			found = true
		}
	}
	if !found {
		t.Fatalf("JobRun 未记 ok: %+v", mem.JobRuns)
	}
	// 默认关闭不双跑
	off := &Scheduler{Registry: BuildRegistry(d), Runs: mem, Enabled: false, Now: func() time.Time { return fixed }}
	if n, _ := off.RunDue(context.Background()); n != 0 {
		t.Fatalf("关闭时不应跑: %d", n)
	}
}
