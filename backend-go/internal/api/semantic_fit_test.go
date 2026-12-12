package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 轮22-1：semanticPersonaFit 三约束逐条合成验证（假 embedding 服务，绝不真调）。
func TestSemanticPersonaFitConstraints(t *testing.T) {
	a, _ := testApp(t)
	card := personaCard{Niche: "空调省电", Identity: "家电博主", CanDo: []string{"实测"}}
	titles := []string{"AI绘画入门教程", "空调省电技巧大全", "足球新闻播报", "负相关标题"}
	// 约束1：未配（mocked）→ 空表、原序
	t.Setenv("BEACON_EMBED_BASE_URL", "")
	t.Setenv("BEACON_EMBED_API_KEY", "")
	if got := a.semanticPersonaFit(context.Background(), titles, card); len(got) != 0 {
		t.Fatalf("未配应回空表: %v", got)
	}
	order := a.orderHotByPersonaFit(context.Background(), titles, card)
	for i, oi := range order {
		if oi != i {
			t.Fatalf("未配应原序: %v", order)
		}
	}
	// 假服务：含「绘画」或「空调」回 [1,0]、「负相关」回 [-1,0]、其余 [0,1]
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var req struct {
			Input []string `json:"input"`
		}
		_ = json.Unmarshal(b, &req)
		var sb strings.Builder
		sb.WriteString(`{"data":[`)
		for i, txt := range req.Input {
			if i > 0 {
				sb.WriteString(",")
			}
			switch {
			case strings.Contains(txt, "负相关"):
				sb.WriteString(`{"embedding":[-1,0]}`)
			case strings.Contains(txt, "绘画") || strings.Contains(txt, "空调"):
				sb.WriteString(`{"embedding":[1,0]}`)
			default:
				sb.WriteString(`{"embedding":[0,1]}`)
			}
		}
		sb.WriteString(`]}`)
		_, _ = w.Write([]byte(sb.String()))
	}))
	defer srv.Close()
	t.Setenv("BEACON_EMBED_BASE_URL", srv.URL)
	t.Setenv("BEACON_EMBED_API_KEY", "fake-key")
	t.Setenv("BEACON_EMBED_MODEL", "fake-m")
	got := a.semanticPersonaFit(context.Background(), titles, card)
	// 约束3a：语义捞回词形漏配（绘画与人设无共享 2-gram，语义≈1）
	if got["AI绘画入门教程"] < 0.99 {
		t.Fatalf("语义应捞回同义: %v", got)
	}
	// 约束3b：负余弦按 0
	if got["负相关标题"] != 0 {
		t.Fatalf("负余弦应钳 0: %v", got)
	}
	if got["足球新闻播报"] != 0 {
		t.Fatalf("正交应 0: %v", got)
	}
	// 排序：语义命中的绘画应排到足球之前（只加不减的效果面）
	order = a.orderHotByPersonaFit(context.Background(), titles, card)
	pos := map[string]int{}
	for i, oi := range order {
		pos[titles[oi]] = i
	}
	if pos["AI绘画入门教程"] > pos["足球新闻播报"] {
		t.Fatalf("语义命中应上抬: %v", order)
	}
	if pos["空调省电技巧大全"] != 0 && pos["AI绘画入门教程"] != 0 {
		t.Fatalf("高 fit 应在前: %v", order)
	}
	// 约束2：远端 500 → 空表、不阻塞、原序
	srvBad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer srvBad.Close()
	t.Setenv("BEACON_EMBED_BASE_URL", srvBad.URL)
	if got := a.semanticPersonaFit(context.Background(), titles, card); len(got) != 0 {
		t.Fatalf("失败应回空表: %v", got)
	}
	order = a.orderHotByPersonaFit(context.Background(), titles, card)
	for i, oi := range order {
		if oi != i {
			t.Fatalf("失败应原序: %v", order)
		}
	}
	// 无人设文本 → 空表
	if got := a.semanticPersonaFit(context.Background(), titles, personaCard{}); len(got) != 0 {
		t.Fatalf("无人设应回空表")
	}
}
