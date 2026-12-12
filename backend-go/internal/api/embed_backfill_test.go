package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

// 轮21-C：向量补算合成验证（假 embedding 服务，未配回归、落库、二次无目标）。
func TestBackfillMemoryEmbeddingsSynthetic(t *testing.T) {
	a, mem := testApp(t)
	accPtr := "acc1"
	mem.Memories = append(mem.Memories,
		store.MemoryEntryRec{ID: "bm1", WorkspaceID: "ws1", Type: "performance", Content: "清单体完播高", AccountID: &accPtr, Confidence: 0.9, HitCount: 3, Active: true},
		store.MemoryEntryRec{ID: "bm2", WorkspaceID: "ws1", Type: "fact", Content: "已有向量的记忆", AccountID: &accPtr, Confidence: 0.8, HitCount: 2, Active: true, Embedding: "[1,0]"},
		store.MemoryEntryRec{ID: "bm3", WorkspaceID: "ws1", Type: "fact", Content: "未生效不补", AccountID: &accPtr, Confidence: 0.4, HitCount: 1, Active: false},
	)
	// 未配：恒 0、无落库变化
	if n, _ := a.backfillMemoryEmbeddings(context.Background(), "ws1", 200); n != 0 {
		t.Fatalf("未配应补 0，得 %d", n)
	}
	if mem.Memories[0].Embedding != "" {
		t.Fatalf("未配不应落向量")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Input []string `json:"input"`
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &req)
		var sb strings.Builder
		sb.WriteString(`{"data":[`)
		for i := range req.Input {
			if i > 0 {
				sb.WriteString(",")
			}
			sb.WriteString(`{"embedding":[0.6,0.8]}`)
		}
		sb.WriteString(`]}`)
		_, _ = w.Write([]byte(sb.String()))
	}))
	defer srv.Close()
	t.Setenv("BEACON_EMBED_BASE_URL", srv.URL)
	t.Setenv("BEACON_EMBED_API_KEY", "fake-key")
	t.Setenv("BEACON_EMBED_MODEL", "fake-m")
	n, name := a.backfillMemoryEmbeddings(context.Background(), "ws1", 200)
	if n != 1 || name != "remote-embed" {
		t.Fatalf("应补 1 条: n=%d name=%q", n, name)
	}
	var vec []float64
	if json.Unmarshal([]byte(mem.Memories[0].Embedding), &vec) != nil || len(vec) != 1024 {
		t.Fatalf("落库向量应 1024 维 JSON: len=%d", len(vec))
	}
	if mem.Memories[2].Embedding != "" {
		t.Fatalf("未生效记忆不应补")
	}
	// 二次：无缺向量目标 → 0
	if n, _ := a.backfillMemoryEmbeddings(context.Background(), "ws1", 200); n != 0 {
		t.Fatalf("二次应补 0，得 %d", n)
	}
	// 5xx：补 0 不崩
	srvBad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer srvBad.Close()
	t.Setenv("BEACON_EMBED_BASE_URL", srvBad.URL)
	mem.Memories[0].Embedding = ""
	if n, _ := a.backfillMemoryEmbeddings(context.Background(), "ws1", 200); n != 0 {
		t.Fatalf("5xx 应补 0，得 %d", n)
	}
}

// 轮22-2：写时补算——写后落向量、未配零影响、远端失败不挡主流程、去重不重造。
func TestWriteMemoryWithEmbedSynthetic(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Input []string `json:"input"`
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &req)
		var sb strings.Builder
		sb.WriteString(`{"data":[`)
		for i := range req.Input {
			if i > 0 {
				sb.WriteString(",")
			}
			sb.WriteString(`{"embedding":[0.6,0.8]}`)
		}
		sb.WriteString(`]}`)
		_, _ = w.Write([]byte(sb.String()))
	}))
	defer srv.Close()

	// 未配：记忆照写、零向量
	a1, mem1 := testApp(t)
	a1.writeMemoryWithEmbed(context.Background(), "ws1", "acc1", "preference", "清单体完播更高", 0.4)
	if len(mem1.Memories) != 1 || mem1.Memories[0].Embedding != "" {
		t.Fatalf("未配应写记忆不写向量: %+v", mem1.Memories)
	}
	// 配了：写后落 1024 维向量
	a2, mem2 := testApp(t)
	t.Setenv("BEACON_EMBED_BASE_URL", srv.URL)
	t.Setenv("BEACON_EMBED_API_KEY", "fake-key")
	t.Setenv("BEACON_EMBED_MODEL", "fake-m")
	a2.writeMemoryWithEmbed(context.Background(), "ws1", "acc1", "preference", "清单体完播更高", 0.4)
	if len(mem2.Memories) != 1 {
		t.Fatalf("应写 1 条: %+v", mem2.Memories)
	}
	var vec []float64
	if json.Unmarshal([]byte(mem2.Memories[0].Embedding), &vec) != nil || len(vec) != 1024 {
		t.Fatalf("写后应落向量: len=%d", len(vec))
	}
	emb1 := mem2.Memories[0].Embedding
	// 同内容再写（去重累加）：hitCount 涨、向量不重造（同一行同一向量）
	a2.writeMemoryWithEmbed(context.Background(), "ws1", "acc1", "preference", "清单体完播更高", 0.4)
	if len(mem2.Memories) != 1 || mem2.Memories[0].HitCount != 2 || mem2.Memories[0].Embedding != emb1 {
		t.Fatalf("去重应累加不重造: %+v", mem2.Memories[0])
	}
	// 远端 500：主流程照写、无向量、不崩
	srvBad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer srvBad.Close()
	t.Setenv("BEACON_EMBED_BASE_URL", srvBad.URL)
	a2.writeMemoryWithEmbed(context.Background(), "ws1", "acc1", "fact", "远端挂了也照写", 0.4)
	found := false
	for _, m := range mem2.Memories {
		if m.Content == "远端挂了也照写" {
			found = m.Embedding == ""
		}
	}
	if !found {
		t.Fatalf("远端失败应照写无向量: %+v", mem2.Memories)
	}
}
