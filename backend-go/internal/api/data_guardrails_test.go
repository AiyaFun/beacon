package api

import (
	"strings"
	"testing"
)

// 合成验证（轮14-③）：安全线阈值与无样本口径。
func TestGuardrailsSynthetic(t *testing.T) {
	// 样本不足三道闸
	if v := topicClashRate([]string{"a", "b"}, nil, 1); v.State != "insufficient" {
		t.Fatalf("选题<5 应 insufficient: %+v", v)
	}
	five := []string{"选题一二三四五", "选题六七八九十", "甲乙丙丁戊己庚", "子丑寅卯辰巳午", "天地玄黄宇宙洪"}
	if v := topicClashRate(five, nil, 0); !strings.Contains(v.Note, "还没订阅") {
		t.Fatalf("无订阅口径: %+v", v)
	}
	if v := topicClashRate(five, []string{"x"}, 1); !strings.Contains(v.Note, "不足 10 条") {
		t.Fatalf("竞对样本口径: %+v", v)
	}
	// 撞题：与竞对近作几乎同题 → 命中
	rivals := []string{}
	for i := 0; i < 10; i++ {
		rivals = append(rivals, "完全不同的竞对作品标题第"+itoa(i)+"篇内容")
	}
	rivals[0] = "选题一二三四五"
	v := topicClashRate(five, rivals, 1)
	if v.State != "ok" || v.Pct == nil || *v.Pct != 20 {
		t.Fatalf("撞题率口径: %+v", v)
	}
	// 误报：零命中不出数；2/10 → 20
	if v := complianceFPRate(0, 0); v.State != "insufficient" {
		t.Fatalf("零命中应 insufficient: %+v", v)
	}
	if v := complianceFPRate(10, 2); v.Pct == nil || *v.Pct != 20 {
		t.Fatalf("误报率口径: %+v", v)
	}
	// 反例：两条空标题不算相似（空集 Jaccard=0）
	if jaccard(textShingles(""), textShingles("")) != 0 {
		t.Fatalf("空集应 0")
	}
}
