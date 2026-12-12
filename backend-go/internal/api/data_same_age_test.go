package api

import (
	"testing"
	"time"

	"iyunci.cn/beacon/internal/store"
)

func TestComputeSameAgeForRecord(t *testing.T) {
	base := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	prevPub := base
	curPub := base.Add(10 * 24 * time.Hour)
	now := curPub.Add(4 * 24 * time.Hour) // 本期已发布 4 天（第 1、3 天已满，第 7 天未满）

	prevTitle := "第1期：热点拆解"
	curTitle := "第2期：同龄对比"

	prev := store.PublishRec{
		ID:          "rec-prev",
		Platform:    "bilibili",
		Title:       &prevTitle,
		PublishedAt: &prevPub,
		Snapshots: []store.SnapshotRec{
			{TakenAt: prevPub.Add(20 * time.Hour), Metrics: `{"views":1000,"likes":50,"comments":10}`},
			{TakenAt: prevPub.Add(70 * time.Hour), Metrics: `{"views":4000,"likes":200,"comments":40}`},
			{TakenAt: prevPub.Add(160 * time.Hour), Metrics: `{"views":8000,"likes":300,"comments":60}`},
		},
	}
	cur := store.PublishRec{
		ID:          "rec-cur",
		Platform:    "bilibili",
		Title:       &curTitle,
		PublishedAt: &curPub,
		Snapshots: []store.SnapshotRec{
			{TakenAt: curPub.Add(22 * time.Hour), Metrics: `{"views":1500,"likes":90,"comments":15}`},
			{TakenAt: curPub.Add(68 * time.Hour), Metrics: `{"views":6000,"likes":300,"comments":60}`},
		},
	}

	cmp := computeSameAgeForRecord(cur, []store.PublishRec{prev, cur}, []int{1, 3, 7}, now)
	if cmp.Platform != "bilibili" {
		t.Fatalf("want bilibili, got %s", cmp.Platform)
	}
	if cmp.Previous == nil || cmp.Previous["id"] != "rec-prev" {
		t.Fatalf("want previous rec-prev, got %+v", cmp.Previous)
	}
	if len(cmp.Milestones) != 3 {
		t.Fatalf("want 3 milestones, got %d", len(cmp.Milestones))
	}

	// Day 1: 1500 / 1000 = 1.5
	m1 := cmp.Milestones[0]
	if m1.InProgress || m1.ViewsRatio == nil || *m1.ViewsRatio != 1.5 {
		t.Fatalf("day1 mismatch: %+v", m1)
	}
	// Day 3: 6000 / 4000 = 1.5
	m3 := cmp.Milestones[1]
	if m3.InProgress || m3.ViewsRatio == nil || *m3.ViewsRatio != 1.5 {
		t.Fatalf("day3 mismatch: %+v", m3)
	}
	// Day 7: inProgress=true, cur uses latest snapshot (6000), prev uses 160h snapshot (8000) => 0.75
	m7 := cmp.Milestones[2]
	if !m7.InProgress || m7.ViewsRatio == nil || *m7.ViewsRatio != 0.75 {
		t.Fatalf("day7 mismatch: %+v", m7)
	}
}

func TestParseAgeDaysParam(t *testing.T) {
	got := parseAgeDaysParam("7,1,3,3,0,999,bad")
	if len(got) != 3 || got[0] != 1 || got[1] != 3 || got[2] != 7 {
		t.Fatalf("unexpected ages: %v", got)
	}
	def := parseAgeDaysParam("")
	if len(def) != 3 || def[0] != 1 || def[1] != 3 || def[2] != 7 {
		t.Fatalf("unexpected default ages: %v", def)
	}
}
