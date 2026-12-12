package api

// 共享限流合成验证（轮23-1②）：假 Redis（内存 zset 实现滑动窗口语义）证明跨实例共享计数；
// 未配时进程内实例各自独立（与 TS dev 态同口径）；存储故障 fail-closed。

import (
	"bufio"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeRedis struct {
	mu   sync.Mutex
	zset map[string]map[string]int64
}

func startFakeRedis(t *testing.T) (*fakeRedis, string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	fr := &fakeRedis{zset: map[string]map[string]int64{}}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go fr.serve(c)
		}
	}()
	return fr, ln.Addr().String()
}

func (f *fakeRedis) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	for {
		v, err := readRESP(r)
		if err != nil {
			return
		}
		arr, ok := v.([]any)
		if !ok || len(arr) == 0 {
			return
		}
		cmd, _ := arr[0].(string)
		switch strings.ToUpper(cmd) {
		case "PING":
			_, _ = c.Write([]byte("+PONG\r\n"))
		case "AUTH", "SELECT":
			_, _ = c.Write([]byte("+OK\r\n"))
		case "EVAL":
			// arr: EVAL script numkeys key now window limit member —— 按 TS Lua 同语义在内存执行
			key, _ := arr[3].(string)
			nowMs, _ := strconv.ParseInt(fmt.Sprint(arr[4]), 10, 64)
			winMs, _ := strconv.ParseInt(fmt.Sprint(arr[5]), 10, 64)
			limit, _ := strconv.ParseInt(fmt.Sprint(arr[6]), 10, 64)
			member, _ := arr[7].(string)
			f.mu.Lock()
			z := f.zset[key]
			if z == nil {
				z = map[string]int64{}
				f.zset[key] = z
			}
			for m, sc := range z {
				if sc <= nowMs-winMs {
					delete(z, m)
				}
			}
			if int64(len(z)) >= limit {
				f.mu.Unlock()
				_, _ = c.Write([]byte("*3\r\n:0\r\n:0\r\n:0\r\n"))
				continue
			}
			z[member] = nowMs
			f.mu.Unlock()
			_, _ = fmt.Fprintf(c, "*3\r\n:1\r\n:%d\r\n:%d\r\n", limit-int64(len(z)), nowMs+winMs)
		default:
			_, _ = c.Write([]byte("-ERR unknown\r\n"))
		}
	}
}

func TestSharedRateLimitCrossInstance(t *testing.T) {
	_, addr := startFakeRedis(t)
	// 两个独立「实例」（各自新建连接）共享同一计数：limit=3 时第 4 次跨实例被拒
	a := &redisRateStore{addr: addr}
	b := &redisRateStore{addr: addr}
	key := "rl:test:cross"
	for i := 0; i < 2; i++ {
		if !a.hit(key, 3, time.Minute) {
			t.Fatalf("实例A第%d次应放行", i+1)
		}
	}
	if !b.hit(key, 3, time.Minute) {
		t.Fatal("实例B第3次应放行")
	}
	if b.hit(key, 3, time.Minute) || a.hit(key, 3, time.Minute) {
		t.Fatal("跨实例第4次应被共享计数拒绝")
	}
	// 进程内实现：同实例计数、窗口外恢复
	m := newMemRateStore()
	if !m.hit("k", 1, 50*time.Millisecond) || m.hit("k", 1, 50*time.Millisecond) {
		t.Fatal("进程内同实例应计数")
	}
	time.Sleep(60 * time.Millisecond)
	if !m.hit("k", 1, 50*time.Millisecond) {
		t.Fatal("窗口过期后应恢复")
	}
	// 存储故障 fail-closed：连不上 Redis 一律拒绝（TS 默认口径）
	dead := &redisRateStore{addr: "127.0.0.1:1"}
	if dead.hit("k", 10, time.Minute) {
		t.Fatal("Redis 故障应 fail-closed 拒绝")
	}
	// URL 解析：带密码与 db
	rs, err := redisRateStoreFromURL("redis://user:pass@127.0.0.1:6380/2")
	if err != nil || rs.addr != "127.0.0.1:6380" || rs.user != "user" || rs.pass != "pass" || rs.db != 2 {
		t.Fatalf("REDIS_URL 解析: %+v err=%v", rs, err)
	}
}
