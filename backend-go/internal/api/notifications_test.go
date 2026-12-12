package api

import (
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/store"
)

func TestNotificationsDomain(t *testing.T) {
	a, mem := testApp(t)
	mem.Sessions = map[string]store.Session{"tok1": {MemberID: "m1", TenantID: "t1", WorkspaceID: "ws1", AccountID: "acc1", Role: "owner"}}
	mem.Notifications = []store.Notification{{ID: "n1", Kind: "system", Title: "你好", Body: "正文", Read: false, CreatedAt: time.Now()}}
	h := map[string]string{"Cookie": "beacon_session=tok1"}
	rec := do(a, "GET", "/api/app/notifications", h, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"count":1`) {
		t.Fatalf("list %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/notifications/read", h, `{"id":"n1"}`)
	if rec.Code != 200 {
		t.Fatalf("read %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "GET", "/api/app/notifications", h, "")
	if !strings.Contains(rec.Body.String(), `"count":0`) {
		t.Fatalf("已读后 count 应0 %s", rec.Body.String())
	}
	// 未登录 401
	rec = do(a, "GET", "/api/app/notifications", nil, "")
	if rec.Code != 401 {
		t.Fatalf("未登录应401 得%d", rec.Code)
	}
	// 全部已读
	mem.Notifications[0].Read = false
	rec = do(a, "POST", "/api/app/notifications/read", h, `{}`)
	if rec.Code != 200 || !mem.Notifications[0].Read {
		t.Fatalf("全部已读 %d", rec.Code)
	}
}
