package api

import (
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/store"
)

func TestOpsHealthBoardSynthetic(t *testing.T) {
	// 竞对板纯函数：无 env、无 RSSHub → douyin=plugin、shipinhao=none
	t.Setenv("BEACON_TIKHUB_KEY", "")
	t.Setenv("BEACON_YOUTUBE_API_KEY", "")
	t.Setenv("BEACON_BLIPBIRD_KEY", "")
	t.Setenv("BEACON_TWITTERAPI_KEY", "")
	t.Setenv("BEACON_NEWRANK_KEY", "")
	board := competitorSourceBoard("")
	byP := map[string]map[string]any{}
	for _, r := range board {
		byP[r["platform"].(string)] = r
	}
	if len(board) != 13 || byP["douyin"]["status"] != "plugin" || byP["shipinhao"]["status"] != "none" || byP["douyin"]["adapter"] != "mock-competitor" {
		t.Fatalf("board: %+v", board)
	}
	// 有 RSSHub → bilibili rsshub/server
	board2 := competitorSourceBoard("http://rsshub:1200")
	byP2 := map[string]map[string]any{}
	for _, r := range board2 {
		byP2[r["platform"].(string)] = r
	}
	if byP2["bilibili"]["adapter"] != "rsshub" || byP2["bilibili"]["status"] != "server" || byP2["wechat"]["status"] != "none" {
		t.Fatalf("board2: %+v", board2)
	}
	// 爬虫聚合：GPTBot 两天 5 次、ClaudeBot 一天 2 次
	sum := crawlerSummaryFromRows([]store.CrawlerHitRow{
		{Agent: "GPTBot", Purpose: "training", Day: "2026-10-17", Count: 3, LastAt: time.Now()},
		{Agent: "GPTBot", Purpose: "training", Day: "2026-10-18", Count: 2, LastAt: time.Now()},
		{Agent: "ClaudeBot", Purpose: "training", Day: "2026-10-18", Count: 2, LastAt: time.Now()},
	})
	if sum["totalHits"] != 7 {
		t.Fatalf("total: %v", sum)
	}
	rows := sum["rows"].([]map[string]any)
	if rows[0]["agent"] != "GPTBot" || rows[0]["hits"] != 5 || rows[0]["days"] != 2 {
		t.Fatalf("rows: %+v", rows)
	}
	never := strings.Join(sum["neverSeen"].([]string), ",")
	if !strings.Contains(never, "OAI-SearchBot") || strings.Contains(never, "GPTBot") || strings.Contains(never, "Google-Extended") {
		t.Fatalf("never: %s", never)
	}
	// 闸门端点：非超管 404；超管不存在渠道→渠道不存在；存在→闸门且不真连
	a, mem := testApp(t)
	_ = mem
	res := do(a, "POST", "/api/app/ops/provider/platform-test", nil, `{"id":"x"}`)
	if res.Code != 404 {
		t.Fatalf("codes: %d", res.Code)
	}
	mem.OpsMembers = []store.OpsMemberRow{{ID: "m1", Name: "超管", TenantID: "t1", Status: "active", PlatformAdmin: true}}
	res2 := do(a, "POST", "/api/app/ops/provider/platform-test", webSession(mem, "owner"), `{"id":"nope"}`)
	if !strings.Contains(res2.Body.String(), "渠道不存在") {
		t.Fatalf("body: %s", res2.Body.String())
	}
	mem.OpsProvidersSeed = []store.OpsProviderRow{{ID: "pv1", Label: "合成渠道", Vendor: "fake", BaseURL: "http://127.0.0.1:9", Model: "m", HasKey: true, Enabled: true}}
	res3 := do(a, "POST", "/api/app/ops/provider/platform-test", webSession(mem, "owner"), `{"id":"pv1"}`)
	if !strings.Contains(res3.Body.String(), "只写端点闸门不真测") || strings.Contains(res3.Body.String(), "127.0.0.1") {
		t.Fatalf("gate: %s", res3.Body.String())
	}
	if b := do(a, "POST", "/api/app/ops/parser/propose-diagnose", webSession(mem, "owner"), `{"incidentId":"nope"}`); !strings.Contains(b.Body.String(), "采集异常记录不存在") {
		t.Fatalf("propose: %s", b.Body.String())
	}
}
