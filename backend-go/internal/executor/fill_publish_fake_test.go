package executor

import (
	"strings"
	"testing"
)

// fakeDOM 是 fake 页面夹具：present 表示该选择器命中的元素存在，
// fill 按候选顺序试填、命中即记录 selector->value；不引入真实浏览器、不联网。
type fakeDOM struct {
	present  map[string]bool
	filled   map[string]string
	attempts []string
}

func newFakeDOM(selectors ...string) *fakeDOM {
	d := &fakeDOM{present: map[string]bool{}, filled: map[string]string{}}
	for _, s := range selectors {
		d.present[s] = true
	}
	return d
}

func (d *fakeDOM) fill(selectors []string, value string) bool {
	if value == "" {
		return false
	}
	for _, sel := range selectors {
		d.attempts = append(d.attempts, sel)
		if d.present[sel] {
			d.filled[sel] = value
			return true
		}
	}
	return false
}

// orderedPlatforms 与 selectors.go / TS lib/publish/selectors.ts 同步表的 8 平台（固定顺序便于计数）。
var orderedPlatforms = []string{"douyin", "xiaohongshu", "bilibili", "shipinhao", "zhihu", "toutiao", "baijiahao", "kuaishou"}

func TestFillPublishPerPlatformFakeDOM(t *testing.T) {
	if len(PublishSelectors) != len(orderedPlatforms) {
		t.Fatalf("选择器表平台数=%d want %d", len(PublishSelectors), len(orderedPlatforms))
	}
	for _, platform := range orderedPlatforms {
		t.Run(platform, func(t *testing.T) {
			sel, ok := SelectorsFor(platform)
			if !ok || sel.URL == "" || len(sel.Title) == 0 || len(sel.Body) == 0 {
				t.Fatalf("平台 %s 选择器不完整: %+v", platform, sel)
			}
			dom := newFakeDOM(sel.Title[0], sel.Body[0])
			task := PublishTask{ID: "t-" + platform, Platform: platform, Title: "标题-" + platform, Content: "正文-" + platform, Topics: []string{"#话题"}}
			got := fillPublishWith(dom.fill, sel, task)
			if !got.TitleOK || !got.BodyOK || got.Reason != "" {
				t.Fatalf("应填全: %+v", got)
			}
			if dom.filled[sel.Title[0]] != task.Title {
				t.Fatalf("标题填错: %v", dom.filled)
			}
			if want := "正文-" + platform + "\n#话题"; dom.filled[sel.Body[0]] != want {
				t.Fatalf("正文填错: got %q want %q", dom.filled[sel.Body[0]], want)
			}
		})
	}
}

func TestFillPublishSelectorFallbackPerPlatform(t *testing.T) {
	for _, platform := range orderedPlatforms {
		t.Run(platform, func(t *testing.T) {
			sel, _ := SelectorsFor(platform)
			lastTitle := sel.Title[len(sel.Title)-1]
			lastBody := sel.Body[len(sel.Body)-1]
			dom := newFakeDOM(lastTitle, lastBody)
			got := fillPublishWith(dom.fill, sel, PublishTask{Platform: platform, Title: "T", Content: "B"})
			if !got.TitleOK || !got.BodyOK {
				t.Fatalf("末位候选应回退命中: %+v", got)
			}
			if dom.filled[lastTitle] != "T" || dom.filled[lastBody] != "B" {
				t.Fatalf("回退填值错: %v", dom.filled)
			}
			// 必须按候选顺序逐个试过，不能跳过前面的候选。
			if len(dom.attempts) < 2 || dom.attempts[0] != sel.Title[0] {
				t.Fatalf("未按顺序尝试候选: %v", dom.attempts)
			}
		})
	}
}

func TestFillPublishMissingElementsPerPlatform(t *testing.T) {
	for _, platform := range orderedPlatforms {
		t.Run(platform+"/empty", func(t *testing.T) {
			sel, _ := SelectorsFor(platform)
			dom := newFakeDOM()
			got := fillPublishWith(dom.fill, sel, PublishTask{Platform: platform, Title: "T", Content: "B"})
			if got.TitleOK || got.BodyOK || !strings.Contains(got.Reason, "选择器未命中") {
				t.Fatalf("元素全缺应如实失败: %+v", got)
			}
			if len(dom.filled) != 0 {
				t.Fatalf("没命中不应记录填值: %v", dom.filled)
			}
		})
		t.Run(platform+"/title-only", func(t *testing.T) {
			sel, _ := SelectorsFor(platform)
			dom := newFakeDOM(sel.Title[0])
			got := fillPublishWith(dom.fill, sel, PublishTask{Platform: platform, Title: "T", Content: "B"})
			if !got.TitleOK || got.BodyOK || !strings.Contains(got.Reason, "选择器未命中") {
				t.Fatalf("只有标题应 TitleOK 且整体失败: %+v", got)
			}
		})
		t.Run(platform+"/body-only", func(t *testing.T) {
			sel, _ := SelectorsFor(platform)
			dom := newFakeDOM(sel.Body[0])
			got := fillPublishWith(dom.fill, sel, PublishTask{Platform: platform, Title: "T", Content: "B"})
			if got.TitleOK || !got.BodyOK || !strings.Contains(got.Reason, "选择器未命中") {
				t.Fatalf("只有正文应 BodyOK 且整体失败: %+v", got)
			}
		})
	}
}

func TestFillPublishEmptyValuesFail(t *testing.T) {
	sel, _ := SelectorsFor("douyin")
	dom := newFakeDOM(append(append([]string{}, sel.Title...), sel.Body...)...)
	got := fillPublishWith(dom.fill, sel, PublishTask{Platform: "douyin", Title: "", Content: ""})
	if got.TitleOK || got.BodyOK {
		t.Fatalf("空标题/正文不应报填成: %+v", got)
	}
}
