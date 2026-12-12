package account

import (
	"testing"
	"time"
)

func TestPlanDeletion(t *testing.T) {
	future := time.Now().Add(30 * 24 * time.Hour)
	// owner 且有其他成员 → 硬拦、无清单
	p := PlanDeletion("owner", PlanData{Plan: "personal", PlanExpiresAt: &future,
		Others: []MemberLite{{ID: "m2", Name: "乙", Role: "editor"}},
		Counts: map[string]int{"drafts": 3}}, time.Now())
	if p.Scope != "tenant" || p.Blocked == "" || len(p.Inventory) != 0 {
		t.Fatalf("应硬拦且无清单: %+v", p)
	}
	if p.PaidUntil == nil {
		t.Fatal("付费未到期应回 paidUntil")
	}
	// owner 无其他成员 → 全清单，顺序与计数对位
	p = PlanDeletion("owner", PlanData{Plan: "free", Counts: map[string]int{"drafts": 3, "llmLogs": 9}}, time.Now())
	if p.Blocked != "" || len(p.Inventory) != 36 {
		t.Fatalf("清单应 36 行: %d", len(p.Inventory))
	}
	if p.Inventory[6].Key != "drafts" || p.Inventory[6].Count != 3 {
		t.Fatalf("drafts 行不对: %+v", p.Inventory[6])
	}
	if p.PaidUntil != nil {
		t.Fatal("free 不应有 paidUntil")
	}
	// 非 owner → member scope、无清单
	p = PlanDeletion("editor", PlanData{Plan: "personal"}, time.Now())
	if p.Scope != "member" || len(p.Inventory) != 0 {
		t.Fatalf("成员 scope 不对: %+v", p)
	}
	counts := InventoryToCounts(p.Inventory)
	_ = counts
}
