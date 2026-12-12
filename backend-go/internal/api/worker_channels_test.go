package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/config"
	"iyunci.cn/beacon/internal/store"
	"log/slog"
)

func TestIngestAndClusterChannels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"title":"某地新能源车销量暴涨引热议","url":"https://x","hot":9000},{"title":"国产大飞机完成新航线首飞","hot":5000}]}`)
	}))
	defer srv.Close()
	app := New(config.Config{DailyHotBaseURL: srv.URL, Hot60sDisabled: true}, store.NewMemory(), slog.Default())
	detail, err := app.JobIngestHot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Log(detail)
	// 两源同标题应各入一条（source 不同）
	jc := app.Store.(store.JobChannels)
	all, _ := jc.HotAllNonMock(context.Background())
	if len(all) < 4 {
		t.Fatalf("热榜入库不足: %d (%s)", len(all), detail)
	}
	d2, err := app.JobClusterTopics(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Log(d2)
}

func TestSensitiveAndLifecycle(t *testing.T) {
	if !isSensitiveTitle("某地发生爆炸事故致3人死亡") {
		t.Fatal("敏感词/模式未命中")
	}
	if isSensitiveTitle("新疆旅游攻略必去景点") {
		t.Fatal("误杀正常词条")
	}
	if computeLifecycle(10, 10, time.Now().Add(-100*time.Hour), time.Now().Add(-100*time.Hour), "douyin", time.Now()) != "faded" {
		t.Fatal("lifecycle faded 判定错")
	}
}

func TestPushDueAndAutomation(t *testing.T) {
	// 北京时间 09:05 应命中 09:00（10 分钟窗口左开右闭）
	now := time.Date(2026, 10, 19, 1, 5, 0, 0, time.UTC) // UTC+8 = 09:05
	if !isPushDue("09:00", now) {
		t.Fatal("09:00 应到点")
	}
	if isPushDue("09:00", now.Add(-20*time.Minute)) {
		t.Fatal("08:45 不应到点")
	}
	if !automationAllows("{}", "dailyRecommend") || automationAllows("{}", "alerts") {
		t.Fatal("自动化默认值错")
	}
	if automationAllows(`{"dailyRecommend":false}`, "dailyRecommend") {
		t.Fatal("自动化关闭未生效")
	}
	if len(evergreenFormulas) != 8 {
		t.Fatal("常青公式应 8 条")
	}
}

// 轮21-B：聚类语义模式（假 embedding 服务固定向量）与 5xx 回落词形。
func TestClusterSemanticSynthetic(t *testing.T) {
	seed := func(app *App) {
		jc := app.Store.(store.JobChannels)
		_ = jc.HotCreate(context.Background(), []store.JobHot{
			{Source: "weibo", Title: "股市今日大跌引关注", Heat: 900},
			{Source: "zhihu", Title: "沪指失守整数关口", Heat: 800},
			{Source: "weibo", Title: "国足世预赛名单公布", Heat: 700},
		})
	}
	// 假 embed：含「股/沪指」回 [1,0]，含「国足」回 [0,1]（固定向量可算余弦）
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Input []string `json:"input"`
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &req)
		var sb strings.Builder
		sb.WriteString(`{"data":[`)
		for i, txt := range req.Input {
			if i > 0 {
				sb.WriteString(",")
			}
			if strings.Contains(txt, "国足") {
				sb.WriteString(`{"embedding":[0,1,0]}`)
			} else {
				sb.WriteString(`{"embedding":[1,0,0]}`)
			}
		}
		sb.WriteString(`]}`)
		_, _ = w.Write([]byte(sb.String()))
	}))
	defer srv.Close()
	t.Setenv("BEACON_EMBED_BASE_URL", srv.URL)
	t.Setenv("BEACON_EMBED_API_KEY", "fake-key")
	t.Setenv("BEACON_EMBED_MODEL", "fake-m")
	t.Setenv("BEACON_EMBED_FORMAT", "openai")
	app := New(config.Config{}, store.NewMemory(), slog.Default())
	seed(app)
	detail, err := app.JobClusterTopics(context.Background())
	if err != nil || !strings.Contains(detail, "mode=semantic") || !strings.Contains(detail, "聚类 1 个") {
		t.Fatalf("语义聚类: %q %v", detail, err)
	}
	// 5xx 回落词形且如实标注，不崩
	srvBad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer srvBad.Close()
	t.Setenv("BEACON_EMBED_BASE_URL", srvBad.URL)
	app2 := New(config.Config{}, store.NewMemory(), slog.Default())
	seed(app2)
	detail, err = app2.JobClusterTopics(context.Background())
	if err != nil || !strings.Contains(detail, "embedFailed") || !strings.Contains(detail, "mode=lexical") {
		t.Fatalf("5xx 应回落词形: %q %v", detail, err)
	}
	// 未配回归：mode=lexical 与既有口径一致
	t.Setenv("BEACON_EMBED_BASE_URL", "")
	t.Setenv("BEACON_EMBED_API_KEY", "")
	app3 := New(config.Config{}, store.NewMemory(), slog.Default())
	seed(app3)
	detail, err = app3.JobClusterTopics(context.Background())
	if err != nil || !strings.Contains(detail, "mode=lexical") || strings.Contains(detail, "embedFailed") {
		t.Fatalf("未配应纯词形: %q %v", detail, err)
	}
}
