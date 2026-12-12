package agent

import "fmt"

// 队列（对位 queue.ts）。
const (
	MaxConcurrentRuns = 3
	MaxQueuedRuns     = 10
	QueuedStaleDays   = 7
)

// QueueDecision 对位 QueueDecision。
type QueueDecision struct {
	Status        string // running | queued
	QueuePosition int
}

// DecideQueue 对位 decideQueue 的纯判定：排满当场拒；已有排队时一律队尾
// （不许插队）；只数 running 占名额（挂起不占，防死锁，理由见 TS 注释）。
// 竞态口径与 TS 一致：明文容忍偶发超发，不上分布式锁。
func DecideQueue(running, queued int) (QueueDecision, error) {
	if queued >= MaxQueuedRuns {
		return QueueDecision{}, fmt.Errorf("排队的任务已经有 %d 个了，先看看它们跑得怎么样再派新的吧（同时最多排 %d 个）。", queued, MaxQueuedRuns)
	}
	if running >= MaxConcurrentRuns || queued > 0 {
		return QueueDecision{Status: StatusQueued, QueuePosition: queued + 1}, nil
	}
	return QueueDecision{Status: StatusRunning, QueuePosition: 0}, nil
}

// ShouldPromote 对位 promoteQueued 的提拔判定（一次只提拔一个最久的）。
func ShouldPromote(running int) bool { return running < MaxConcurrentRuns }
