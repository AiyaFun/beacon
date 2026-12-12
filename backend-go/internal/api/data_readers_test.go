package api

import (
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/store"
)

// 合成验证（轮14-①）：提问归属 key 口径 + 原声话题/分类，不回身份字段。
func TestReadersSynthetic(t *testing.T) {
	items := []store.QuestionItem{
		{Title: "价格多少", Platform: strp2("douyin"), AskedBreak: `{"v123":3,"unknown":9,"sha:abc":5}`},
		{Title: "什么时候发货", Platform: strp2("douyin"), AskedBreak: `{"v123":1}`},
		{Title: "无平台提问", Platform: nil, AskedBreak: `{"v123":2}`},
	}
	byWork := groupQuestionsByWork(items)
	list := byWork["douyin:v123"]
	if len(list) != 2 || list[0]["count"].(int) != 3 {
		t.Fatalf("归属口径: %v", byWork)
	}
	if len(byWork) != 1 {
		t.Fatalf("unknown/sha/无平台应跳过: %v", byWork)
	}
	// 话题：DF≥2 才出，「多少钱」吸收「少钱」
	texts := []string{"这个多少钱啊", "请问多少钱", "多少钱能发货", "画质真不错"}
	concerns := extractConcerns(texts, 12)
	found := false
	for _, c := range concerns {
		if c.Term == "多少钱" && c.Docs == 3 {
			found = true
		}
		if c.Term == "少钱" {
			t.Fatalf("子串应被吸收: %v", concerns)
		}
	}
	if !found {
		t.Fatalf("话题口径: %v", concerns)
	}
	// 端点冒烟 + 脱敏：种子带评论，响应不得出现 author 字段名
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	now := time.Now()
	mem.ReaderCommentsSeed = []store.ReaderCommentRow{
		{ID: "c1", Text: "这个多少钱啊", Kind: "question", Platform: "douyin", WorkKey: "v123", CollectedAt: now},
		{ID: "c2", Text: "请问多少钱", Kind: "question", Platform: "douyin", WorkKey: "v123", CollectedAt: now},
	}
	r := do(a, "GET", "/api/app/data/readers", h, "")
	body := r.Body.String()
	if r.Code != 200 || !strings.Contains(body, `"total":2`) {
		t.Fatalf("readers: %d %s", r.Code, body[:min(400, len(body))])
	}
	if strings.Contains(body, "author") {
		t.Fatalf("不得回 author 字段: %s", body[:min(500, len(body))])
	}
	// 空态：换个无数据账号口径由 total=0 断言（同 App 清空种子后）
	mem.ReaderCommentsSeed = nil
	mem.Inspirations = nil
	r2 := do(a, "GET", "/api/app/data/readers", h, "")
	if !strings.Contains(r2.Body.String(), `"total":0`) {
		t.Fatalf("空态: %s", r2.Body.String()[:min(300, len(r2.Body.String()))])
	}
}

func strp2(s string) *string { return &s }
