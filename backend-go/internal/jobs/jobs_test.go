package jobs

import (
	"testing"
	"time"
)

func TestNextCron(t *testing.T) {
	from := time.Date(2026, 10, 17, 12, 0, 0, 0, time.Local)
	n, err := NextCron("0 5 * * *", from)
	if err != nil || n.Hour() != 5 || n.Day() != 18 {
		t.Fatalf("%v %v", n, err)
	}
	n, err = NextCron("*/10 * * * *", from)
	if err != nil || n.Minute() != 10 {
		t.Fatalf("%v %v", n, err)
	}
	n, err = NextCron("5,35 * * * *", from)
	if err != nil || n.Minute() != 5 {
		t.Fatalf("%v %v", n, err)
	}
	if _, err := NextCron("bad", from); err == nil {
		t.Fatal("坏 cron 应报错")
	}
}
func TestMemoryQueue(t *testing.T) {
	q := &MemoryQueue{}
	_ = q.Push("a", []byte("1"))
	j, p, ok := q.Pop()
	if !ok || j != "a" || string(p) != "1" {
		t.Fatal("queue")
	}
}
