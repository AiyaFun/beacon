package api

import (
	"strings"

	"iyunci.cn/beacon/internal/store"
	"testing"
)

// 合成验证（轮12 组2）：竞对加/删订阅 + 批量采集闸 + 公众号导入归属闸。
func TestCompetitorsWriteSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "editor")

	// 越权：viewer 加竞对 403（独立 token，别覆盖 editor 的 tok1）
	mem.Sessions["tokV"] = store.Session{MemberID: "m9", TenantID: "t1", WorkspaceID: "ws1", AccountID: "acc1", Role: "viewer", MemberName: "旁观"}
	vh := map[string]string{"Cookie": "beacon_session=tokV"}
	vr := do(a, "POST", "/api/app/competitors/add", vh, `{"platform":"douyin","handle":"nobody"}`)
	if vr.Code != 403 {
		t.Fatalf("viewer 应 403: %d %s", vr.Code, vr.Body.String())
	}
	// 链接形 handle 自动解析 + 订阅
	r := do(a, "POST", "/api/app/competitors/add", h, `{"handle":"https://www.douyin.com/user/MS4wLjABAAAAabcDEF","name":"对手甲"}`)
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"ok":true`) {
		t.Fatalf("add by url: %d %s", r.Code, r.Body.String())
	}
	// 脏 handle 拒
	r2 := do(a, "POST", "/api/app/competitors/add", h, `{"platform":"douyin","handle":"https://unknown.example.com/u/1"}`)
	if strings.Contains(r2.Body.String(), `"ok":true`) {
		t.Fatalf("脏 handle 应拒: %s", r2.Body.String())
	}
	// overview 能看到新订阅，取 watchId/competitorId
	ov := do(a, "GET", "/api/app/competitors/overview", h, "")
	body := ov.Body.String()
	pick := func(key string) string {
		i := strings.Index(body, `"`+key+`":"`)
		if i < 0 {
			return ""
		}
		rest := body[i+len(key)+4:]
		return rest[:strings.Index(rest, `"`)]
	}
	watchID, compID := pick("watchId"), pick("competitorId")
	if watchID == "" || compID == "" {
		t.Fatalf("overview 缺 watchId/competitorId: %s", body[:min(500, len(body))])
	}
	// 公众号导入：对抖音竞对导入 → 平台拒
	r3 := do(a, "POST", "/api/app/competitors/import-wechat", h, `{"competitorId":"`+compID+`","posts":[{"platformItemId":"p1","title":"文"}]}`)
	if !strings.Contains(r3.Body.String(), "公众号") {
		t.Fatalf("导入平台闸: %s", r3.Body.String())
	}
	// 超 50 批拒
	var sb strings.Builder
	sb.WriteString(`{"competitorId":"` + compID + `","posts":[`)
	for i := 0; i < 51; i++ {
		if i > 0 {
			sb.WriteString(",")
		}
		sb.WriteString(`{"platformItemId":"p` + itoa(i) + `"}`)
	}
	sb.WriteString(`]}`)
	r4 := do(a, "POST", "/api/app/competitors/import-wechat", h, sb.String())
	if !strings.Contains(r4.Body.String(), "50") {
		t.Fatalf("超批拒: %s", r4.Body.String())
	}
	// 批量采集闸（现已支持服务端直接采集）
	r5 := do(a, "POST", "/api/app/competitors/crawl", h, `{}`)
	if !strings.Contains(r5.Body.String(), `"ok":true`) {
		t.Fatalf("采集闸: %s", r5.Body.String())
	}
	// 取消订阅 → ok；重复删 → 拒（跨区同理：已不存在于本区）
	r6 := do(a, "POST", "/api/app/competitors/remove", h, `{"watchItemId":"`+watchID+`"}`)
	if !strings.Contains(r6.Body.String(), `"ok":true`) {
		t.Fatalf("remove: %s", r6.Body.String())
	}
	r7 := do(a, "POST", "/api/app/competitors/remove", h, `{"watchItemId":"`+watchID+`"}`)
	if strings.Contains(r7.Body.String(), `"ok":true`) {
		t.Fatalf("重复删应拒: %s", r7.Body.String())
	}
}
