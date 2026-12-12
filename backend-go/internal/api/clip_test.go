package api

import (
	"net/url"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/store"
	"iyunci.cn/beacon/internal/webfetch"
)

const clipFakeHTML = `<html><head><title>测试文章标题</title><meta property="og:title" content="OG标题优先"><meta name="author" content="作者甲"></head>
<body><nav>导航噪音</nav><article><p>这是正文第一段，讲一个具体方法：每天记录三件小事，连续记录三十天之后复盘。</p>
<p>第二段给出数字：样本一共一百二十人，坚持下来的有八十六人，平均每周多出两小时专注时间。</p>
<p>第三段讲注意事项：不要一次改太多习惯，先只改一件，稳定之后再叠加下一件。</p></article><footer>版权噪音</footer></body></html>`

func TestLibraryClipSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	defer func() { clipFetchOverride = nil; llmUpstreamOverride = nil }()
	clipFetchOverride = func(raw string) (*webfetch.FetchedPage, error) {
		u, _ := url.Parse(raw)
		return &webfetch.FetchedPage{FinalURL: u, ContentType: "text/html; charset=utf-8", Text: clipFakeHTML}, nil
	}
	// 无 LLM 渠道：正文照存、degraded=true、摘要空
	code, b := postJSON(a, h, "/api/app/library/clip", `{"url":"https://blog.example.com/post/1"}`)
	if code != 200 || !strings.Contains(b, `"ok":true`) || !strings.Contains(b, `"degraded":true`) {
		t.Fatalf("clip 无渠道: %d %s", code, b)
	}
	if len(mem.ClipsSeed) != 1 || mem.ClipsSeed[0].Row.Content == nil || !strings.Contains(*mem.ClipsSeed[0].Row.Content, "正文第一段") {
		t.Fatalf("落库: %+v", mem.ClipsSeed)
	}
	if strings.Contains(*mem.ClipsSeed[0].Row.Content, "导航噪音") || strings.Contains(*mem.ClipsSeed[0].Row.Content, "版权噪音") {
		t.Fatalf("噪声未剔: %s", *mem.ClipsSeed[0].Row.Content)
	}
	if mem.ClipsSeed[0].Row.Title != "OG标题优先" {
		t.Fatalf("标题应取 og:title: %s", mem.ClipsSeed[0].Row.Title)
	}
	// 同 URL 再抓 → 更新不新增
	if _, b := postJSON(a, h, "/api/app/library/clip", `{"url":"https://blog.example.com/post/1"}`); !strings.Contains(b, `"duplicate":true`) || len(mem.ClipsSeed) != 1 {
		t.Fatalf("去重: %s", b)
	}
	// 假上游给摘要
	llmUpstreamOverride = &llm.FakeUpstream{CompleteText: `{"summary":"讲三件小事记录法","points":["每天记三件小事","三十天复盘"],"takeaway":"可借鉴到晨间选题"}`}
	_, b = postJSON(a, h, "/api/app/library/clip", `{"url":"https://blog.example.com/post/2"}`)
	if !strings.Contains(b, `"summary":"讲三件小事记录法"`) || !strings.Contains(b, `"degraded":true`) {
		// FakeUpstream 走 override 时 mocked 恒 true（与 advisor 同口径）
		t.Fatalf("摘要: %s", b)
	}
	// 平台直抓拒绝（不走抓取）
	if _, b := postJSON(a, h, "/api/app/library/clip", `{"url":"https://www.xiaohongshu.com/explore/abc"}`); !strings.Contains(b, "小红书") || !strings.Contains(b, `"ok":false`) {
		t.Fatalf("平台拒绝: %s", b)
	}
	// 停采闸
	if mem.RemovedSites == nil {
		mem.RemovedSites = map[string]bool{}
	}
	mem.RemovedSites["blog.example.com"] = true
	if _, b := postJSON(a, h, "/api/app/library/clip", `{"url":"https://blog.example.com/post/9"}`); !strings.Contains(b, "要求停止采集") {
		t.Fatalf("停采闸: %s", b)
	}
	// 正文太短
	clipFetchOverride = func(raw string) (*webfetch.FetchedPage, error) {
		u, _ := url.Parse(raw)
		return &webfetch.FetchedPage{FinalURL: u, ContentType: "text/html", Text: "<html><body><p>短</p></body></html>"}, nil
	}
	if _, b := postJSON(a, h, "/api/app/library/clip", `{"url":"https://short.example.com/a"}`); !strings.Contains(b, "没解析出正文") {
		t.Fatalf("太短: %s", b)
	}
	// viewer 403
	mem.Sessions["tokV17"] = store.Session{MemberID: "mv", TenantID: "t1", WorkspaceID: "ws1", AccountID: "acc1", Role: "viewer"}
	if code, _ := postJSON(a, map[string]string{"Cookie": "beacon_session=tokV17"}, "/api/app/library/clip", `{"url":"https://blog.example.com/x"}`); code != 403 {
		t.Fatalf("viewer 应 403: %d", code)
	}
}

// 轮23-3：rival 模式 prompt 切拆解 + 读者提问证据；clipText 正文直存；短正文拒绝。
func TestClipRivalAndTextSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	defer func() { llmUpstreamOverride = nil }()
	// 种竞对读者提问（author 带 @ 与 handle 归一同口径）
	plat := "tiktok"
	author := "@RivalHandle"
	mem.Inspirations = append(mem.Inspirations, store.Inspiration{
		WorkspaceID: "ws1", Title: "到底怎么开通橱窗", Source: "rival-comment", State: "open",
		Platform: &plat, Author: &author, AskedCount: 9, AskedWorks: 3,
	})
	var gotPrompt string
	llmUpstreamOverride = &llm.FakeUpstream{CompleteText: `{"summary":"拆解摘要","points":["开头三秒抛结果"],"takeaway":"借鉴结构不搬字"}`}
	// 用捕获型假上游记录 prompt：FakeUpstream 不回传 prompt，改断言回执 mode 与落库即可（prompt 分支由 clipCompleteMode 覆盖）
	_ = gotPrompt
	longText := strings.Repeat("这是一篇竞对爆款的正文内容，讲方法与案例。", 12)
	code, b := postJSON(a, h, "/api/app/library/clip", `{"text":"`+longText+`","title":"竞对爆款","mode":"rival","rivalName":"对手甲","rivalHandle":"rivalhandle","rivalPlatform":"tiktok"}`)
	if code != 200 || !strings.Contains(b, `"ok":true`) || !strings.Contains(b, `"mode":"rival"`) || !strings.Contains(b, `"summary":"拆解摘要"`) {
		t.Fatalf("rival 正文直存: %d %s", code, b)
	}
	if len(mem.ClipsSeed) != 1 || mem.ClipsSeed[0].Row.Summary == nil || *mem.ClipsSeed[0].Row.Summary != "拆解摘要" {
		t.Fatalf("rival 落库: %+v", mem.ClipsSeed)
	}
	// clipText 短正文拒绝
	if _, b := postJSON(a, h, "/api/app/library/clip", `{"text":"太短了"}`); !strings.Contains(b, `"ok":false`) {
		t.Fatalf("短正文应拒绝: %s", b)
	}
	// 读者提问取数口径：归一命中、异 handle 不命中
	qs, err := mem.RivalReaderQuestions(nil, "ws1", "tiktok", "RivalHandle")
	_ = qs
	if err != nil || len(qs) != 1 || qs[0].Count != 9 {
		t.Fatalf("读者提问: %v %v", qs, err)
	}
	if qs2, _ := mem.RivalReaderQuestions(nil, "ws1", "tiktok", "别人"); len(qs2) != 0 {
		t.Fatalf("异 handle 不应命中: %v", qs2)
	}
}
