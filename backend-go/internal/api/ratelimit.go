package api

// 共享限流存储（轮23-1②）：对位 lib/ratelimit.ts——配 REDIS_URL 走 Redis 滑动窗口 Lua
// （跨实例共享计数），未配回进程内；存储故障默认 fail-closed（拒绝），与 TS 同取向。
// Go 侧用最小 RESP 客户端直发 EVAL，不引新依赖；Lua 脚本与 TS 逐字一致。

import (
	"bufio"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const slidingWindowLua = `
local key = KEYS[1]
local now = tonumber(ARGV[1])
local window = tonumber(ARGV[2])
local limit = tonumber(ARGV[3])
local member = ARGV[4]
redis.call('ZREMRANGEBYSCORE', key, 0, now - window)
local count = redis.call('ZCARD', key)
if count >= limit then
  local oldest = redis.call('ZRANGE', key, 0, 0, 'WITHSCORES')
  redis.call('PEXPIRE', key, window)
  return {0, 0, math.floor(tonumber(oldest[2]) + window)}
end
redis.call('ZADD', key, now, member)
redis.call('PEXPIRE', key, window)
local first = redis.call('ZRANGE', key, 0, 0, 'WITHSCORES')
return {1, limit - count - 1, math.floor(tonumber(first[2]) + window)}
`

type rateStore interface {
	hit(key string, limit int, window time.Duration) bool
}

// ── 进程内实现（未配 REDIS_URL，与 TS dev 态同口径）──
type memRateStore struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

func newMemRateStore() *memRateStore { return &memRateStore{hits: map[string][]time.Time{}} }

func (m *memRateStore) hit(key string, limit int, window time.Duration) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	kept := m.hits[key][:0]
	for _, t := range m.hits[key] {
		if now.Sub(t) < window {
			kept = append(kept, t)
		}
	}
	if len(kept) >= limit {
		m.hits[key] = kept
		return false
	}
	m.hits[key] = append(kept, now)
	return true
}

// ── Redis 实现（最小 RESP 客户端）──
type redisRateStore struct {
	addr string
	user string
	pass string
	db   int
}

func redisRateStoreFromURL(raw string) (*redisRateStore, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	host := u.Host
	if !strings.Contains(host, ":") {
		host += ":6379"
	}
	rs := &redisRateStore{addr: host}
	if u.User != nil {
		rs.user = u.User.Username()
		rs.pass, _ = u.User.Password()
	}
	if p := strings.Trim(u.Path, "/"); p != "" {
		rs.db, _ = strconv.Atoi(p)
	}
	return rs, nil
}

func (rs *redisRateStore) hit(key string, limit int, window time.Duration) bool {
	res, err := rs.eval(slidingWindowLua, key, limit, window)
	if err != nil {
		return false // fail-closed：存储故障拒绝（TS 默认口径）
	}
	return res == 1
}

func (rs *redisRateStore) eval(script, key string, limit int, window time.Duration) (int64, error) {
	conn, err := net.DialTimeout("tcp", rs.addr, 2*time.Second)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	r := bufio.NewReader(conn)
	if rs.pass != "" {
		var auth []string
		if rs.user != "" {
			auth = []string{"AUTH", rs.user, rs.pass}
		} else {
			auth = []string{"AUTH", rs.pass}
		}
		if err := writeRESP(conn, auth...); err != nil {
			return 0, err
		}
		if _, err := readRESP(r); err != nil {
			return 0, err
		}
	}
	if rs.db != 0 {
		if err := writeRESP(conn, "SELECT", strconv.Itoa(rs.db)); err != nil {
			return 0, err
		}
		if _, err := readRESP(r); err != nil {
			return 0, err
		}
	}
	nowMs := time.Now().UnixMilli()
	member := fmt.Sprintf("%d-%d", nowMs, time.Now().UnixNano()%100000000)
	if err := writeRESP(conn, "EVAL", script, "1", key,
		strconv.FormatInt(nowMs, 10), strconv.FormatInt(window.Milliseconds(), 10),
		strconv.Itoa(limit), member); err != nil {
		return 0, err
	}
	v, err := readRESP(r)
	if err != nil {
		return 0, err
	}
	arr, ok := v.([]any)
	if !ok || len(arr) == 0 {
		return 0, fmt.Errorf("redis eval reply shape")
	}
	n, ok := arr[0].(int64)
	if !ok {
		return 0, fmt.Errorf("redis eval reply type")
	}
	return n, nil
}

func writeRESP(conn net.Conn, args ...string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "*%d\r\n", len(args))
	for _, a := range args {
		fmt.Fprintf(&b, "$%d\r\n%s\r\n", len(a), a)
	}
	_, err := conn.Write([]byte(b.String()))
	return err
}

func readRESP(r *bufio.Reader) (any, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	if len(line) < 3 {
		return nil, fmt.Errorf("resp short")
	}
	switch line[0] {
	case '+':
		return strings.TrimRight(line[1:], "\r\n"), nil
	case '-':
		return nil, fmt.Errorf("redis error: %s", strings.TrimRight(line[1:], "\r\n"))
	case ':':
		return strconv.ParseInt(strings.TrimRight(line[1:], "\r\n"), 10, 64)
	case '$':
		n, err := strconv.Atoi(strings.TrimRight(line[1:], "\r\n"))
		if err != nil || n < 0 {
			return nil, err
		}
		buf := make([]byte, n+2)
		total := 0
		for total < len(buf) {
			m, err := r.Read(buf[total:])
			if err != nil {
				return nil, err
			}
			total += m
		}
		return string(buf[:n]), nil
	case '*':
		n, err := strconv.Atoi(strings.TrimRight(line[1:], "\r\n"))
		if err != nil || n < 0 {
			return nil, err
		}
		out := make([]any, 0, n)
		for i := 0; i < n; i++ {
			v, err := readRESP(r)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	}
	return nil, fmt.Errorf("resp unknown prefix %q", line[0])
}

// defaultRateStore 按 env 选实现（进程级单例）：REDIS_URL 在 → Redis 共享；不在 → 进程内。
var defaultRateStore rateStore
var defaultRateOnce sync.Once

func rateStoreDefault() rateStore {
	defaultRateOnce.Do(func() {
		if raw := os.Getenv("REDIS_URL"); raw != "" {
			if rs, err := redisRateStoreFromURL(raw); err == nil {
				defaultRateStore = rs
				return
			}
		}
		defaultRateStore = newMemRateStore()
	})
	return defaultRateStore
}
