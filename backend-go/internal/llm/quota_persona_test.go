package llm

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestTierForMatrix(t *testing.T) {
	cases := []struct {
		plan, source string
		daily        int
	}{
		{"free", "platform", 30}, {"trial", "platform", 200}, {"personal", "platform", 200},
		{"byok", "platform", 30}, {"enterprise", "platform", 5000}, {"team已下线", "platform", 30},
		{"free", "byok", 30}, {"personal", "byok", 5000}, {"未知", "byok", 30},
	}
	for _, c := range cases {
		if got := TierFor(c.plan, c.source).Daily; got != c.daily {
			t.Fatalf("TierFor(%s,%s)=%d want %d", c.plan, c.source, got, c.daily)
		}
	}
}

func TestQuotaGateDailyExceededAndRelease(t *testing.T) {
	g := &QuotaGate{Enabled: true, Counter: NewMemoryCounter(),
		PlanOf: func(string) string { return "free" },
		Now:    func() time.Time { return time.Date(2026, 10, 18, 10, 0, 0, 0, beijing) },
		LedgerCount: func(tenantID, source string, since time.Time) (int, error) {
			if since.Day() == 1 {
				return 0, nil // 月额度充足，专测日度闸与月度归还
			}
			return 29, nil // 日已用 29/30
		}}
	if err := g.Assert("t1", "platform"); err != nil {
		t.Fatalf("第 30 次应放行: %v", err)
	}
	err := g.Assert("t1", "platform")
	var qe *QuotaExceededError
	if !errors.As(err, &qe) || qe.Scope != "daily" {
		t.Fatalf("第 31 次日度拦: %v", err)
	}
	// 日度被拦时月度名额已还：再 Assert 仍卡日度而非月度（月泄漏会先撞月度）
	err = g.Assert("t1", "platform")
	if !errors.As(err, &qe) || qe.Scope != "daily" {
		t.Fatalf("月度名额泄漏检查: %v", err)
	}
	g.Release("t1", "platform")
	if err := g.Assert("t1", "platform"); err != nil {
		t.Fatalf("release 后应可再用: %v", err)
	}
	if err := (&QuotaGate{Enabled: false, Counter: NewMemoryCounter()}).Assert("t1", "platform"); err != nil {
		t.Fatal("未启用恒放行")
	}
	if err := g.Assert("", "platform"); err != nil {
		t.Fatal("系统级调用（tenant 空）跳过")
	}
}

func TestPersonaPureLogic(t *testing.T) {
	p := ReadPersona(`{"identity":"宝妈博主","canDo":["清单"]}`)
	if p.Identity != "宝妈博主" || p.CantDo == nil || p.Platforms == nil {
		t.Fatalf("readPersona 合并空人设: %+v", p)
	}
	if got := ReadPersona(`not json`); got.CanDo == nil || !IsPersonaBlank(got) {
		t.Fatalf("非法 JSON 回空人设: %+v", got)
	}
	if got := ReadPersona(`[1,2]`); !IsPersonaBlank(got) {
		t.Fatal("数组回空人设")
	}
	block := PersonaPromptBlock(p)
	if !strings.Contains(block, "身份：宝妈博主") || !strings.Contains(block, "不能做：（未定义）") {
		t.Fatalf("promptBlock: %q", block)
	}
	full := PersonaCard{Identity: "a", Audience: "b", ValueProp: "c", Tone: "d", Niche: "e", CanDo: []string{"x"}, CantDo: []string{"y"}, Platforms: []string{"z"}}
	if PersonaCompleteness(full) != 100 || PersonaCompleteness(EmptyPersona()) != 0 {
		t.Fatal("completeness 口径错")
	}
	if MemoryContextBlock(nil) != "" {
		t.Fatal("无记忆行应空")
	}
	mb := MemoryContextBlock([]string{"[偏好记忆 · 上月] 喜欢清单体"})
	if !strings.Contains(mb, "不许出现尖括号占位符") || !strings.Contains(mb, "不改变本次任务原有的输出格式") || strings.Contains(mb, "JSON") {
		t.Fatalf("记忆块约束文案（含不点名格式）: %q", mb)
	}
}
