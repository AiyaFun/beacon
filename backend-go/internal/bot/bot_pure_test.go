package bot

import (
	"strings"
	"testing"
)

func TestIntentPhrases(t *testing.T) {
	cases := map[string]string{
		"今天热点": "hot", "看看热榜": "hot", "热点": "hot", "给我今天的选题": "brief", "晨报": "brief",
		"我的账号最近怎么样": "analyze", "看看竞对最近有什么作品": "competitor",
		"有哪些智能体": "agent", "帮我优化一下": "ingest", // 不在短语表（要走执行/LLM 层）
		"秋季穿搭热点盘点": "", // 含「热点」的选题标题绝不能被劫持成查热榜
	}
	for text, want := range cases {
		got := MatchPhrase(text)
		if want == "" {
			if got != nil {
				t.Fatalf("%q 不应命中短语，得 %+v", text, got)
			}
			continue
		}
		if want == "ingest" {
			if got != nil {
				t.Fatalf("%q 短语层应放行，得 %+v", text, got)
			}
			continue
		}
		if got == nil || got.Cmd != want {
			t.Fatalf("%q 得 %+v want %s", text, got, want)
		}
	}
	if got := MatchAgentSwitch("换成 口播小助手"); got != "口播小助手" {
		t.Fatalf("agent switch: %q", got)
	}
	// 「用 3 个字概括」会给出候选，真伪由 router 拿已装智能体查（查不到照常往下走，同 TS）
	if got := MatchAgentSwitch("用 3 个字概括"); got != "3 个字概括" {
		t.Fatalf("候选: %q", got)
	}
	if got := MatchAgentSwitch("用 X"); got != "" {
		t.Fatalf("单字名不应候选: %q", got)
	}
	if !LooksLikeChat("我这条为什么没火？") || LooksLikeChat("为什么年轻人不买房了") {
		t.Fatal("looksLikeChat 人称判定")
	}
	if !ClassifyDeterministic("帮我写一篇秋季穿搭笔记", true).valid() {
		t.Fatal("canRun 时派活应判 run")
	}
	if got := ClassifyDeterministic("帮我写一篇秋季穿搭笔记", false); got == nil || got.Cmd != "chat" {
		t.Fatalf("未开派任务应退 chat（帮我开场）: %+v", got)
	}
}

func (i *Intent) valid() bool { return i != nil && i.Cmd == "run" }

func TestShapeLLMIntent(t *testing.T) {
	if got := ShapeLLMIntent("hot", "", 0.5, true); got.Cmd != "ingest" {
		t.Fatalf("低置信应 ingest: %+v", got)
	}
	if got := ShapeLLMIntent("run", "", 0.9, false); got.Cmd != "chat" {
		t.Fatalf("未开派任务 run 应退 chat: %+v", got)
	}
	if got := ShapeLLMIntent("topic", "", 0.9, true); got.Cmd != "ingest" {
		t.Fatalf("topic 无 arg 应 ingest: %+v", got)
	}
	if got := ShapeLLMIntent("analyze", "", 0.9, true); got.Cmd != "analyze" {
		t.Fatalf("analyze arg 可空: %+v", got)
	}
	if got := ShapeLLMIntent("bogus", "", 0.99, true); got.Cmd != "ingest" {
		t.Fatalf("非法 cmd 应 ingest: %+v", got)
	}
}

func TestActionable(t *testing.T) {
	if !LooksActionable("帮我写一篇秋季穿搭笔记") {
		t.Fatal("委派+动作应判 actionable")
	}
	if LooksActionable("发布之前要注意什么") {
		t.Fatal("咨询句不应判 actionable")
	}
	if !WantsExecution("给我今天的选题") {
		t.Fatal("查数据句应 wantsExecution")
	}
	if WantsExecution("我的选题怎么没了") {
		t.Fatal("疑问口吻不应 wantsExecution")
	}
}

func TestDecide(t *testing.T) {
	open := []string{"help"}
	// 空白名单 = 全开：/热点 是引擎命令
	d := Decide("/热点", nil, InboundContext{Provider: "feishu"})
	if d.Kind != "command" || d.Cmd != "hot" || !d.NeedsEngine {
		t.Fatalf("hot: %+v", d)
	}
	// 只开了 help：/热点 被拒且文案说清去哪开
	d = Decide("/热点", open, InboundContext{Provider: "feishu"})
	if d.Kind != "denied" || !strings.Contains(d.Reply, "没有开") {
		t.Fatalf("denied: %+v", d)
	}
	// 帮助永远可用且按白名单裁剪
	d = Decide("/帮助", open, InboundContext{Provider: "feishu"})
	if d.Kind != "help" || strings.Contains(d.Reply, "/热点") {
		t.Fatalf("help 裁剪: %+v", d)
	}
	// 对外渠道登录一律不响应（纯安全回复，不进引擎）
	d = Decide("登录", nil, InboundContext{Provider: "wechat_kf", SenderID: "ext1"})
	if d.Kind != "auth" || d.NeedsEngine || !strings.Contains(d.Reply, "不支持登录") {
		t.Fatalf("external auth: %+v", d)
	}
	// 群里登录只提醒私聊
	d = Decide("登录", nil, InboundContext{Provider: "feishu", SenderID: "u1", IsGroup: true, GroupKnown: true})
	if !strings.Contains(d.Reply, "私聊我") {
		t.Fatalf("group auth: %+v", d)
	}
	// 普通文本全开 → ingest 兜底（引擎落库）
	d = Decide("秋季穿搭的三种打开方式", nil, InboundContext{Provider: "feishu"})
	if d.Kind != "ingest" || !d.NeedsEngine {
		t.Fatalf("ingest: %+v", d)
	}
	// topic 关了的普通文本 → denied（同 TS）
	d = Decide("一个新想法", open, InboundContext{Provider: "feishu"})
	if d.Kind != "denied" {
		t.Fatalf("topic denied: %+v", d)
	}
}

func TestSeenAndSerialize(t *testing.T) {
	s := NewSeenSet()
	if !s.MarkSeen("i1", "m1") || s.MarkSeen("i1", "m1") || !s.MarkSeen("i1", "m2") || !s.MarkSeen("i2", "m1") {
		t.Fatal("seen 去重")
	}
	for i := 0; i < 600; i++ {
		s.MarkSeen("i1", string(rune('a'+i%26))+string(rune('0'+i/26)))
	}
	km := NewKeyedMutex()
	unlock := km.Lock("k")
	unlock()
	unlock2 := km.Lock("k")
	unlock2()
}

func TestDMImageCheck(t *testing.T) {
	if c := DMImageCheck("feishu", "", 100, true, "app", ""); c.Unsupported == false {
		t.Fatal("无收图人应 unsupported")
	}
	if c := DMImageCheck("feishu", "u1", MaxBotImageBytes+1, true, "app", ""); c.OK || c.Unsupported {
		t.Fatal("超限应硬错误非 unsupported")
	}
	if c := DMImageCheck("feishu", "u1", 100, false, "app", ""); !c.Unsupported {
		t.Fatal("缺 secret 应 unsupported")
	}
	if c := DMImageCheck("feishu", "u1", 100, true, "app", ""); !c.OK {
		t.Fatal("配置齐应 OK")
	}
	if c := DMImageCheck("wechat", "u1", 100, true, "", ""); !c.Unsupported {
		t.Fatal("iLink 不在私聊发图名单")
	}
}
