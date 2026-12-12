package jobs

import (
	"bufio"
	"fmt"
	"net"
	"strings"
	"time"
)

// RedisQueue 用 RESP 协议的 LPUSH/RPOP 实现简单队列（标准库 net，无新依赖）。
// 注意：这不是 BullMQ：TS worker 的 Streams/Lua/重试语义不在此列。Go 与 TS worker 不得同时消费同一队列。
type RedisQueue struct {
	Addr, Queue string
	Timeout     time.Duration
}

func (q *RedisQueue) cmd(args ...string) (string, error) {
	conn, err := net.DialTimeout("tcp", q.Addr, 5*time.Second)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	var b strings.Builder
	fmt.Fprintf(&b, "*%d\r\n", len(args))
	for _, a := range args {
		fmt.Fprintf(&b, "$%d\r\n%s\r\n", len(a), a)
	}
	if _, err := conn.Write([]byte(b.String())); err != nil {
		return "", err
	}
	r := bufio.NewReader(conn)
	line, err := r.ReadString('\n')
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(line, "-") {
		return "", fmt.Errorf("redis: %s", strings.TrimSpace(line))
	}
	if strings.HasPrefix(line, "$") {
		s, _ := r.ReadString('\n')
		return strings.TrimRight(s, "\r\n"), nil
	}
	return strings.TrimSpace(line), nil
}
func (q *RedisQueue) Push(job string, payload []byte) error {
	_, err := q.cmd("LPUSH", q.Queue, job+"|"+string(payload))
	return err
}
func (q *RedisQueue) Pop() (string, []byte, bool) {
	v, err := q.cmd("RPOP", q.Queue)
	if err != nil || v == "" {
		return "", nil, false
	}
	parts := strings.SplitN(v, "|", 2)
	if len(parts) < 2 {
		return v, nil, true
	}
	return parts[0], []byte(parts[1]), true
}
