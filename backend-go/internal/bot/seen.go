package bot

import "sync"

// SeenSet 入站消息 id 去重（进程内有界，与 lib/bot/seen.ts 同语义：每集成最近 500 条）。
// 跨实例窗口由平台重推间隔兜底，与 TS 同口径（不为去重单开一张表）。
type SeenSet struct {
	mu   sync.Mutex
	sets map[string]*orderedSet
}

type orderedSet struct {
	order []string
	set   map[string]bool
}

func NewSeenSet() *SeenSet { return &SeenSet{sets: map[string]*orderedSet{}} }

const seenCap = 500

// MarkSeen 第一次见到返回 true；见过返回 false。key 由调用方拼 provider 前缀防撞。
func (s *SeenSet) MarkSeen(integrationID, msgID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	os_, ok := s.sets[integrationID]
	if !ok {
		os_ = &orderedSet{set: map[string]bool{}}
		s.sets[integrationID] = os_
	}
	if os_.set[msgID] {
		return false
	}
	os_.set[msgID] = true
	os_.order = append(os_.order, msgID)
	if len(os_.order) > seenCap {
		delete(os_.set, os_.order[0])
		os_.order = os_.order[1:]
	}
	return true
}

func (s *SeenSet) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sets = map[string]*orderedSet{}
}

// KeyedMutex 同 key 串行（lib/bot/serialize.ts 的 Go 形态：链式互斥，防同群并发丢上下文）。
type KeyedMutex struct {
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

func NewKeyedMutex() *KeyedMutex { return &KeyedMutex{locks: map[string]*sync.Mutex{}} }

func (k *KeyedMutex) Lock(key string) func() {
	k.mu.Lock()
	m, ok := k.locks[key]
	if !ok {
		m = &sync.Mutex{}
		k.locks[key] = m
	}
	k.mu.Unlock()
	m.Lock()
	return m.Unlock
}
