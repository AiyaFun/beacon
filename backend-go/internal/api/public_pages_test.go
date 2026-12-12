package api

import (
	"strings"
	"testing"
	"time"
)

func TestPublicHelpers(t *testing.T) {
	if got := normalizeNiche("  职场成长!! "); got != "职场成长" {
		t.Fatalf("niche: %q", got)
	}
	if got := normalizeNiche("x"); got != presetNiches[0] {
		t.Fatalf("niche fallback: %q", got)
	}
	if len(evergreenBoard("职场成长")) != 8 {
		t.Fatal("evergreen 应 8 条")
	}
	if evergreenBoard("a") != nil {
		t.Fatal("1 字赛道不应产出")
	}
	// 日历：2026-10-19 应至少有重阳（10-18 已过则跳）之外的近节点，不 panic 且有序
	nodes := upcomingNodes(time.Date(2026, 10, 18, 16, 0, 0, 0, time.UTC))
	found := false
	for _, n := range nodes {
		if n.Node.Key == "sales1111" && n.DaysUntil == 24 {
			found = true
		}
	}
	if !found {
		t.Fatalf("双11 应为 24 天（UTC 日期口径）: %+v", nodes)
	}
	for i := 1; i < len(nodes); i++ {
		if nodes[i].DaysUntil < nodes[i-1].DaysUntil {
			t.Fatal("节点应按天数升序")
		}
	}
	if len(nodes) > 6 {
		// 页面截 6，函数本身可更多
	}
	// JSON-LD 空清单不输出
	if itemListLd("/x", "n", "d", nil) != nil {
		t.Fatal("空清单应为 nil")
	}
	ld := itemListLd("/x", "n", "d", []map[string]any{{"name": " a  b "}})
	s, _ := ld["itemListElement"].([]map[string]any)
	if len(s) != 1 || s[0]["name"] != "a b" {
		t.Fatalf("ld clean: %+v", s)
	}
	if !strings.Contains(relTime(time.Now().Add(-30*time.Minute), time.Now()), "刚刚") {
		t.Fatal("relTime")
	}
}
