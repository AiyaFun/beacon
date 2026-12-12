package api

import (
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/store"
)

func TestCompetitorsOverviewSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	now := time.Now()
	twoDaysAgo := now.Add(-2 * 24 * time.Hour)
	twentyDaysAgo := now.Add(-20 * 24 * time.Hour)
	mem.AgentData = &store.AgentDataState{Watch: []store.AgentWatchRow{
		{WorkspaceID: "ws1", AgentCompetitorRow: store.AgentCompetitorRow{WatchID: "w1", CompetitorID: "c1", Platform: "douyin", Handle: "h1", Name: "竞对甲"}},
		{WorkspaceID: "ws1", AgentCompetitorRow: store.AgentCompetitorRow{WatchID: "w2", CompetitorID: "c2", Platform: "wechat", Handle: "h2", Name: "竞对乙"}},
	}}
	url := "https://example.com/p1"
	mem.BattlePosts = []store.BattlePostRow{
		{ID: "bp1", CompetitorID: "c1", Platform: "douyin", Title: "爆款", URL: &url, PublishedAt: &twoDaysAgo, Metrics: `{"views":999999,"likes":100,"comments":5}`},
		{ID: "bp2", CompetitorID: "c1", Platform: "douyin", Title: "无互动数据", PublishedAt: &twentyDaysAgo, Metrics: `{"views":500000}`},
		{ID: "bp3", CompetitorID: "c2", Platform: "wechat", Title: "乙文", PublishedAt: &twoDaysAgo, Metrics: `{"likes":3}`},
	}
	note := "本批降级"
	mem.CollectionRuns = []store.CollectionRunRow{
		{WorkspaceID: "ws1", Scope: "rival", Platform: "douyin", TargetName: "竞对甲", Channel: "server", RanAt: now, Items: 12, Created: 2, Updated: 10, Note: &note},
	}
	rec := do(a, "GET", "/api/app/competitors/overview", h, "")
	if rec.Code != 200 {
		t.Fatalf("competitors: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{"竞对甲", "竞对乙", "爆款", `"postsCount":2`, `"weekPosts":1`, `"heat":105`, "本批降级", `"collectableCount":1`} {
		if !strings.Contains(body, want) {
			t.Fatalf("competitors 缺 %s: %s", want, body)
		}
	}
	// 热度口径：只有播放没互动的排在有互动之后（heat=null 垫底，不当 0 混排）
	iHeat := strings.Index(body, `"heat":105`)
	iNull := strings.Index(body, `"heat":null`)
	if iHeat < 0 || iNull < 0 || iNull < iHeat {
		t.Fatalf("热度排序不对: %s", body)
	}
	// 平台筛选退回：筛 x（无账号）→ droppedFilter=x、名单仍全量
	rec = do(a, "GET", "/api/app/competitors/overview?platform=x", h, "")
	if !strings.Contains(rec.Body.String(), `"droppedFilter":"x"`) {
		t.Fatalf("droppedFilter 缺失: %s", rec.Body.String())
	}
	rec = do(a, "GET", "/app-spa/competitors", nil, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "competitors/overview") {
		t.Fatalf("spa competitors: %d", rec.Code)
	}
}
