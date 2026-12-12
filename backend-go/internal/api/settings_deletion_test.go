package api

import (
	"strings"
	"testing"
)

// 注销执行合成验证（轮6）：只在内存合成租户上开闸演练，绝不碰真实账号。
func TestDeletionExecuteSyntheticOnly(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	// 闸关：501 且数据不动
	rec := do(a, "POST", "/api/app/settings/account/delete", h, `{"confirm":"DELETE"}`)
	if rec.Code != 501 {
		t.Fatalf("闸关应 501: %d %s", rec.Code, rec.Body.String())
	}
	if _, alive := mem.Sessions["tok1"]; !alive {
		t.Fatal("闸关时不得删任何数据")
	}
	// 合成开闸：先错 confirm，再正 confirm（仅内存合成租户）
	t.Setenv("BEACON_GO_DELETION_ENABLED", "1")
	rec = do(a, "POST", "/api/app/settings/account/delete", h, `{"confirm":"delete"}`)
	if strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatal("confirm 不精确必须拒绝")
	}
	rec = do(a, "POST", "/api/app/settings/account/delete", h, `{"confirm":"DELETE"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"counts"`) {
		t.Fatalf("合成注销: %d %s", rec.Code, rec.Body.String())
	}
	if _, alive := mem.Sessions["tok1"]; alive {
		t.Fatal("合成租户会话应被级联清理")
	}
}
