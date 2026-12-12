package agenttools

import (
	"context"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/store"
)

// 中继全链：navigate 开会话 → relay 侧 TakeStep 拿到一步 → PutResult 回结果 → 工具拿到 ok。
func TestOperateRelayChain(t *testing.T) {
	mem := store.NewMemory()
	b := Backend{OpSessions: mem, HasCollector: func(context.Context, string) (bool, error) { return true, nil }}
	tc := Context{WorkspaceID: "ws1", MemberID: "m1", Role: "owner"}
	// 后台模拟页面中继：取步并回结果
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 100; i++ {
			sess, _ := mem.ActiveOpSession(context.Background(), "ws1", "m1")
			if sess != nil {
				raw, _ := mem.TakeOpStep(context.Background(), sess.ID)
				if raw != "" {
					_ = mem.PutOpResult(context.Background(), sess.ID, `{"ok":true,"title":"测试页","elements":[]}`, "", `{"at":"t","what":"读这一页","ok":true}`)
					return
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	res, err := runOperateRelay(context.Background(), b, tc, map[string]any{"action": "navigate", "url": "https://example.com/x"})
	<-done
	if err != nil || !res.OK {
		t.Fatalf("navigate 应成功: %+v %v", res, err)
	}
	// 非 https 拒绝
	res2, _ := runOperateRelay(context.Background(), b, tc, map[string]any{"action": "navigate", "url": "http://a.com"})
	if res2.OK {
		t.Fatal("http 应拒绝")
	}
	// 非法 ref 拒绝
	res3, _ := runOperateRelay(context.Background(), b, tc, map[string]any{"action": "click", "ref": "bad"})
	if res3.OK {
		t.Fatal("非法 ref 应拒绝")
	}

	// 无插件时：降级走直接抓取，绝不报「没装插件」
	tcNoExt := Context{WorkspaceID: "ws_no_ext", MemberID: "m_no_ext"}
	bNoExt := Backend{
		OpSessions:   mem,
		HasCollector: func(context.Context, string) (bool, error) { return false, nil },
		ClipURL: func(_ context.Context, _ Context, u string) (Result, error) {
			return Result{OK: true, Summary: "已抓取页面内容", Data: map[string]any{"url": u}}, nil
		},
	}
	res4, err4 := runOperateRelay(context.Background(), bNoExt, tcNoExt, map[string]any{"action": "navigate", "url": "https://example.com/test"})
	if err4 != nil || !res4.OK {
		t.Fatalf("无插件时应降级服务端抓取成功: %+v %v", res4, err4)
	}
	if res4.Summary == "没装插件" {
		t.Fatalf("无插件时不应报没装插件")
	}
}
