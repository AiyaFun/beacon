package api

// 出图 quota 合成验证（轮23-4a）：cap 分档口径 + used 账本计数 + 生成后 quota 回显；无渠道仍 501 不假报。

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/imgmeta"
	"iyunci.cn/beacon/internal/store"
	"iyunci.cn/beacon/internal/studio"
)

func TestImageQuotaSynthetic(t *testing.T) {
	// cap 口径逐档
	cases := []struct {
		plan, source string
		want         int
	}{
		{"free", "platform", 5}, {"trial", "platform", 30}, {"personal", "platform", 30},
		{"byok", "platform", 5}, {"enterprise", "platform", 200}, {"team", "platform", 5},
		{"free", "byok", 5}, {"personal", "byok", 200}, {"enterprise", "byok", 200},
	}
	for _, c := range cases {
		if got := imageDailyCapFor(c.plan, c.source); got != c.want {
			t.Fatalf("cap %s/%s: got %d want %d", c.plan, c.source, got, c.want)
		}
	}
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	// 种今日 2 张图账本（t1）+ 1 张 mock 不计
	now := time.Now()
	for i := 0; i < 2; i++ {
		_ = mem.RecordLlmCall(nil, store.LlmCallRow{TenantID: strp("t1"), Fn: "image", Mocked: false, Source: "platform", CreatedAt: now})
	}
	_ = mem.RecordLlmCall(nil, store.LlmCallRow{TenantID: strp("t1"), Fn: "image", Mocked: true, Source: "platform", CreatedAt: now})
	st := a.imageQuotaStatus(nil, "t1", "platform")
	if st == nil || st.Used != 2 {
		t.Fatalf("used 应为 2（mock 不计）: %+v", st)
	}
	// 假引擎生成 1 张 → 回执 quota.used=3、记账 +1
	coverEngineOverride = fakeFreeEngine{}
	defer func() { coverEngineOverride = nil }()
	code, b := postJSON(a, h, "/api/app/images/generate", `{"scenes":["一只猫在窗台上"]}`)
	if code != 200 || !strings.Contains(b, `"used":3`) || !strings.Contains(b, `"cap":`) {
		t.Fatalf("生成后 quota 回显: %d %s", code, b)
	}
	st2 := a.imageQuotaStatus(nil, "t1", "platform")
	if st2 == nil || st2.Used != 3 {
		t.Fatalf("记账后 used 应为 3: %+v", st2)
	}
}

type realPNGEngine struct{}

func (realPNGEngine) Generate(_ context.Context, _ string, _ studio.CoverSpec) ([]byte, string, error) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), "fake-png-model", nil
}

// 轮23-4b：真 PNG 出图 → aigcEmbedded=true 且落库字节可回读校验。
func TestImageAIGCEmbeddedSynthetic(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	coverEngineOverride = realPNGEngine{}
	defer func() { coverEngineOverride = nil }()
	code, b := postJSON(a, h, "/api/app/images/generate", `{"scenes":["山间清晨"]}`)
	if code != 200 || !strings.Contains(b, `"aigcEmbedded":true`) {
		t.Fatalf("AIGC 应嵌入: %d %s", code, b)
	}
	if !strings.Contains(b, `"image":"data:image/png;base64,`) {
		t.Fatalf("回执图: %s", b)
	}
	// 回执字节回读校验：解 data URI → imgmeta.Read 应读出含租户前缀的 ProduceID
	i := strings.Index(b, "base64,")
	j := strings.Index(b[i:], `"`)
	raw, err := base64.StdEncoding.DecodeString(b[i+len("base64,") : i+j])
	if err != nil {
		t.Fatalf("data URI 解码: %v", err)
	}
	meta := imgmeta.Read(raw, "image/png")
	if !strings.Contains(meta, `"ProduceID":"t1-image-`) || !strings.Contains(meta, `"Label":"1"`) {
		t.Fatalf("回读 AIGC 元数据: %q", meta)
	}
}
