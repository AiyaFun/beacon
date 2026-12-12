package api

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

func TestOnboardingCollectSelfSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	// 闸关：无执行器 → 拒绝且不入队
	before := len(mem.Tasks)
	code, b := postJSON(a, h, "/api/app/onboarding/collect-self", `{"platform":"x"}`)
	if code != 200 || !strings.Contains(b, "还没装采集插件") || len(mem.Tasks) != before {
		t.Fatalf("执行器闸: %d %s tasks=%d", code, b, len(mem.Tasks))
	}
	// 装执行器（合成令牌）后：无 handle 的账号（x 主页类）先拒
	mem.IngestTokens = append(mem.IngestTokens, store.IngestTok{ID: "tok1", WorkspaceID: "ws1", Label: "合成插件"})
	mem.Sessions["tokNH"] = store.Session{MemberID: "m9", TenantID: "t1", WorkspaceID: "ws1", AccountID: "acc-nohandle", Role: "owner"}
	if _, b := postJSON(a, map[string]string{"Cookie": "beacon_session=tokNH"}, "/api/app/onboarding/collect-self", `{"platform":"x"}`); !strings.Contains(b, "还没填主页 handle") {
		t.Fatalf("handle 闸: %s", b)
	}
	// 有 handle 的当前账号：x 走 collect_self_profile 入队
	if code, b := postJSON(a, h, "/api/app/onboarding/collect-self", `{"platform":"x"}`); code != 200 || !strings.Contains(b, `"kind":"collect_self_profile"`) {
		t.Fatalf("profile 入队: %d %s", code, b)
	}
	// backend 平台不需 handle → 入队
	code, b = postJSON(a, h, "/api/app/onboarding/collect-self", `{"platform":"douyin"}`)
	if code != 200 || !strings.Contains(b, `"ok":true`) || !strings.Contains(b, `"kind":"collect_self_backend"`) {
		t.Fatalf("入队: %d %s", code, b)
	}
	if len(mem.Tasks) != before+2 {
		t.Fatalf("任务数: %d", len(mem.Tasks))
	}
	// 防双跑：同活再派复用
	code, b = postJSON(a, h, "/api/app/onboarding/collect-self", `{"platform":"douyin"}`)
	if !strings.Contains(b, `"reused":true`) || len(mem.Tasks) != before+2 {
		t.Fatalf("防双跑: %d %s tasks=%d", code, b, len(mem.Tasks))
	}
	// 不支持的平台
	if _, b := postJSON(a, h, "/api/app/onboarding/collect-self", `{"platform":"myspace"}`); !strings.Contains(b, "没有服务端能派的自有回填路") {
		t.Fatalf("平台拒绝: %s", b)
	}
	// viewer 403
	mem.Sessions["tokV17"] = store.Session{MemberID: "mv", TenantID: "t1", WorkspaceID: "ws1", AccountID: "acc1", Role: "viewer"}
	if code, _ := postJSON(a, map[string]string{"Cookie": "beacon_session=tokV17"}, "/api/app/onboarding/collect-self", `{"platform":"douyin"}`); code != 403 {
		t.Fatalf("viewer: %d", code)
	}
}
