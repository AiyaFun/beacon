package api

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestHotProbeParity(t *testing.T) {
	orig := hotProbeHTTP
	defer func() { hotProbeHTTP = orig }()
	hotHealthCache.at = time.Time{}
	hotProbeHTTP = func(_ context.Context, url string, _ time.Duration) (int, error) {
		if url == "https://top.baidu.com/board?tab=realtime" {
			return 200, nil
		}
		return 0, errors.New("dial timeout")
	}
	a, _ := testApp(t)
	board, rss := a.hotHealthBoard(context.Background())
	if len(board) < 2 || board[0].Name != "baidu-web" || !board[0].OK {
		t.Fatalf("baidu probe: %+v", board)
	}
	last := board[len(board)-1]
	if last.Name != "mock-hot" || !last.OK {
		t.Fatalf("mock 兜底应恒 ok: %+v", last)
	}
	// 未配 RSSHub：configured=false 且说明不是故障
	if rss.Configured || rss.OK {
		t.Fatalf("rsshub 未配口径: %+v", rss)
	}
	// 缓存：第二次不再打网络（改掉探针也不影响结果）
	hotProbeHTTP = func(_ context.Context, _ string, _ time.Duration) (int, error) { return 500, nil }
	board2, _ := a.hotHealthBoard(context.Background())
	if !board2[0].OK {
		t.Fatal("60 秒缓存未生效")
	}
	hotHealthCache.at = time.Time{}
}
