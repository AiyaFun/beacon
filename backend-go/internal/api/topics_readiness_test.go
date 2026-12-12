package api

import (
	"strings"
	"testing"
)

// 合成验证（轮13 组2-④）：topics readiness 与向导同口径端点冒烟。
func TestTopicsReadinessSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	r := do(a, "GET", "/api/app/topics/readiness", h, "")
	body := r.Body.String()
	if r.Code != 200 || !strings.Contains(body, `"total":8`) {
		t.Fatalf("readiness: %d %s", r.Code, body[:min(400, len(body))])
	}
	if !strings.Contains(body, "素材唤醒") || !strings.Contains(body, `"cold":true`) {
		t.Fatalf("冷启动口径: %s", body[:min(500, len(body))])
	}
	r2 := do(a, "GET", "/api/app/topics/readiness", nil, "")
	if r2.Code != 401 {
		t.Fatalf("未登录应 401 得 %d", r2.Code)
	}
}
