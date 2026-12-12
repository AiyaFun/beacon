package api

import (
	"context"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
	"iyunci.cn/beacon/internal/studio"
)

type fakeFreeEngine struct{}

func (fakeFreeEngine) Generate(_ context.Context, _ string, _ studio.CoverSpec) ([]byte, string, error) {
	return []byte{0x89, 'P', 'N', 'G'}, "fake-model", nil
}

// 合成验证（轮15 组2）：library 写面五动作 + 提问挖掘判定 + 自由出图闸门/假引擎。
func TestLibraryImagesWriteSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	// 手动加条
	r := do(a, "POST", "/api/app/library/add", h, `{"title":"一篇好文","note":"值得学","url":"https://example.com/a","author":"张三"}`)
	if !strings.Contains(r.Body.String(), `"ok":true`) {
		t.Fatalf("add: %s", r.Body.String())
	}
	if len(mem.Inspirations) != 1 || mem.Inspirations[0].Source != "manual" {
		t.Fatalf("add 落库: %+v", mem.Inspirations)
	}
	id := mem.Inspirations[0].ID
	// 空标题拒
	r = do(a, "POST", "/api/app/library/add", h, `{"title":""}`)
	if r.Code != 400 {
		t.Fatalf("空标题应 400 得 %d", r.Code)
	}
	// 挖提问：问句进、陈述/夸奖不进
	raw := "这个多少钱啊\n感谢更新，这期质量真高\n这个工具怎么收费吗\n教程收藏了慢慢学\n求一个省电教程"
	r = do(a, "POST", "/api/app/library/mine-questions", h, `{"raw":"`+strings.ReplaceAll(raw, "\n", "\\n")+`","scope":"own"}`)
	if !strings.Contains(r.Body.String(), `"found":3`) {
		t.Fatalf("挖提问 found 应 3（多少钱/怎么收费/求教程）: %s", r.Body.String())
	}
	// 全陈述 → 400 如实
	r = do(a, "POST", "/api/app/library/mine-questions", h, `{"raw":"今天天气不错，更新很及时，质量真高，收藏了慢慢看"}`)
	if r.Code != 400 {
		t.Fatalf("无提问应 400 得 %d", r.Code)
	}
	// 归档/恢复/删除
	r = do(a, "POST", "/api/app/library/archive", h, `{"id":"`+id+`"}`)
	if !strings.Contains(r.Body.String(), `"ok":true`) || mem.Inspirations[0].State != "archived" {
		t.Fatalf("archive: %s state=%s", r.Body.String(), mem.Inspirations[0].State)
	}
	r = do(a, "POST", "/api/app/library/restore", h, `{"id":"`+id+`"}`)
	if mem.Inspirations[0].State != "open" {
		t.Fatalf("restore state=%s", mem.Inspirations[0].State)
	}
	// 越权：别的工作区 id 删不动（造一条 ws2）
	mem.Inspirations = append(mem.Inspirations, store.Inspiration{ID: "other1", WorkspaceID: "ws2", Title: "别人的", Source: "manual", State: "open"})
	r = do(a, "POST", "/api/app/library/delete", h, `{"id":"other1"}`)
	if r.Code != 404 {
		t.Fatalf("跨区删除应 404 得 %d", r.Code)
	}
	r = do(a, "POST", "/api/app/library/delete", h, `{"id":"`+id+`"}`)
	if !strings.Contains(r.Body.String(), `"ok":true`) {
		t.Fatalf("delete: %s", r.Body.String())
	}
	// viewer 无 topic.manage → 403
	mem.Sessions["tokV"] = store.Session{MemberID: "m9", TenantID: "t1", WorkspaceID: "ws1", AccountID: "acc1", Role: "viewer"}
	r = do(a, "POST", "/api/app/library/add", map[string]string{"Cookie": "beacon_session=tokV"}, `{"title":"越权"}`)
	if r.Code != 403 {
		t.Fatalf("viewer 应 403 得 %d %s", r.Code, r.Body.String())
	}
	// 自由出图：无渠道 501
	r = do(a, "POST", "/api/app/images/generate", h, `{"scenes":["一只猫在窗台晒太阳"]}`)
	if r.Code != 501 {
		t.Fatalf("无渠道应 501 得 %d %s", r.Code, r.Body.String())
	}
	// 空场景 400
	r = do(a, "POST", "/api/app/images/generate", h, `{"scenes":["  "]}`)
	if r.Code != 400 {
		t.Fatalf("空场景应 400 得 %d", r.Code)
	}
	// 假引擎：生成+落库 illustration
	coverEngineOverride = fakeFreeEngine{}
	defer func() { coverEngineOverride = nil }()
	r = do(a, "POST", "/api/app/images/generate", h, `{"scenes":["一只猫在窗台晒太阳","厨房里的早餐"]}`)
	if !strings.Contains(r.Body.String(), `"ok":true`) || !strings.Contains(r.Body.String(), "aigcEmbedded\":false") {
		t.Fatalf("假引擎出图: %s", r.Body.String()[:min(400, len(r.Body.String()))])
	}
	n := 0
	for _, m := range mem.MediaAssets {
		if m.Kind == "illustration" {
			n++
			if !strings.Contains(m.Meta, "窗台") && !strings.Contains(m.Meta, "早餐") {
				t.Fatalf("meta 应带 scene: %s", m.Meta)
			}
		}
	}
	if n != 2 {
		t.Fatalf("应落库 2 张得 %d", n)
	}
}
