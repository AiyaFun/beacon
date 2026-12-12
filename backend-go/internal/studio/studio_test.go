package studio

import (
	"strings"
	"testing"

	"iyunci.cn/beacon/internal/llm"
)

func TestPlanBlockAndMessages(t *testing.T) {
	topic := DraftTopic{Title: "t", Angle: "只讲成本", AngleShape: "清单型", Evidence: "自家数据 3 条", WindowHint: "本周热点"}
	pb := BuildPlanBlock(topic, []BattleRef{{Title: "竞品A", Platform: "douyin", Views: 23456}})
	for _, want := range []string{"切入角（唯一主线", "答案结构：清单型——必须给出条目数", "已知事实", "时间窗口：本周热点", "《竞品A》（抖音 · 2.3万 播放）"} {
		if !strings.Contains(pb, want) {
			t.Fatalf("planBlock 缺 %q:\n%s", want, pb)
		}
	}
	if BuildPlanBlock(DraftTopic{}, nil) != "" {
		t.Fatal("空选题应无方案块")
	}
	if NormalizeAngleShape("Comparison") != "comparison" || NormalizeAngleShape("other") != "" || NormalizeAngleShape(" 判断型 ") != "judgment" {
		t.Fatal("normalizeAngleShape 口径错")
	}
	if ResolvePlatform("wechat", "douyin", nil) != "wechat" || ResolvePlatform("", "", []string{"x"}) != "x" || ResolvePlatform("", "", nil) != "douyin" {
		t.Fatal("平台优先级错")
	}
	target := DraftTarget{DraftID: "d1", TopicTitle: "标题", Platform: "xiaohongshu", Topic: &DraftTopic{AngleShape: "list"}}
	msgs, temp := BuildDraftMessages(target, DraftContext{PlanText: pb}, "【格式块】", "正文 300-800 字", "【禁用词】x")
	if temp != 0.8 || len(msgs) != 2 {
		t.Fatalf("messages: %v %v", temp, len(msgs))
	}
	if !strings.Contains(msgs[0].Content, "为「小红书」平台写") || !strings.Contains(msgs[0].Content, "【账号人设】") || !strings.Contains(msgs[0].Content, DraftHygieneBlock) {
		t.Fatalf("system 拼装:\n%s", msgs[0].Content)
	}
	if !strings.Contains(msgs[1].Content, "答案结构：清单型") || !strings.Contains(msgs[1].Content, "本篇硬指标：正文 300-800 字") {
		t.Fatalf("user 拼装:\n%s", msgs[1].Content)
	}
	if NextSeq(0, false) != 1 || NextSeq(2, true) != 3 || PersistDiffText("", "选题", 1, false) != "AI 生成的首版初稿" ||
		PersistDiffText("", "选题", 3, true) != "AI 基于选题「选题」重新生成一版初稿（第3版）" {
		t.Fatal("落库契约口径错")
	}
	_ = llm.PersonaCard{}
}

func TestCoverPureLogic(t *testing.T) {
	if CoverSpecFor("nope").Key != "xhs-3-4" || SpecForPlatform("wechat").Key != "wechat-235-1" || SpecForPlatform("").Key != "xhs-3-4" {
		t.Fatal("spec 回落错")
	}
	meta := ShapeCoverMeta("```json\n{\"mainTitle\":\"超长超长超长超长超长超长超长超长超长超长超长超长超长标题\",\"subTitle\":\"不该出现\",\"palette\":\"暖色\"}\n```", "草稿标题", CoverSpecFor("wechat-235-1"))
	if meta.SubTitle != "" {
		t.Fatalf("扁版式副标题出口兜底清零: %+v", meta)
	}
	if len([]rune(meta.MainTitle)) != CoverTitleHardMax {
		t.Fatalf("主标题硬上限: %q", meta.MainTitle)
	}
	meta2 := ShapeCoverMeta("not json", "草稿标题兜底", CoverSpecFor("xhs-3-4"))
	if meta2.MainTitle != "草稿标题兜底" {
		t.Fatalf("解析失败回落草稿标题: %+v", meta2)
	}
	if OnImageText(CoverMeta{MainTitle: "主", SubTitle: "副"}) != "主 副" {
		t.Fatal("onImageText 错")
	}
	p := BuildCoverPrompt(BuildCoverPromptInput{
		Meta: CoverMeta{MainTitle: "主标题", SubTitle: "副", Palette: "莫兰迪"},
		Spec: CoverSpecFor("xhs-3-4"), StyleName: "极简", StyleDesc: "【布局】留白",
		FontKey: "bold-hei", Decors: []string{"frame", "nope"}, Extra: "  多  备注 ",
		SubjectCount: 1, BackgroundCount: 2,
	})
	for _, want := range []string{"制作一张小红书封面图，比例 3:4", "【配色倾向】莫兰迪", "【主标题】主标题", "【字体倾向】标题用超粗黑体", "【装饰】给画面加一圈手绘或几何边框", "【主体保真】", "其余 2 张参考图", "【补充要求】多 备注", "【禁止】不要二维码"} {
		if !strings.Contains(p, want) {
			t.Fatalf("coverPrompt 缺 %q:\n%s", want, p)
		}
	}
	p2 := BuildCoverPrompt(BuildCoverPromptInput{Meta: CoverMeta{MainTitle: "x"}, Spec: CoverSpecFor("xhs-3-4"), Textless: true})
	if !strings.Contains(p2, "不要在图上写任何文字") || strings.Contains(p2, "【主标题】") {
		t.Fatalf("textless 版:\n%s", p2)
	}
	if _, err := CheckReferenceList([]string{"data:image/png;base64,AAA", "x"}, 3, "参考图", 1024*1024); err == nil {
		t.Fatal("参考图格式应拒")
	}
	sys := DeriveSystemPrompt(CoverSpecFor("wide-16-9"))
	if !strings.Contains(sys, "固定给空字符串") || !strings.Contains(sys, "mainTitle（封面主标题，≤10字）") {
		t.Fatalf("derive system: %s", sys)
	}
}

func TestVideoPureLogic(t *testing.T) {
	if err := CheckVideoURL("https://www.douyin.com/video/123"); err == nil || !strings.Contains(err.Error(), "抖音的作品页链接") {
		t.Fatalf("抖音作品页应挡: %v", err)
	}
	if err := CheckVideoURL("https://cdn.example.com/a.mp4?sig=1"); err != nil {
		t.Fatalf("直链放行: %v", err)
	}
	if err := CheckVideoURL("ftp://x/a.mp4"); err == nil {
		t.Fatal("非 http 应拒")
	}
	if PickChannel(false, false, "短", 0) != "" || PickChannel(false, false, "", 2) != "text" || PickChannel(true, false, "", 0) != "video" {
		t.Fatal("pickChannel 口径错")
	}
	tr := NormalizeTranscript([]TranscriptLine{{At: 65, Text: "  b  x "}, {At: -1, Text: "丢"}, {At: 5, Text: "a"}, {At: 9, Text: " "}})
	if len(tr) != 2 || tr[0].At != 5 || tr[1].Text != "b x" {
		t.Fatalf("normalizeTranscript: %+v", tr)
	}
	if !strings.Contains(BasisOf("video", true), "另有平台字幕轨") || strings.Contains(ChannelBasis["video"], "口播 +") {
		t.Fatal("basis 口径错")
	}
	if s, _ := TextCarrierState("https://www.youtube.com/@chan", true, false); s != "unknown" {
		t.Fatalf("频道页不是视频页应 unknown: %s", s)
	}
	if s, p := TextCarrierState("https://www.youtube.com/watch?v=1", true, false); s != "missing" || p != "YouTube" {
		t.Fatalf("查过且空应 missing: %s %s", s, p)
	}
	if s, _ := TextCarrierState("https://www.youtube.com/watch?v=1", false, false); s != "unknown" {
		t.Fatal("没查过应 unknown（不许反推）")
	}
}
