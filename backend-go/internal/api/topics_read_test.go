package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/store"
)

func TestTopicsReadAndHotFitSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	now := time.Now()
	mem.TopicFulls = []store.TopicFull{
		{ID: "t1", AccountID: "acc1", Title: "热点甲怎么做", Angle: "本地化解读", Scores: `{"traffic":80,"personaFit":70}`, TotalScore: 86, SourceType: "hot", Queue: "today", State: "recommended", CreatedAt: now},
		{ID: "t2", AccountID: "acc1", Title: "常青乙", Angle: "教程", Scores: `{}`, TotalScore: 60, SourceType: "evergreen", Queue: "evergreen", State: "candidate", CreatedAt: now},
	}
	mem.Members = []store.MemberRecord{
		{ID: "m1", TenantID: "t1", Name: "甲", Role: "owner", Status: "active"},
		{ID: "m2", TenantID: "t1", Name: "乙", Role: "editor", Status: "active"},
	}
	mem.Votes = map[string]string{"t1|m1": "up", "t1|m2": "down"}
	rec := do(a, "GET", "/api/app/topics", h, "")
	if rec.Code != 200 {
		t.Fatalf("topics: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{"热点甲怎么做", `"recommended":1`, `"evergreenReserve":1`, `"up":1`, `"down":1`, `"mine":"up"`, "来自热点"} {
		if !strings.Contains(body, want) {
			t.Fatalf("topics 缺 %s: %s", want, body)
		}
	}
	// D1 分析：无真渠道走启发式，mocked 如实
	rec = do(a, "POST", "/api/app/hotlists/analyze", h, `{"hotTitle":"合成热点"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"mocked":true`) {
		t.Fatalf("analyze: %d %s", rec.Code, rec.Body.String())
	}
	var av struct {
		AdoptToken string `json:"adoptToken"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &av)
	if av.AdoptToken == "" {
		t.Fatal("应发采纳凭证")
	}
	// 篡改凭证必须拒绝
	rec = do(a, "POST", "/api/app/hotlists/adopt", h, `{"token":"`+av.AdoptToken+`x","angleIndex":0}`)
	if strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatal("篡改凭证不得采纳")
	}
	// 正常采纳 + 去重
	rec = do(a, "POST", "/api/app/hotlists/adopt", h, `{"token":"`+av.AdoptToken+`","angleIndex":0}`)
	if !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("adopt: %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/hotlists/adopt", h, `{"token":"`+av.AdoptToken+`","angleIndex":0}`)
	if !strings.Contains(rec.Body.String(), `"duplicate":true`) {
		t.Fatalf("重复采纳应去重: %s", rec.Body.String())
	}
	if len(mem.TopicFulls) != 3 {
		t.Fatalf("采纳应落一条: %d", len(mem.TopicFulls))
	}
	// 重新采集：闸未开 501 如实
	rec = do(a, "POST", "/api/app/hotlists/ingest", h, `{}`)
	if rec.Code != 501 {
		t.Fatalf("ingest 闸: %d %s", rec.Code, rec.Body.String())
	}
	// SPA 壳
	rec = do(a, "GET", "/app-spa/topics", nil, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "热点结合分析（D1）") {
		t.Fatalf("spa topics: %d", rec.Code)
	}
}

var _ = context.Background
