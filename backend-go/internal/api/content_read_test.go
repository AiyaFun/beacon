package api

import (
	"strings"
	"testing"
)

func TestContentPagesSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	rec := do(a, "GET", "/api/app/feedback/info", h, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "烽火台交流群") {
		t.Fatalf("feedback: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(a, "GET", "/api/app/help/index", h, "")
	body := rec.Body.String()
	for _, want := range []string{"发之前查一遍平台红线", "/compliance", "第一天 10 分钟", `"href":"/topics"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("help 缺 %s: %s", want, body)
		}
	}
	// 路由表与 TS HELP_ROUTES 同为 24 条
	if strings.Count(body, `"what":`) != 24 {
		t.Fatalf("路由条数不对: %d", strings.Count(body, `"what":`))
	}
	rec = do(a, "GET", "/app-spa/feedback", nil, "")
	if rec.Code != 200 {
		t.Fatalf("spa feedback: %d", rec.Code)
	}
	rec = do(a, "GET", "/app-spa/help", nil, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "help/index") {
		t.Fatalf("spa help: %d", rec.Code)
	}
}

// 章节长文完整性（轮15 组4）：9 章标题与源目录一致、段落数下限、关键逐字句。
func TestHelpChaptersFull(t *testing.T) {
	if len(helpChaptersFull) != 9 {
		t.Fatalf("应 9 章得 %d", len(helpChaptersFull))
	}
	total := 0
	for i, c := range helpChaptersFull {
		if len(c.Paras) < 3 {
			t.Fatalf("第 %d 章段落过少: %d", i, len(c.Paras))
		}
		total += len(c.Paras)
	}
	if total < 40 {
		t.Fatalf("总段落应 ≥40 得 %d", total)
	}
	joined := ""
	for _, c := range helpChaptersFull {
		joined += strings.Join(c.Paras, "\n") + c.Title
		for _, r := range c.Table {
			joined += r[0] + r[1]
		}
	}
	for _, want := range []string{"第一天 10 分钟跑通", "只采你在页面上亲眼可见的公开数据", "不足 120 字不出分", "AES-256", "不是全网搜索指数", "/竞对 [名字]"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("缺逐字句: %s", want)
		}
	}
}
