package api

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/store"
)

func webSession(mem *store.Memory, role string) map[string]string {
	if mem.Sessions == nil {
		mem.Sessions = map[string]store.Session{}
	}
	mem.Sessions["tok1"] = store.Session{MemberID: "m1", TenantID: "t1", WorkspaceID: "ws1", AccountID: "acc1", Role: role, MemberName: "甲"}
	return map[string]string{"Cookie": "beacon_session=tok1"}
}

func TestWebExtensionDomain(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	// 未知工具
	rec := do(a, "POST", "/api/app/extension/tools/toggle", h, `{"name":"nope","enabled":false}`)
	if !strings.Contains(rec.Body.String(), "没有名为 nope 的能力") {
		t.Fatalf("工具名闸 %s", rec.Body.String())
	}
	// 关闭工具：写 false；启用：删键
	rec = do(a, "POST", "/api/app/extension/tools/toggle", h, `{"name":"create_draft","enabled":false}`)
	if rec.Code != 200 {
		t.Fatalf("toggle %s", rec.Body.String())
	}
	if cfg, _, _ := mem.GetWorkspaceConfig(nil, "ws1"); !strings.Contains(cfg, `"create_draft":false`) {
		t.Fatalf("配置应写 false: %s", cfg)
	}
	rec = do(a, "POST", "/api/app/extension/tools/toggle", h, `{"name":"create_draft","enabled":true}`)
	cfg, _, _ := mem.GetWorkspaceConfig(nil, "ws1")
	if strings.Contains(cfg, "create_draft") {
		t.Fatalf("启用应删键: %s", cfg)
	}
	// viewer 越权 byok.manage
	webSession(mem, "viewer")
	rec = do(a, "POST", "/api/app/extension/tools/toggle", h, `{"name":"create_draft","enabled":false}`)
	if rec.Code != 403 {
		t.Fatalf("viewer 应403 得%d %s", rec.Code, rec.Body.String())
	}
	webSession(mem, "owner")
	// browser-read 开关
	rec = do(a, "POST", "/api/app/extension/browser-read", h, `{"enabled":true}`)
	_, br, _ := mem.GetWorkspaceConfig(nil, "ws1")
	if rec.Code != 200 || !br {
		t.Fatalf("browser-read %s br=%v", rec.Body.String(), br)
	}
	// 取消任务：只有 pending 可取消
	mem.Tasks["bt9"] = store.BrowserTask{ID: "bt9", Status: "pending"}
	rec = do(a, "POST", "/api/app/extension/tasks/cancel", h, `{"taskId":"bt9"}`)
	if rec.Code != 200 || mem.Tasks["bt9"].Status != "cancelled" {
		t.Fatalf("取消 %s status=%s", rec.Body.String(), mem.Tasks["bt9"].Status)
	}
	rec = do(a, "POST", "/api/app/extension/tasks/cancel", h, `{"taskId":"bt9"}`)
	if !strings.Contains(rec.Body.String(), "已经在跑或已结束") {
		t.Fatalf("重复取消 %s", rec.Body.String())
	}
	// desktop 更新闸门 501
	rec = do(a, "POST", "/api/app/desktop/start-update", h, `{}`)
	if rec.Code != 501 {
		t.Fatalf("desktop 应501 得%d", rec.Code)
	}
}

func TestTopicsDomain(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "editor")
	mem.Topics = []store.Topic{
		{ID: "tp1", AccountID: "acc1", Title: "选题一", Angle: "对比", SourceType: "inspiration", SourceRef: strPtr("insp1"), State: "recommended"},
		{ID: "tp2", AccountID: "acc1", Title: "选题二", Angle: "清单", State: "recommended"},
		{ID: "tpX", AccountID: "accOther", Title: "别人的", Angle: "", State: "recommended"},
	}
	mem.Inspirations = []store.Inspiration{{ID: "insp1", WorkspaceID: "ws1", Title: "灵感", Source: "plugin", State: "open"}}
	// 投票：投→同值撤→改票
	do(a, "POST", "/api/app/topics/vote", h, `{"topicId":"tp1","value":"up"}`)
	if mem.Votes["tp1|m1"] != "up" {
		t.Fatal("投票未落")
	}
	do(a, "POST", "/api/app/topics/vote", h, `{"topicId":"tp1","value":"up"}`)
	if _, ok := mem.Votes["tp1|m1"]; ok {
		t.Fatal("同值应撤票")
	}
	do(a, "POST", "/api/app/topics/vote", h, `{"topicId":"tp1","value":"down"}`)
	if mem.Votes["tp1|m1"] != "down" {
		t.Fatal("改票失败")
	}
	// 别人的选题投不了
	rec := do(a, "POST", "/api/app/topics/vote", h, `{"topicId":"tpX","value":"up"}`)
	if !strings.Contains(rec.Body.String(), "选题不存在") {
		t.Fatalf("归属闸 %s", rec.Body.String())
	}
	// 采纳：状态+灵感出队+偏好记忆；重复采纳记忆去重累加
	rec = do(a, "POST", "/api/app/topics/accept", h, `{"topicId":"tp1"}`)
	if rec.Code != 200 || mem.Topics[0].State != "accepted" || mem.Inspirations[0].State != "used" {
		t.Fatalf("采纳 %s state=%s insp=%s", rec.Body.String(), mem.Topics[0].State, mem.Inspirations[0].State)
	}
	if len(mem.Memories) != 1 || !strings.Contains(mem.Memories[0].Content, "用户采纳了选题") {
		t.Fatalf("记忆 %+v", mem.Memories)
	}
	do(a, "POST", "/api/app/topics/accept", h, `{"topicId":"tp1"}`)
	if mem.Memories[0].HitCount != 2 {
		t.Fatalf("记忆应去重累加 hit=%d", mem.Memories[0].HitCount)
	}
	// 拒绝：空原因默认文案
	rec = do(a, "POST", "/api/app/topics/reject", h, `{"topicId":"tp2","reason":"  "}`)
	if mem.Topics[1].State != "rejected" || !strings.Contains(mem.Memories[1].Content, "未说明原因") {
		t.Fatalf("拒绝 %s %+v", rec.Body.String(), mem.Memories)
	}
	// 批量：去重+上限内，坏 id 计 failed
	rec = do(a, "POST", "/api/app/topics/bulk-accept", h, `{"topicIds":["tp2","tp2","nope"]}`)
	var bulk struct {
		Done, Failed int
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &bulk)
	if bulk.Done != 1 || bulk.Failed != 1 {
		t.Fatalf("批量 %+v %s", bulk, rec.Body.String())
	}
	// LLM 闸门
	rec = do(a, "POST", "/api/app/topics/generate", h, `{}`)
	if rec.Code != 501 {
		t.Fatalf("generate 应501 得%d", rec.Code)
	}
	// viewer 越权
	webSession(mem, "viewer")
	rec = do(a, "POST", "/api/app/topics/vote", h, `{"topicId":"tp1","value":"up"}`)
	if rec.Code != 403 {
		t.Fatalf("viewer 投票应403 得%d", rec.Code)
	}
}

func strPtr(s string) *string { return &s }

func TestParsePublishURL(t *testing.T) {
	cases := []struct{ raw, platform, want string }{
		{"https://www.douyin.com/video/7123456789012345678", "douyin", "7123456789012345678"},
		{"7.86 复制打开抖音 https://www.douyin.com/video/7123456789012345678 复制此链接", "douyin", "7123456789012345678"},
		{"https://www.xiaohongshu.com/explore/65a1b2c3000000001e03a1b2", "xiaohongshu", "65a1b2c3000000001e03a1b2"},
		{"https://www.bilibili.com/video/BV1xx411c7mD", "bilibili", "BV1xx411c7mD"},
		{"https://x.com/someone/status/20", "x", "20"},
		{"https://www.youtube.com/watch?v=dQw4w9WgXcQ", "youtube", "dQw4w9WgXcQ"},
		{"https://youtu.be/dQw4w9WgXcQ", "youtube", "dQw4w9WgXcQ"},
		{"https://mp.weixin.qq.com/s/AbCdEfGhIjKlMnOpQrStUv", "wechat", "https://mp.weixin.qq.com/s/AbCdEfGhIjKlMnOpQrStUv"},
		{"https://zhuanlan.zhihu.com/p/12345678", "zhihu", "p_12345678"},
		{"https://www.toutiao.com/article/7234567890123456789/", "toutiao", "7234567890123456789"},
		{"https://www.kuaishou.com/short-video/3xabcdefg123", "kuaishou", "3xabcdefg123"},
	}
	for _, c := range cases {
		id, warn := resolvePlatformItemID(c.raw, c.platform)
		if id != c.want {
			t.Errorf("%s: 得 id=%q warn=%q 期望 %q", c.raw, id, warn, c.want)
		}
	}
	// 平台不一致不回 ID、短链不跟随、av 号拒绝、个人主页无 ID
	if id, _ := resolvePlatformItemID("https://www.douyin.com/video/7123456789012345678", "bilibili"); id != "" {
		t.Error("平台不一致不应回 ID")
	}
	if r := parsePublishURL("https://v.douyin.com/abc123/"); r.itemID != "" || !strings.Contains(r.failMsg, "短链") {
		t.Errorf("短链: %+v", r)
	}
	if r := parsePublishURL("https://www.bilibili.com/video/av170001"); r.itemID != "" || !strings.Contains(r.failMsg, "av 号") {
		t.Errorf("av: %+v", r)
	}
	if r := parsePublishURL("https://www.douyin.com/user/123"); r.itemID != "" {
		t.Errorf("个人页不应认出 ID: %+v", r)
	}
}

func TestDataDomain(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "editor")
	// 未确认 AI 声明
	rec := do(a, "POST", "/api/app/data/backfill", h, `{"platform":"douyin","views":100,"likes":5}`)
	if !strings.Contains(rec.Body.String(), "AI 使用声明") {
		t.Fatalf("声明闸 %s", rec.Body.String())
	}
	// 登记带链接：解析 ID、合并、快照
	rec = do(a, "POST", "/api/app/data/backfill", h, `{"platform":"douyin","views":100,"likes":5,"aigcConfirmed":true,"url":"https://www.douyin.com/video/7123456789012345678"}`)
	var bf struct {
		OK             bool   `json:"ok"`
		ID             string `json:"id"`
		PlatformItemID string `json:"platformItemId"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &bf)
	if !bf.OK || bf.PlatformItemID != "7123456789012345678" {
		t.Fatalf("登记 %s", rec.Body.String())
	}
	// 同 ID 再登记 = 更新不新建
	rec = do(a, "POST", "/api/app/data/backfill", h, `{"platform":"douyin","views":200,"likes":9,"aigcConfirmed":true,"url":"https://www.douyin.com/video/7123456789012345678"}`)
	_ = json.Unmarshal(rec.Body.Bytes(), &bf)
	if len(mem.DataRecords) != 1 {
		t.Fatalf("同 ID 应更新，records=%d", len(mem.DataRecords))
	}
	// update-metrics：合并保留旧字段、播放量必填
	rec = do(a, "POST", "/api/app/data/update-metrics", h, `{"publishId":"`+bf.ID+`","views":0,"likes":3}`)
	if !strings.Contains(rec.Body.String(), "播放量必填") {
		t.Fatalf("必填闸 %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/data/update-metrics", h, `{"publishId":"`+bf.ID+`","views":300,"likes":10,"completion":42}`)
	_ = json.Unmarshal(rec.Body.Bytes(), &bf)
	if !bf.OK {
		t.Fatalf("更新 %s", rec.Body.String())
	}
	m := parseMetricsJSON(mem.DataRecords[0].Metrics)
	if m["views"] != float64(300) && m["views"] != 300 {
		t.Fatalf("metrics %+v", m)
	}
	// attach-url：撞号
	mem.DataRecords = append(mem.DataRecords, store.PublishRec{ID: "r2", AccountID: "acc1", Platform: "douyin", Metrics: "{}"})
	rec = do(a, "POST", "/api/app/data/attach-url", h, `{"publishId":"r2","url":"https://www.douyin.com/video/7123456789012345678"}`)
	if !strings.Contains(rec.Body.String(), "已登记在另一条") {
		t.Fatalf("撞号闸 %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/app/data/attach-url", h, `{"publishId":"r2","url":"https://www.douyin.com/video/7999999999999999999"}`)
	if !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("补链接 %s", rec.Body.String())
	}
	// import CSV：表头+两行一坏
	csv := "platform,title,publishedAt,views,likes,comments,shares,collects,completion\n" +
		"douyin,\"标题,带逗号\",2026-10-01,100,5,1,2,3,0.5\n" +
		"badplat,坏行,2026-10-01,1,1,0,0,0,\n"
	rec = do(a, "POST", "/api/app/data/import", h, `{"csv":`+strconvQ(csv)+`}`)
	var imp struct {
		Imported, Skipped int
		Errors            []string
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &imp)
	if imp.Imported != 1 || imp.Skipped != 1 || mem.OwnPostCount != 1 {
		t.Fatalf("导入 %+v own=%d %s", imp, mem.OwnPostCount, rec.Body.String())
	}
	// export publish：北京时间日期 + BOM + 公式注入防护由 escapeCell 覆盖
	old := time.Date(2026, 10, 17, 1, 0, 0, 0, time.UTC) // 北京 09:00 同日
	mem.DataRecords[0].PublishedAt = &old
	rec = do(a, "POST", "/api/app/data/export", h, `{"scope":"publish","range":"all"}`)
	var exp struct {
		Filename   string `json:"filename"`
		DataBase64 string `json:"dataBase64"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &exp)
	raw, _ := base64.StdEncoding.DecodeString(exp.DataBase64)
	if !strings.HasPrefix(string(raw), "\uFEFF平台,标题") || !strings.Contains(string(raw), "2026-10-17") {
		t.Fatalf("导出 CSV 头/日期: %q", string(raw)[:120])
	}
	if !strings.Contains(exp.Filename, "发布明细") {
		t.Fatalf("文件名 %s", exp.Filename)
	}
	// 公式注入：= 开头标题被加 '
	if escapeCell("=HYPERLINK(\"x\")") != `"'=HYPERLINK(""x"")"` {
		t.Fatalf("escapeCell: %q", escapeCell("=HYPERLINK(\"x\")"))
	}
	// review：有复盘数据、无渠道 -> 501 配置闸门（批1已接真调用）
	rec = do(a, "POST", "/api/app/data/generate-review", h, `{"text":"播放 1000 点赞 20"}`)
	if rec.Code != 501 {
		t.Fatalf("review 无渠道应501 得%d %s", rec.Code, rec.Body.String())
	}
}

func strconvQ(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
