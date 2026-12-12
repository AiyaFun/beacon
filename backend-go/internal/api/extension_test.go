package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/store"
)

func extApp(t *testing.T) (*App, *store.Memory, map[string]string) {
	t.Helper()
	a, mem := testApp(t)
	// testApp 的 DownloadsDir 是临时目录；ExtensionDir 指回仓库 extension/
	wd, _ := os.Getwd()
	a.Cfg.ExtensionDir = filepath.Join(wd, "..", "..", "..", "extension")
	mem.Accounts["ws1"] = []store.Account{{ID: "acc1", Name: "主号", Platform: "douyin", Handle: "me", Status: "active"}}
	return a, mem, map[string]string{ingestH: "bcn_testtoken123"}
}

func TestExecutorScripts(t *testing.T) {
	a, _, h := extApp(t)
	rec := do(a, "GET", "/api/ingest/executor?platform=douyin", h, "")
	if rec.Code != 200 {
		t.Fatalf("executor %d %s", rec.Code, rec.Body.String())
	}
	var b struct {
		Scripts []string `json:"scripts"`
		Collect string   `json:"collect"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	if len(b.Scripts) != 3 || !strings.Contains(b.Scripts[2], "__beaconParse") && len(b.Scripts[2]) < 100 {
		t.Fatalf("脚本包应 shim+common+平台解析器, 得 %d 段", len(b.Scripts))
	}
	if b.Collect == "" || !strings.Contains(b.Collect, "__beaconParse") {
		t.Fatal("collect fn 缺失")
	}
	// 未知平台 400 文案、无令牌 401、无 platform 回空 scripts
	rec = do(a, "GET", "/api/ingest/executor?platform=nope", h, "")
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "没有主页解析器") {
		t.Fatalf("未知平台 %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "GET", "/api/ingest/executor", nil, "")
	if rec.Code != 401 {
		t.Fatalf("无令牌应401 得%d", rec.Code)
	}
	rec = do(a, "GET", "/api/ingest/executor?kind=collect_self_backend&platform=douyin", h, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "backendProbe") {
		t.Fatalf("backend %d %s", rec.Code, rec.Body.String()[:200])
	}
	rec = do(a, "GET", "/api/ingest/executor?kind=collect_competitor_recipe&platform=weibo", h, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "recipeRun") {
		t.Fatalf("recipe executor %d %s", rec.Code, rec.Body.String()[:200])
	}
}

func TestSelfIngest(t *testing.T) {
	a, mem, h := extApp(t)
	// 握手
	rec := do(a, "GET", "/api/ingest/self", h, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "测试工作区") {
		t.Fatalf("握手 %s", rec.Body.String())
	}
	// 空数据 400
	rec = do(a, "POST", "/api/ingest/self", h, `{}`)
	if rec.Code != 400 {
		t.Fatalf("空应400 得%d", rec.Code)
	}
	// 作品回填：metrics 清洗（null 不算 0、completion 百分数折算）
	body := `{"platform":"douyin","posts":[{"platformItemId":"v1","title":"标题","metrics":{"views":null,"likes":"42","completion":42.3}},{"platformItemId":"v2","metrics":{}}]}`
	rec = do(a, "POST", "/api/ingest/self", h, body)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != 200 || out["created"] != float64(1) || out["skipped"] != float64(1) {
		t.Fatalf("回填 %d %s", rec.Code, rec.Body.String())
	}
	if ta, ok := out["targetAccount"].(map[string]any); !ok || ta["name"] != "主号" {
		t.Fatalf("归属应回主号 %s", rec.Body.String())
	}
	// 二次回填 = updated，metrics 合并
	body2 := `{"platform":"douyin","posts":[{"platformItemId":"v1","metrics":{"views":100}}]}`
	rec = do(a, "POST", "/api/ingest/self", h, body2)
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out["updated"] != float64(1) {
		t.Fatalf("二次应 updated %s", rec.Body.String())
	}
	if len(mem.PublishRecords) != 1 || mem.PublishRecords[0].Metrics["likes"] == nil || mem.PublishRecords[0].Metrics["views"] != int64(100) {
		t.Fatalf("合并后 metrics %+v", mem.PublishRecords)
	}
	// 绑定错平台账号报错不回退猜
	mem.Accounts["ws1"] = append(mem.Accounts["ws1"], store.Account{ID: "acc2", Name: "X号", Platform: "x", Status: "active"})
	rec = do(a, "POST", "/api/ingest/self", h, `{"platform":"douyin","accountId":"acc2","posts":[{"platformItemId":"v9","metrics":{"views":1}}]}`)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "挂错账号") {
		t.Fatalf("绑定错平台 %d %s", rec.Code, rec.Body.String())
	}
	// 账号级：dailyStats + audience
	rec = do(a, "POST", "/api/ingest/self", h, `{"platform":"douyin","dailyStats":[{"date":"2026-10-17","followers":1200,"views":5000},{"date":"bad","followers":1}]}`)
	if rec.Code != 400 {
		t.Fatalf("坏日期应400 得%d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", "/api/ingest/self", h, `{"platform":"douyin","dailyStats":[{"date":"2026-10-17","followers":1200,"views":5000}],"audience":{"gender":{"女":0.6}}}`)
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != 200 {
		t.Fatalf("账号级 %d %s", rec.Code, rec.Body.String())
	}
	if acct, ok := out["account"].(map[string]any); !ok || acct["dailyStats"] != float64(1) || acct["audience"] != true {
		t.Fatalf("账号级结果 %s", rec.Body.String())
	}
	// 量级闸：从 1200 跳到 200000（>100 倍且大号） followers 被摘
	rec = do(a, "POST", "/api/ingest/self", h, `{"platform":"douyin","dailyStats":[{"date":"2026-10-18","followers":200000,"views":10}]}`)
	if rec.Code != 200 {
		t.Fatalf("量级闸批次应照常入库 %s", rec.Body.String())
	}
	last := mem.DailyStats[len(mem.DailyStats)-1]
	if last.HasFollowers {
		t.Fatal("量级突变 followers 应被摘掉")
	}
	// followersJumpRejected 纯函数口径
	if !followersJumpRejected(100000, 100) || followersJumpRejected(50, 6000) || followersJumpRejected(0, 99999) {
		t.Fatal("量级闸口径与 TS 不符")
	}
}

func TestInspirationAndParserRecipe(t *testing.T) {
	a, mem, h := extApp(t)
	// 灵感：新建 + URL 去重
	rec := do(a, "POST", "/api/ingest/inspiration", h, `{"title":"好选题","url":"https://example.com/a","tags":["t1"]}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"duplicate":false`) {
		t.Fatalf("灵感 %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/ingest/inspiration", h, `{"title":"好选题","url":"https://example.com/a"}`)
	if !strings.Contains(rec.Body.String(), `"duplicate":true`) || !strings.Contains(rec.Body.String(), `"total":1`) {
		t.Fatalf("去重 %s", rec.Body.String())
	}
	// 带正文 >=120 → clipCaptured 全字段落库（轮23-3）：无 LLM 渠道时正文照存、degraded 如实（TS 口径，不再 501 丢正文）
	long := strings.Repeat("文", 130)
	rec = do(a, "POST", "/api/ingest/inspiration", h, `{"title":"x","content":"`+long+`"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) || !strings.Contains(rec.Body.String(), `"degraded":true`) {
		t.Fatalf("正文 clip 落库应 200+degraded 得%d %s", rec.Code, rec.Body.String())
	}
	if len(mem.ClipsSeed) != 1 || mem.ClipsSeed[0].Row.Content == nil || !strings.Contains(*mem.ClipsSeed[0].Row.Content, "文文") {
		t.Fatalf("clip 正文落库: %+v", mem.ClipsSeed)
	}
	// parser：规则包 + 失效上报（脱敏：文本成形、href 属性被滤）
	rec = do(a, "GET", "/api/ingest/parser", h, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"rules":[]`) {
		t.Fatalf("规则包 %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/ingest/parser", h, `{"platform":"douyin","scope":"rival","field":"followers","skeleton":{"tag":"DIV","text":"张三的粉丝 328.3万","attrs":["href","data-testid"],"cls":["a"]}}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"first":true`) {
		t.Fatalf("上报 %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/ingest/parser", h, `{"platform":"douyin","scope":"rival","field":"followers"}`)
	if !strings.Contains(rec.Body.String(), `"first":false`) {
		t.Fatalf("同指纹应合并 %s", rec.Body.String())
	}
	if len(mem.ParserIncidents) != 1 || mem.ParserIncidents[0].Samples != 2 {
		t.Fatalf(" incidents %+v", mem.ParserIncidents)
	}
	rec = do(a, "POST", "/api/ingest/parser", h, `{"platform":"douyin","scope":"bogus","field":"x"}`)
	if rec.Code != 400 {
		t.Fatalf("坏 scope 应400 得%d", rec.Code)
	}
	// textShape 幂等：已成形的 NUM 不变 EN
	if textShape("粉丝 NUM万") != "粉丝 NUM万" || textShape("张三的美食日记") != "CJK" {
		t.Fatalf("textShape: %q %q", textShape("粉丝 NUM万"), textShape("张三的美食日记"))
	}
	// recipe：GET 播种 5 份内置；result 连续失败转 broken；data origin 闸 + 落库；learn 501
	rec = do(a, "GET", "/api/ingest/recipe", h, "")
	if rec.Code != 200 || strings.Count(rec.Body.String(), "内置") != 5 {
		t.Fatalf("配方播种 %s", rec.Body.String())
	}
	var list struct {
		Recipes []struct {
			ID string `json:"id"`
		} `json:"recipes"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	rid := list.Recipes[0].ID
	for i := 0; i < 3; i++ {
		rec = do(a, "POST", "/api/ingest/recipe", h, `{"kind":"result","recipeId":"`+rid+`","ok":false}`)
	}
	if !strings.Contains(rec.Body.String(), "broken") {
		t.Fatalf("连续失败应 broken %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/ingest/recipe", h, `{"kind":"result","recipeId":"`+rid+`","ok":true}`)
	if !strings.Contains(rec.Body.String(), "active") {
		t.Fatalf("成功应恢复 active %s", rec.Body.String())
	}
	rec = do(a, "POST", "/api/ingest/recipe", h, `{"kind":"data","recipeId":"`+rid+`","url":"https://evil.com/x","values":{"f1":"1"}}`)
	if rec.Code != 400 {
		t.Fatalf("跨站 url 应400 得%d", rec.Code)
	}
	// 用配方自己的 origin 拼 url
	var recipes []store.ScrapeRecipeRow
	recipes = mem.ScrapeRecipes
	var origin string
	for _, rr := range recipes {
		if rr.ID == rid {
			origin = rr.Origin
		}
	}
	rec = do(a, "POST", "/api/ingest/recipe", h, `{"kind":"data","recipeId":"`+rid+`","url":"`+origin+`/u/1","values":{"f1":"123","bad":"x","f2":"昵称"}}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"saved":true`) || !strings.Contains(rec.Body.String(), `"got":2`) {
		t.Fatalf("data 落库 %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", "/api/ingest/recipe", h, `{"kind":"learn","recipeId":"`+rid+`","skeleton":"<div class=\"t\">题</div>"}`)
	if rec.Code != 501 {
		t.Fatalf("learn 无渠道应501 得%d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "POST", "/api/ingest/recipe", h, `{"kind":"result","recipeId":"nope","ok":true}`)
	if rec.Code != 404 {
		t.Fatalf("他人/不存在配方应404 得%d", rec.Code)
	}
}
