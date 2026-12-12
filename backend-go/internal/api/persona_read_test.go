package api

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

func TestPersonaOverviewSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	acc := "acc1"
	mem.Memories = []store.MemoryEntryRec{
		{ID: "me1", WorkspaceID: "ws1", AccountID: &acc, Type: "preference", Content: "标题别用感叹号", Confidence: 0.9, HitCount: 4, Active: true},
		{ID: "me2", WorkspaceID: "ws1", AccountID: nil, Type: "fact", Content: "行业常识一条", Confidence: 0.5, HitCount: 1, Active: true},
		{ID: "me3", WorkspaceID: "ws1", AccountID: &acc, Type: "persona", Content: "停用的旧记忆", Confidence: 0.99, HitCount: 9, Active: false},
	}
	mem.PersonaVersionsSeed = []struct {
		AccountID string
		Row       store.PersonaVersionRow
	}{
		{AccountID: "acc1", Row: store.PersonaVersionRow{ID: "pv1", Version: 2, Snapshot: `{"identity":"卖茶的人"}`}},
		{AccountID: "acc1", Row: store.PersonaVersionRow{ID: "pv2", Version: 1, Snapshot: `{}`}},
	}
	rec := do(a, "GET", "/api/app/persona/overview", h, "")
	if rec.Code != 200 {
		t.Fatalf("persona: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	// 无人设卡种子 → 空卡合并口径：blank=true、completeness=0、数组齐全不为 null
	for _, want := range []string{`"blank":true`, `"completeness":0`, `"canDo":[]`, "标题别用感叹号", `"shared":true`, `"version":2`, "卖茶的人", "偏好记忆"} {
		if !strings.Contains(body, want) {
			t.Fatalf("persona 缺 %s: %s", want, body)
		}
	}
	// 排序：active 优先（me3 置信最高但停用，应排在 active 之后）
	iActive := strings.Index(body, "标题别用感叹号")
	iInactive := strings.Index(body, "停用的旧记忆")
	if iActive < 0 || iInactive < 0 || iInactive < iActive {
		t.Fatalf("记忆排序不对: %s", body)
	}
	rec = do(a, "GET", "/app-spa/persona", nil, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "persona/overview") {
		t.Fatalf("spa persona: %d", rec.Code)
	}
	// 人设卡解析单元：坏 JSON 回退空卡、部分字段合并
	if c := parsePersonaCard(`{"identity":"我"}`); c.Identity != "我" || c.CanDo == nil {
		t.Fatalf("部分卡解析: %+v", c)
	}
	if c := parsePersonaCard(`not-json`); c.Identity != "" || c.Platforms == nil {
		t.Fatalf("坏卡回退: %+v", c)
	}
	if got := personaCompleteness(parsePersonaCard(`{"identity":"我","audience":"他","canDo":["x"]}`)); got != 38 {
		t.Fatalf("完善度口径: got %d want 38", got)
	}
}
