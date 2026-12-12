package api

import (
	"encoding/json"
	"strings"
	"testing"
)

// 合成验证（轮14-⑥）：data 写面四端点（既有端点挂 SPA 前逐一验，不导真实外部数据）。
func TestDataWriteSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	// AIGC 未确认拒
	r := do(a, "POST", "/api/app/data/backfill", h, `{"platform":"douyin","views":100}`)
	if !strings.Contains(r.Body.String(), "AI 使用声明") {
		t.Fatalf("AIGC 闸: %s", r.Body.String())
	}
	// 回填一条合成记录
	r = do(a, "POST", "/api/app/data/backfill", h, `{"platform":"douyin","views":1200,"likes":30,"aigcConfirmed":true}`)
	if !strings.Contains(r.Body.String(), `"ok":true`) {
		t.Fatalf("回填: %s", r.Body.String())
	}
	// 从 overview 拿到记录 id
	ov := do(a, "GET", "/api/app/data/overview?range=all", h, "")
	var parsed struct {
		Records []struct {
			ID string `json:"id"`
		} `json:"records"`
	}
	_ = json.Unmarshal(ov.Body.Bytes(), &parsed)
	if len(parsed.Records) == 0 {
		t.Fatalf("overview 无记录: %s", ov.Body.String()[:min(300, len(ov.Body.String()))])
	}
	pid := parsed.Records[0].ID
	// 改指标
	r = do(a, "POST", "/api/app/data/update-metrics", h, `{"publishId":"`+pid+`","views":1500}`)
	if !strings.Contains(r.Body.String(), `"ok":true`) {
		t.Fatalf("改指标: %s", r.Body.String())
	}
	// 绑链接到不存在的记录 → 拒
	r = do(a, "POST", "/api/app/data/attach-url", h, `{"publishId":"nope-id","url":"https://www.douyin.com/video/123"}`)
	if strings.Contains(r.Body.String(), `"ok":true`) {
		t.Fatalf("绑不存在记录应拒: %s", r.Body.String())
	}
	// CSV 导入合成行
	r = do(a, "POST", "/api/app/data/import", h, `{"csv":"platform,title,views\ndouyin,合成导入作品,42"}`)
	if !strings.Contains(r.Body.String(), `"imported":1`) {
		t.Fatalf("导入: %s", r.Body.String())
	}
	// 空 CSV 拒
	r = do(a, "POST", "/api/app/data/import", h, `{"csv":""}`)
	if strings.Contains(r.Body.String(), `"imported":1`) {
		t.Fatalf("空导入应拒: %s", r.Body.String())
	}
}
