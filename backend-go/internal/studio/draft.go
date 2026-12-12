// Package studio 是创作工坊的纯逻辑层：对位 TS lib/studio/draft-core.ts 中
// 不依赖 DB/LLM 的部分（提示构造、方案块、平台优先级、落库契约）。
// DB 定位（resolveDraftTarget 的查/建草稿）与上下文装载（loadDraftContext）
// 仍走 store/调用方；出图与视频真分析在 cover.go / video.go 以接口隔离标闸门。
package studio

import (
	"fmt"
	"strings"

	"iyunci.cn/beacon/internal/llm"
)

// PlatformName 对位 constants.platformName 的中文名子集（查不到原样回 key）。
func PlatformName(key string) string {
	switch key {
	case "douyin":
		return "抖音"
	case "xiaohongshu":
		return "小红书"
	case "wechat":
		return "公众号"
	case "bilibili":
		return "B站"
	case "shipinhao":
		return "视频号"
	case "x":
		return "X"
	case "youtube":
		return "YouTube"
	case "tiktok":
		return "TikTok"
	case "kuaishou":
		return "快手"
	case "weibo":
		return "微博"
	case "zhihu":
		return "知乎"
	case "toutiao":
		return "头条"
	case "multi":
		return "多平台"
	}
	return key
}

// PlatformStyle 对位 draft-core.PLATFORM_STYLE（逐字）。
var PlatformStyle = map[string]string{
	"douyin":      "短视频口播稿：开头3秒强钩子，口语化短句，节奏快，结尾引导互动（点赞/关注）。",
	"xiaohongshu": "小红书图文：标题带emoji与数字，正文分点、真实体验感，穿插关键词标签，结尾抛话题。",
	"wechat":      "公众号文章：观点清晰、逻辑分层、金句收尾，适合深度阅读，保留专业度。",
	"bilibili":    "中长视频脚本：有信息增量与人格化叙述，分章节推进，适度玩梗但不失干货。",
	"shipinhao":   "视频号口播稿：开头点明「对谁有用」，说人话不玩梗，观点完整可被转述——内容主要靠熟人转发扩散，要写成「值得转给朋友看」的样子；时长 1-3 分钟。",
	"x":           "推文体：一句话说清核心观点，凝练犀利，可拆成 thread，去除冗余修饰。",
	"youtube":     "长视频脚本：清晰的 intro-body-outro 结构，强调价值主张，引导订阅。",
	"tiktok":      "英文短视频口播稿：1 秒内给视觉钩子，句子短、主谓宾直给（观众多为非母语），全程不留可跳过的空段；结尾给一句让人想转发的话，而不是「点个关注」。",
}

// DraftHygieneBlock 对位 DRAFT_HYGIENE_BLOCK（逐字）。
const DraftHygieneBlock = "【怎么写才不像机器】\n" +
	"- 不要按「开头钩子 → 分点小标题 → 总结 → 互动提问」的模板铺排，也不要给每段配一个 emoji 或【栏目名】；要点顺着说，像一个人在讲一件事\n" +
	"- 素材库和已知事实里没有的亲身经历、数字、身份，一个都不要编：没有「我亲自试过」的记录就不要写「我亲自试过」，宁可少一段\n" +
	"- 第一句就进正题：不要「最近发现了」「今天来聊聊」「大家好」这类起手式\n" +
	"- 结尾要么是一句立得住的判断，要么是一个具体到能回答的问题；不要「总结」「那么问题来了」「欢迎在评论区留言」\n" +
	"- 除非上面的平台格式明确允许，不用小标题、不用 markdown（#、**、---）、不用【】\n" +
	"- 不用「首先/其次/最后」「一方面/另一方面」这类路标词；不用「不仅…而且」「不是…而是」「既…又」这类对仗——密集对仗是读者最先认出 AI 的地方\n" +
	"- 写具体：一个真场景、一个有名字的东西、一个只来自方案或素材的数字，胜过三句概括；允许有立场、允许说「我不太确定」、允许一句题外话\n" +
	"- 句子可以不完整，段落长短不齐，关键的一句可以单独成段；不要每段都是三四句、每句都是二十来字"

// 答案结构（对位 topic/scoring 的 ANGLE_SHAPES/LABELS/RULES）。
var AngleShapes = []string{"definition", "comparison", "list", "process", "judgment"}

var AngleShapeLabels = map[string]string{
	"definition": "定义型", "comparison": "对比型", "list": "清单型", "process": "流程型", "judgment": "判断型",
}

var AngleShapeRules = map[string]string{
	"definition": "必须划出边界——它是什么，更要说清它不是什么",
	"comparison": "必须点名对比的双方/多方，并给出至少两个对比维度（成本、门槛、适用人群……）",
	"list":       "必须给出条目数，并说清这些条目的并列口径（按什么切分、彼此为什么不重叠）",
	"process":    "必须给出步骤边界——从哪一步开始、到哪一步为止、中间大致几步",
	"judgment":   "必须给出结论方向（该/不该、值/不值）和支撑它的判据，不许骑墙",
}

// NormalizeAngleShape 对位 normalizeAngleShape：中英都认，认不出回 ""（绝不落默认形状）。
func NormalizeAngleShape(raw string) string {
	trimmed := strings.TrimSpace(raw)
	lower := strings.ToLower(trimmed)
	for _, s := range AngleShapes {
		if s == lower || AngleShapeLabels[s] == trimmed {
			return s
		}
	}
	return ""
}

// FormatViews 对位 battlecard.formatViews。
func FormatViews(n int) string {
	if n >= 10000 {
		return fmt.Sprintf("%.1f万", float64(n)/10000)
	}
	return fmt.Sprintf("%d", n)
}

// DraftTopic 对位 draft-core.DraftTopic。
type DraftTopic struct {
	ID, Title, Angle, AngleShape, Rationale, Evidence, WindowHint, Scores, SourceType, SourceRef string
}

// BattleRef 对位 BattleReference 的计划块用子集。
type BattleRef struct {
	Title, Platform string
	Views           int
}

// BuildPlanBlock 对位 buildPlanBlock（逐行同文理）。
func BuildPlanBlock(topic DraftTopic, references []BattleRef) string {
	shape := NormalizeAngleShape(topic.AngleShape)
	lines := []string{"【这条选题的方案（选题中心已经定了，照它写，别另起炉灶）】"}
	if strings.TrimSpace(topic.Angle) != "" {
		lines = append(lines, "- 切入角（唯一主线，不要写成面面俱到的综述）："+strings.TrimSpace(topic.Angle))
	}
	if shape != "" {
		lines = append(lines, "- 答案结构："+AngleShapeLabels[shape]+"——"+AngleShapeRules[shape])
	}
	if strings.TrimSpace(topic.Evidence) != "" {
		lines = append(lines, "- 已知事实（来自账号历史数据 / 热榜时间线 / 读者评论，不是推测；稿子里的事实只许来自这里和账号素材）："+strings.TrimSpace(topic.Evidence))
	}
	if strings.TrimSpace(topic.WindowHint) != "" {
		lines = append(lines, "- 时间窗口："+strings.TrimSpace(topic.WindowHint)+"（可以点出「就是现在」的意义，但别写具体日期）")
	}
	if strings.TrimSpace(topic.Rationale) != "" {
		lines = append(lines, "- 为什么值得做："+strings.TrimSpace(topic.Rationale))
	}
	if len(references) > 0 {
		refs := references
		if len(refs) > 3 {
			refs = refs[:3]
		}
		parts := make([]string, 0, len(refs))
		for _, r := range refs {
			s := "《" + r.Title + "》（" + PlatformName(r.Platform)
			if r.Views > 0 {
				s += " · " + FormatViews(r.Views) + " 播放"
			}
			s += "）"
			parts = append(parts, s)
		}
		lines = append(lines, "- 同题参考（订阅竞对近 30 天做过的；只用来避开同质化、找到他们没说的那一层，不许照抄）："+strings.Join(parts, "；"))
	}
	if len(lines) > 1 {
		return strings.Join(lines, "\n")
	}
	return ""
}

// ResolvePlatform 对位 resolveDraftTarget 的平台取值顺序：
// 已有草稿 > 调用方指定 > 人设主战平台 > douyin（已有草稿平台不可被覆盖）。
func ResolvePlatform(draftPlatform, inputPlatform string, personaPlatforms []string) string {
	if draftPlatform != "" {
		return draftPlatform
	}
	if inputPlatform != "" {
		return inputPlatform
	}
	if len(personaPlatforms) > 0 && personaPlatforms[0] != "" {
		return personaPlatforms[0]
	}
	return "douyin"
}

// DraftTarget 对位 draft-core.DraftTarget 的纯数据面。
type DraftTarget struct {
	DraftID, TopicTitle, TopicAngle, Platform string
	Topic                                     *DraftTopic
	Persona                                   llm.PersonaCard
}

// DraftContext 对位 DraftContext（文本已装好，装载过程依赖 DB/记忆，未迁）。
type DraftContext struct {
	AccountText, SelectionText, PlanText string
}

// BuildDraftMessages 对位 buildDraftMessages：拼装顺序、过滤空块、"\n\n" 连接、
// temperature 0.8 逐条同口径。platformFormatBlock/hardSpec/aiFlavorBan 由调用方
// 注入（platform-format 数据表与禁用词表未迁，注入为空时按 TS filter(Boolean) 略过）。
func BuildDraftMessages(target DraftTarget, ctx DraftContext, platformFormatBlock, hardSpec, aiFlavorBan string) ([]llm.Message, float64) {
	var shape string
	if target.Topic != nil {
		shape = NormalizeAngleShape(target.Topic.AngleShape)
	}
	sysParts := []string{
		"你是账号的内容创作助手，为「" + PlatformName(target.Platform) + "」平台写一篇能直接发出去的初稿。",
		llm.PersonaPromptBlock(target.Persona),
		ctx.AccountText,
		ctx.SelectionText,
		ctx.PlanText,
		platformFormatBlock,
		aiFlavorBan,
		DraftHygieneBlock,
		"要求：贴合人设与目标平台，优先复用素材库里的真实经历与被验证的擅长方向增强差异化；方案里的切入角是唯一主线。只输出正文，不要解释、不要附标题以外的任何标签。",
		"语感要求：句子长短要有起伏，不要句句工整、段段等长；该说人话的地方就说半句话。",
	}
	nonEmpty := make([]string, 0, len(sysParts))
	for _, p := range sysParts {
		if strings.TrimSpace(p) != "" {
			nonEmpty = append(nonEmpty, p)
		}
	}
	angle := target.TopicAngle
	if angle == "" {
		angle = "（自行确定）"
	}
	userParts := []string{"选题：" + target.TopicTitle, "差异化切入角：" + angle}
	if shape != "" {
		userParts = append(userParts, "答案结构："+AngleShapeLabels[shape])
	}
	if hardSpec != "" {
		userParts = append(userParts, "本篇硬指标："+hardSpec)
	}
	return []llm.Message{
		{Role: "system", Content: strings.Join(nonEmpty, "\n\n")},
		{Role: "user", Content: strings.Join(userParts, "\n")},
	}, 0.8
}

// NextSeq 与 PersistDiffText 对位 persistDraftVersion 的落库契约纯面：
// seq = 上一版 +1（无上一版为 1）；diffFromPrev 缺省文案逐字。
func NextSeq(lastSeq int, hasLast bool) int {
	if !hasLast {
		return 1
	}
	return lastSeq + 1
}

func PersistDiffText(label, topicTitle string, seq int, hasLast bool) string {
	if label != "" {
		return label
	}
	if hasLast {
		return fmt.Sprintf("AI 基于选题「%s」重新生成一版初稿（第%d版）", topicTitle, seq)
	}
	return "AI 生成的首版初稿"
}
