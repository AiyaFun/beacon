package store

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"time"
)

var memSeq int64

func nextID(prefix string) string { return fmt.Sprintf("%s%d", prefix, atomic.AddInt64(&memSeq, 1)) }

// Memory 的 ingest 写域：订阅闸与 TS 一致（未建档/未订阅且 autoSubscribe!=true 一律拒）。
func (m *Memory) IngestCompetitor(_ context.Context, ws string, p IngestPayload) (*IngestResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.competitorsByKey == nil {
		m.competitorsByKey = map[string]*memCompetitor{}
	}
	key := p.Platform + "/" + p.Handle
	auto := p.AutoSubscribe != nil && *p.AutoSubscribe // 内存版不查工作区 automationConfig，见文档未迁项
	c, exists := m.competitorsByKey[key]
	if !exists {
		if !auto {
			return &IngestResult{OK: false, Error: "该竞对不在库中——请先在竞对监控页添加，或开启插件的自动建档", Code: "not_found"}, nil
		}
		c = &memCompetitor{ID: nextID("comp"), Platform: p.Platform, Handle: p.Handle, Posts: map[string]IngestPost{}}
		if p.Profile != nil && p.Profile.Name != nil {
			c.Name = *p.Profile.Name
		} else {
			c.Name = p.Handle
		}
		m.competitorsByKey[key] = c
	}
	if m.watch == nil {
		m.watch = map[string]bool{}
	}
	wkey := ws + "/" + c.ID
	newly := false
	if !m.watch[wkey] {
		if !auto {
			return &IngestResult{OK: false, Error: "本工作区未订阅该竞对——请先在竞对监控页订阅，或开启插件的自动订阅", Code: "not_subscribed"}, nil
		}
		m.watch[wkey] = true
		newly = true
	}
	profileUpdated := p.Profile != nil && (p.Profile.Name != nil || p.Profile.Followers != nil || p.Profile.Avatar != nil || p.Profile.Bio != nil)
	if p.Profile != nil && p.Profile.Name != nil {
		c.Name = *p.Profile.Name
	}
	posts := 0
	withMetrics := 0
	for _, post := range p.Posts {
		if prev, ok := c.Posts[post.PlatformItemID]; ok && post.Metrics != nil {
			merged := map[string]int64{}
			for k, v := range prev.Metrics {
				merged[k] = v
			}
			for k, v := range post.Metrics {
				merged[k] = v
			}
			post.Metrics = merged
		}
		c.Posts[post.PlatformItemID] = post
		posts++
		if len(post.Metrics) > 0 {
			withMetrics++
		}
	}
	r := &IngestResult{OK: true, Competitor: c.ID, Posts: posts, WithMetrics: withMetrics, ProfileUpdated: profileUpdated}
	if newly {
		b := true
		r.NewlySubscribed = &b
	}
	return r, nil
}
func (m *Memory) CompleteBrowserTask(_ context.Context, ws, taskID, claimer string, o CompleteOutcome) (*CompleteResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.Tasks[taskID]
	if !ok {
		return &CompleteResult{OK: false, Error: "任务不存在"}, nil
	}
	if t.Status != "claimed" {
		return &CompleteResult{OK: false, Error: fmt.Sprintf("任务当前状态是 %s，不能交付（结果未入库）", t.Status)}, nil
	}
	// claimedBy 在 memory 版任务里借用 Origin 之外的字段：用 ClaimedBy
	if t.ClaimedBy != "" && claimer != "" && t.ClaimedBy != claimer {
		return &CompleteResult{OK: false, Error: "这条活已被另一台执行器重新领走，这份迟到的结果不收（未入库）"}, nil
	}
	if o.OK {
		t.Status = "done"
		if o.Result != nil {
			s := *o.Result
			if len(s) > 500 {
				s = s[:500]
			}
			t.Result = &s
		}
		t.Error = nil
	} else {
		errText := "未说明原因"
		if o.Error != nil {
			errText = *o.Error
		}
		unknown := strings.Contains(errText, "不认识")
		retriable := map[string]bool{"collect_competitor": true, "collect_self_profile": true, "open_and_read": true, "collect_self_backend": true, "collect_competitor_recipe": true, "collect_self_recipe": true}[t.Kind]
		if !unknown && retriable && t.Attempts < 3 {
			t.Status = "pending"
		} else {
			t.Status = "failed"
		}
		t.Error = &errText
	}
	t.UpdatedAt = time.Now()
	m.Tasks[taskID] = t
	return &CompleteResult{OK: true, Status: t.Status}, nil
}
func (m *Memory) GetBrowserTaskRaw(_ context.Context, ws, taskID string) (*BrowserTask, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t, ok := m.Tasks[taskID]; ok {
		c := t
		return &c, nil
	}
	return nil, nil
}
func (m *Memory) CreateAccount(_ context.Context, ws, name, platform string, handle *string) (*Account, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.Accounts[ws]) >= 30 {
		return nil, false, fmt.Errorf("账号数量已达上限")
	}
	for _, a := range m.Accounts[ws] {
		if a.Platform == platform && handle != nil && a.Handle == *handle {
			c := a
			return &c, false, nil
		}
	}
	a := Account{ID: nextID("acc"), Name: name, Platform: platform, Status: "active"}
	if handle != nil {
		a.Handle = *handle
	}
	m.Accounts[ws] = append(m.Accounts[ws], a)
	return &a, true, nil
}

type memCompetitor struct {
	ID, Platform, Handle, Name string
	Posts                      map[string]IngestPost
}
