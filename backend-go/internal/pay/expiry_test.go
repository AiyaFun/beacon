package pay

import (
	"testing"
	"time"
)

func TestExpiryNoticeFor(t *testing.T) {
	now := time.Date(2026, 10, 18, 10, 0, 0, 0, time.UTC)
	exp := func(d int) *time.Time { tm := now.Add(time.Duration(d) * 24 * time.Hour); return &tm }
	if n := ExpiryNoticeFor("free", exp(3), now, nil); n != nil {
		t.Fatal("free 不提醒")
	}
	if n := ExpiryNoticeFor("personal", nil, now, nil); n != nil {
		t.Fatal("无到期日不提醒")
	}
	n := ExpiryNoticeFor("personal", exp(5), now, nil)
	if n == nil || n.Stage != StageD7 || n.DaysLeft != 5 {
		t.Fatalf("5 天应 d7: %+v", n)
	}
	// 已发当前档 → 不发；不回头补发
	if n := ExpiryNoticeFor("personal", exp(2), now, []ExpiryStage{StageD3}); n != nil {
		t.Fatalf("d3 已发不应再发: %+v", n)
	}
	n = ExpiryNoticeFor("personal", exp(2), now, []ExpiryStage{StageD7})
	if n == nil || n.Stage != StageD3 {
		t.Fatalf("剩 2 天当前档 d3: %+v", n)
	}
	// 过期宽限内
	n = ExpiryNoticeFor("trial", exp(-3), now, nil)
	if n == nil || n.Stage != StageExpired || !n.IsTrial {
		t.Fatalf("过期 3 天应 expired: %+v", n)
	}
	if n := ExpiryNoticeFor("personal", exp(-30), now, nil); n != nil {
		t.Fatal("过期太久不提醒")
	}
	// sentStages 反解
	sent := SentStagesFrom([]string{n.RefID, "other"}, *exp(-3))
	if len(sent) != 1 || sent[0] != StageExpired {
		t.Fatalf("反解不对: %v", sent)
	}
}
