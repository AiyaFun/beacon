package api

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/config"
	"iyunci.cn/beacon/internal/store"
	"log/slog"
)

func TestAccountExportGates(t *testing.T) {
	app := New(config.Config{}, store.NewMemory(), slog.Default())
	// 未登录 401
	rec := httptest.NewRecorder()
	app.accountExport(rec, httptest.NewRequest("GET", "/api/account/export", nil), nil)
	if rec.Code != 401 {
		t.Fatalf("未登录应 401 得 %d", rec.Code)
	}
	if !canRole("owner", "data.export") || !canRole("admin", "data.export") || canRole("editor", "data.export") {
		t.Fatal("data.export 权限口径错")
	}
	// 限流纯函数：同租户 10 次后拒绝
	for i := 0; i < 10; i++ {
		if !exportAllow("t-x", time.Now()) {
			t.Fatal("前 10 次应放行")
		}
	}
	if exportAllow("t-x", time.Now()) {
		t.Fatal("第 11 次应限流")
	}
	// 导出包骨架（内存）：meta/counts 在位且不含凭证键
	es := app.Store.(store.ExportStore)
	bundle, err := es.BuildAccountExport(context.Background(), "t1", "m1")
	if err != nil {
		t.Fatal(err)
	}
	flat := ""
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, vv := range x {
				flat += k + " "
				walk(vv)
			}
		case []map[string]any:
			for _, vv := range x {
				walk(vv)
			}
		}
	}
	walk(bundle)
	for _, bad := range []string{"apiKeyEnc", "secretsEnc", "passwordHash", "embedding"} {
		if strings.Contains(flat, bad) {
			t.Fatalf("导出包出现凭证键 %s", bad)
		}
	}
	if bundle["meta"] == nil || bundle["counts"] == nil {
		t.Fatal("导出包缺 meta/counts")
	}
}
