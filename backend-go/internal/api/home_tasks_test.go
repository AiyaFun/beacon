package api

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

// 合成验证（轮15 组3）：待办加/勾两动作（TS 仅此两项）、越权与跨区。
func TestHomeTasksSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	r := do(a, "POST", "/api/app/home/tasks/add", h, `{"title":"  今天发小红书  "}`)
	if !strings.Contains(r.Body.String(), `"ok":true`) || len(mem.TasksSeed) != 1 || mem.TasksSeed[0].Row.Title != "今天发小红书" || mem.TasksSeed[0].Row.Source != "user" {
		t.Fatalf("add: %s %+v", r.Body.String(), mem.TasksSeed)
	}
	id := mem.TasksSeed[0].Row.ID
	r = do(a, "POST", "/api/app/home/tasks/add", h, `{"title":"   "}`)
	if r.Code != 400 {
		t.Fatalf("空标题应 400 得 %d", r.Code)
	}
	r = do(a, "POST", "/api/app/home/tasks/toggle", h, `{"id":"`+id+`","done":true}`)
	if !strings.Contains(r.Body.String(), `"ok":true`) || !mem.TasksSeed[0].Row.Done {
		t.Fatalf("toggle: %s", r.Body.String())
	}
	// 跨区勾不动
	mem.TasksSeed = append(mem.TasksSeed, struct {
		WorkspaceID string
		Row         store.TaskRow
	}{"ws2", store.TaskRow{ID: "other", Title: "别人的"}})
	r = do(a, "POST", "/api/app/home/tasks/toggle", h, `{"id":"other","done":true}`)
	if r.Code != 404 {
		t.Fatalf("跨区应 404 得 %d", r.Code)
	}
	// viewer 403
	mem.Sessions["tokV"] = store.Session{MemberID: "m9", TenantID: "t1", WorkspaceID: "ws1", AccountID: "acc1", Role: "viewer"}
	r = do(a, "POST", "/api/app/home/tasks/add", map[string]string{"Cookie": "beacon_session=tokV"}, `{"title":"越权"}`)
	if r.Code != 403 {
		t.Fatalf("viewer 应 403 得 %d", r.Code)
	}
	// overview 能读到
	r = do(a, "GET", "/api/app/home/overview", h, "")
	if !strings.Contains(r.Body.String(), "今天发小红书") {
		t.Fatalf("overview 应含待办: %s", r.Body.String()[:min(300, len(r.Body.String()))])
	}
}
