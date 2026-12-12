package api

import (
	"strings"
	"testing"
)

// 合成验证（轮14-④）：受众画像空态与 top 桶口径。
func TestAudienceSynthetic(t *testing.T) {
	// topBuckets：过滤 0、降序、前 3
	top := topBuckets(`{"男":0.6,"女":0.4,"未知":0}`, 3)
	if len(top) != 2 || top[0]["name"] != "男" {
		t.Fatalf("top 口径: %v", top)
	}
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	// 无画像 → audience=null
	r := do(a, "GET", "/api/app/data/audience?platform=douyin", h, "")
	if !strings.Contains(r.Body.String(), `"audience":null`) {
		t.Fatalf("空态: %s", r.Body.String())
	}
	// 有画像 → 四桶 + top
	mem.AudienceSeed = map[string][4]string{"acc1|douyin": {`{"女":0.7,"男":0.3}`, `{"25-34":0.5}`, `{"广东":0.2}`, `{"美食":0.4}`}}
	r2 := do(a, "GET", "/api/app/data/audience?platform=douyin", h, "")
	body := r2.Body.String()
	if !strings.Contains(body, `"gender"`) || !strings.Contains(body, "美食") {
		t.Fatalf("画像口径: %s", body[:min(400, len(body))])
	}
}
