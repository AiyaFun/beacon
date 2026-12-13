package studio

// 封面纯逻辑：对位 TS lib/cover/{specs,prompt}.ts 的可迁面。
// 出图引擎（llm/image 的图像生成）依赖外部，未迁——本文件只到「提示词与
// 文案整形」为止，引擎以 CoverEngine 接口隔离（见文末闸门）。

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

// 硬上限（对位 rules.ts）。
const (
	CoverTitleHardMax    = 24
	CoverSubtitleHardMax = 20
	CoverExtraHardMax    = 300
)

// CoverCopy 是版式文案口径（对位 CoverSpec.copy）。
type CoverCopy struct {
	Persona     string
	TitleMax    int
	SubTitleMax int
	Note        string
}

// CoverSpec 对位 specs.CoverSpec（数据逐字移植）。
type CoverSpec struct {
	Key, Label, Ratio, Size, FileStem, Hint string
	Aspect                                  float64
	Copy                                    CoverCopy
}

var CoverSpecs = []CoverSpec{
	{Key: "xhs-3-4", Label: "小红书 3:4", Ratio: "3:4", Aspect: 3.0 / 4, Size: "1728x2304", FileStem: "小红书封面", Hint: "小红书笔记竖版封面",
		Copy: CoverCopy{Persona: "小红书封面文案策划（3:4 竖版笔记封面，在信息流里被拇指快速扫过）", TitleMax: 14, SubTitleMax: 12, Note: "口语、有信息量或悬念，像一个真人在跟你说话；别用书面语和标语腔。"}},
	{Key: "shipinhao-6-7", Label: "视频号 6:7", Ratio: "6:7", Aspect: 6.0 / 7, Size: "1920x2240", FileStem: "视频号封面", Hint: "微信视频号竖版封面",
		Copy: CoverCopy{Persona: "微信视频号封面文案策划（6:7 竖版，读者多是微信熟人关系链里的人）", TitleMax: 14, SubTitleMax: 10, Note: "比小红书稳一点：可以有情绪但别夸张，熟人看到浮夸标题会划走。"}},
	{Key: "douyin-9-16", Label: "抖音 9:16", Ratio: "9:16", Aspect: 9.0 / 16, Size: "1440x2560", FileStem: "抖音封面", Hint: "抖音 / TikTok 竖版视频封面",
		Copy: CoverCopy{Persona: "抖音 / TikTok 视频封面文案策划（9:16 满屏竖版，观众划到就是零点几秒）", TitleMax: 12, SubTitleMax: 8, Note: "第一眼就要有钩子：冲突、反常识、或一个具体到不像话的数字。字越少越好。"}},
	{Key: "bilibili-16-10", Label: "B站 16:10", Ratio: "16:10", Aspect: 16.0 / 10, Size: "2560x1600", FileStem: "B站封面", Hint: "B站横版视频封面",
		Copy: CoverCopy{Persona: "B站视频封面文案策划（16:10 横版，观众吃「内容含量」和梗，反感标题党）", TitleMax: 16, SubTitleMax: 12, Note: "把「这期到底讲了什么」说清楚，可以带梗但不要空喊；虚张声势在这里掉粉。"}},
	{Key: "wechat-235-1", Label: "公众号 2.35:1", Ratio: "2.35:1", Aspect: 2.35, Size: "3008x1280", FileStem: "公众号封面", Hint: "公众号头条横版封面",
		Copy: CoverCopy{Persona: "微信公众号头条封面文案策划（2.35:1 扁横版，是文章头图不是短视频封面）", TitleMax: 16, SubTitleMax: 0, Note: "语气偏正式，信息优先于悬念；这个版式太扁，副标题会挤成一条线，所以不要副标题。"}},
	{Key: "wide-16-9", Label: "横版 16:9", Ratio: "16:9", Aspect: 16.0 / 9, Size: "2560x1440", FileStem: "横版封面", Hint: "YouTube / X 等横版封面",
		Copy: CoverCopy{Persona: "X（推特）/ YouTube 横版封面文案策划（16:9，在时间线和推荐位上只有指甲盖大小）", TitleMax: 10, SubTitleMax: 0, Note: "字要少而重，缩到很小也一眼读得完；用名词和数字，别用长句，也不要副标题。"}},
	{Key: "landscape-4-3", Label: "通用横版 4:3", Ratio: "4:3", Aspect: 4.0 / 3, Size: "2304x1728", FileStem: "横版封面", Hint: "通用横版",
		Copy: CoverCopy{Persona: "通用横版封面文案策划（4:3，不确定投放到哪个平台）", TitleMax: 14, SubTitleMax: 10, Note: "写得通用一点：说清楚是什么，别押某个平台特有的梗或调性。"}},
	{Key: "square-1-1", Label: "正方形 1:1", Ratio: "1:1", Aspect: 1, Size: "2048x2048", FileStem: "方形封面", Hint: "通用正方形 / 公众号次图",
		Copy: CoverCopy{Persona: "正方形封面文案策划（1:1，多用作公众号次图或通用配图）", TitleMax: 12, SubTitleMax: 8, Note: "次图往往和头条并排出现，别和头条抢，把这一条自己的重点说清楚就好。"}},
}

// CoverSpecFor 对位 coverSpec：查不到回第一档（小红书 3:4）。
func CoverSpecFor(key string) CoverSpec {
	for _, s := range CoverSpecs {
		if s.Key == key {
			return s
		}
	}
	return CoverSpecs[0]
}

// SpecForPlatform 对位 specForPlatform。
func SpecForPlatform(platform string) CoverSpec {
	switch platform {
	case "xiaohongshu":
		return CoverSpecFor("xhs-3-4")
	case "shipinhao":
		return CoverSpecFor("shipinhao-6-7")
	case "douyin", "tiktok":
		return CoverSpecFor("douyin-9-16")
	case "bilibili":
		return CoverSpecFor("bilibili-16-10")
	case "wechat":
		return CoverSpecFor("wechat-235-1")
	case "youtube", "x":
		return CoverSpecFor("wide-16-9")
	}
	return CoverSpecs[0]
}

var CoverFonts = []struct{ Key, Prompt string }{
	{"auto", ""},
	{"bold-hei", "标题用超粗黑体（类似思源黑体 Heavy），笔画粗壮、边缘干净、字形方正"},
	{"variety", "标题用综艺感的粗圆体，字形略胖、有弹性、带粗描边"},
	{"song", "标题用粗宋体（衬线体），笔画有粗细对比、稳重考究"},
	{"round", "标题用圆头黑体，笔画圆润、亲切柔和"},
	{"handwrite", "标题用自然的手写体，有笔触起伏、像马克笔或钢笔写的"},
	{"calligraphy", "标题用毛笔书法体，笔锋有力、墨迹感，但字形必须清晰可辨"},
}

// CoverStyles 内置 16 档封面风格表（对位 lib/cover/styles.ts）。
var CoverStyles = map[string][2]string{
	"editorial":   {"杂志编辑风", "高端时尚杂志封面构图，留白克制、版式精致、光影自然柔和、高级灰与暖白底色"},
	"bold-typo":   {"大字冲击风", "超大号醒目粗体字占视觉重心，高对比撞色背景，强信息抓取力"},
	"swiss-grid":  {"瑞士网格风", "极简现代主义网格排版，几何色块分割，秩序感与专业感极强"},
	"warm-film":   {"暖调胶片风", "柯达暖色调胶片质感，轻微颗粒、生活感实拍氛围，亲切真实"},
	"tech-neon":   {"科技霓虹风", "深色科技基底配冷蓝/电光紫微光线条，硬核数码与 AI 效率感"},
	"hand-drawn":  {"手绘插画风", "温暖细腻的手绘线条与水彩笔触，亲和力强，适合干货分享"},
	"paper-cut":   {"立体剪纸风", "多层彩色卡纸微立体投影，手工质感、层次分明"},
	"watercolor":  {"水彩晕染风", "清透水彩渐变与柔光晕染，轻盈治愈，适合情绪与生活方式内容"},
	"anime-cel":   {"二次元赛璐璐", "明快清晰的日系赛璐璐平涂上色，高饱和活力感"},
	"3d-clay":     {"3D 黏土风", "圆润可爱的 3D 软陶黏土材质，柔和漫反射光，高辨识度"},
	"isometric":   {"等距微缩风", "2.5D 等距轴测微缩场景，清晰展示工作流或工具架构"},
	"flat-vector": {"扁平矢量风", "干净利落的现代扁平矢量插画，色块明快、信息聚焦"},
	"collage":     {"复古拼贴风", "杂志剪报与贴纸感波普拼贴，有趣、有网感、视觉抓人"},
	"brutalist":   {"粗野主义风", "高对比黑黄/黑白粗边框与复古终端元素，鲜明态度与反差感"},
	"luxury-gold": {"黑金质感风", "深邃哑光黑底配香槟金细线与微光泽，稳重高端商业感"},
	"chalkboard":  {"黑板手写风", "深绿/深灰黑板肌理配粉笔简笔画与重点圈画，教学拆解感强"},
}

// CoverStyleFor 根据 styleKey 返回内置风格名与画面描述；未命中给通用高级杂志风兜底。
func CoverStyleFor(key string) (string, string) {
	if v, ok := CoverStyles[strings.TrimSpace(key)]; ok {
		return v[0], v[1]
	}
	return "现代编辑风", "干净高级的现代新媒体封面，主视觉突出、留白舒适、色彩协调"
}

// CoverFontPrompt 对位 coverFont：查不到回 auto（空）。
func CoverFontPrompt(key string) string {
	for _, f := range CoverFonts {
		if f.Key == key {
			return f.Prompt
		}
	}
	return ""
}

var CoverDecors = []struct{ Key, Prompt string }{
	{"stickers", "加少量贴纸元素（星星、闪电、感叹号）点缀"},
	{"underline", "关键词下方或周围加手绘下划线 / 椭圆圈划"},
	{"tape", "加胶带、便签纸这类手账元素"},
	{"arrow", "用一个手绘箭头指向主体或关键词"},
	{"frame", "给画面加一圈手绘或几何边框"},
}

// DecorPrompts 对位 decorPrompts：按表序输出命中的。
func DecorPrompts(keys []string) []string {
	set := map[string]bool{}
	for _, k := range keys {
		set[k] = true
	}
	out := []string{}
	for _, d := range CoverDecors {
		if set[d.Key] {
			out = append(out, d.Prompt)
		}
	}
	return out
}

var wsRun = regexp.MustCompile(`\s+`)

// CleanCoverText 对位 cleanCoverText：非字符串（此处以 any 承接）/去空白/压缩/截硬上限。
// 注：JS slice 按 UTF-16 码元，Go 按 rune 截断——中文场景等价，emoji 极端情形已在总标注声明。
func CleanCoverText(v any, max int) string {
	s, ok := v.(string)
	if !ok {
		return ""
	}
	s = wsRun.ReplaceAllString(strings.TrimSpace(s), " ")
	r := []rune(s)
	if len(r) > max {
		r = r[:max]
	}
	return string(r)
}

// CoverMeta 对位 CoverMeta。
type CoverMeta struct {
	MainTitle string
	SubTitle  string
	Palette   string
}

// OnImageText 对位 onImageText：会被画到图上、随封面发布的文字（红线闸检对象）。
func OnImageText(m CoverMeta) string {
	parts := []string{}
	if m.MainTitle != "" {
		parts = append(parts, m.MainTitle)
	}
	if m.SubTitle != "" {
		parts = append(parts, m.SubTitle)
	}
	return strings.Join(parts, " ")
}

// DeriveSystemPrompt 对位 deriveCoverMeta 的 system 提示构造（纯面）。
func DeriveSystemPrompt(spec CoverSpec) string {
	c := spec.Copy
	s := "你是" + c.Persona + "。只输出一个 JSON 对象，字段：" +
		"mainTitle（封面主标题，≤" + itoa(c.TitleMax) + "字），"
	if c.SubTitleMax > 0 {
		s += "subTitle（副标题或点缀短语，≤" + itoa(c.SubTitleMax) + "字，可为空字符串），"
	} else {
		s += "subTitle（这个版式不要副标题，固定给空字符串），"
	}
	s += "palette（配色倾向的一句话，可为空字符串）。" + c.Note + "不要解释、不要 markdown 代码块。"
	return s
}

// ShapeCoverMeta 对位 deriveCoverMeta 的结果整形：解析模型 JSON、硬上限、
// 版式不要副标题时出口再兜一道清零、主标题空回落草稿标题。
func ShapeCoverMeta(rawText, fallbackTitle string, spec CoverSpec) CoverMeta {
	var raw struct {
		MainTitle string `json:"mainTitle"`
		SubTitle  string `json:"subTitle"`
		Palette   string `json:"palette"`
	}
	_ = json.Unmarshal([]byte(llmStripFences(rawText)), &raw)
	c := spec.Copy
	main := CleanCoverText(raw.MainTitle, CoverTitleHardMax)
	if main == "" {
		main = CleanCoverText(strings.TrimSpace(fallbackTitle), CoverTitleHardMax)
	}
	sub := ""
	if c.SubTitleMax > 0 {
		lim := c.SubTitleMax
		if lim > CoverSubtitleHardMax {
			lim = CoverSubtitleHardMax
		}
		sub = CleanCoverText(raw.SubTitle, lim)
	}
	return CoverMeta{MainTitle: main, SubTitle: sub, Palette: CleanCoverText(raw.Palette, 60)}
}

// BuildCoverPromptInput 对位 BuildCoverPromptInput（style 描述由调用方注入，
// COVER_STYLES 长表未迁；给了 customStyle 时顶替内置风格段，与 TS 一致）。
type BuildCoverPromptInput struct {
	Meta            CoverMeta
	Spec            CoverSpec
	StyleName       string // 内置风格名（customStyle 为 nil 时用）
	StyleDesc       string // styleDescription(style) 的结果
	CustomStyleName string
	CustomStyleDesc string
	FontKey         string
	Decors          []string
	Extra           string
	SubjectCount    int
	BackgroundCount int
	HasReference    bool // 兼容旧调用：任意参考图 → 主体保真
	Textless        bool
}

// BuildCoverPrompt 对位 buildCoverPrompt（逐行同文理）。
func BuildCoverPrompt(in BuildCoverPromptInput) string {
	spec := in.Spec
	label := spec.Label
	if i := strings.Index(label, " "); i >= 0 {
		label = label[:i]
	}
	lines := []string{"制作一张" + label + "封面图，比例 " + spec.Ratio + "，画面高级、抓眼、信息层级分明。"}
	if in.CustomStyleName != "" || in.CustomStyleDesc != "" {
		lines = append(lines, "【风格】"+in.CustomStyleName, in.CustomStyleDesc)
	} else {
		lines = append(lines, "【风格】"+in.StyleName, in.StyleDesc)
	}
	if in.Meta.Palette != "" {
		lines = append(lines, "【配色倾向】"+in.Meta.Palette)
	}
	if in.Textless {
		lines = append(lines, "【文字】这一版**不要在图上写任何文字**；在画面上半部预留一块干净、对比得当的区域，方便后期叠加标题。")
	} else {
		lines = append(lines, "【主标题】"+in.Meta.MainTitle+"（最大最醒目，位于视觉中心偏上，一眼能读到）")
		if in.Meta.SubTitle != "" {
			lines = append(lines, "【副标题】"+in.Meta.SubTitle+"（比主标题小，作为补充或点缀）")
		}
		if fp := CoverFontPrompt(in.FontKey); fp != "" {
			lines = append(lines, "【字体倾向】"+fp)
		}
		lines = append(lines, "【文字要求】所有文字用简体中文；字形清晰、笔画完整、**无错字无多余乱码**；主副标题层级分明；文字与背景对比充分、易读；文字不贴边、不被裁切。")
	}
	if decors := DecorPrompts(in.Decors); len(decors) > 0 {
		lines = append(lines, "【装饰】"+strings.Join(decors, "；")+"。装饰只做点缀，不抢主体与文字。")
	}
	lines = append(lines, "【布局】构图简洁，信息不堆砌；四周留足安全边距；主体与文字互不遮挡。")
	subject := in.SubjectCount
	if subject == 0 && in.HasReference {
		subject = 1
	}
	if subject > 0 {
		lines = append(lines, "【主体保真】参考图中的第一张是主体（人物/产品）：必须**保留其相貌、发型、服装与关键特征**，只更换背景与排版风格，不改变主体身份、不换脸、不改变体型。")
	}
	if in.BackgroundCount > 0 {
		lines = append(lines, "【背景取材】其余 "+itoa(in.BackgroundCount)+" 张参考图是背景/氛围：从中选取或融合场景与色调作为画面背景，过渡自然、不生硬拼贴；主体优先，背景不喧宾夺主。")
	}
	if extra := CleanCoverText(in.Extra, CoverExtraHardMax); extra != "" {
		lines = append(lines, "【补充要求】"+extra)
	}
	lines = append(lines, "【禁止】不要二维码；不要与主题无关的杂乱元素；不要残缺或重叠到无法辨认的文字。")
	return strings.Join(lines, "\n")
}

// CheckReferenceList 对位 run.ts 的参考图校验（格式/单张大小/张数）。
var ErrReference = errors.New("cover: invalid reference image")

var dataImagePrefixRe = regexp.MustCompile(`(?i)^data:image/(png|jpe?g|webp);base64,`)

func CheckReferenceList(list []string, max int, label string, maxBytes int) ([]string, error) {
	arr := []string{}
	for _, s := range list {
		if s != "" {
			arr = append(arr, s)
		}
	}
	if len(arr) > max {
		return nil, &RefError{Msg: label + "最多 " + itoa(max) + " 张"}
	}
	maxLen := (maxBytes*4)/3 + 64 + 2 // 对位 TS Math.ceil(bytes*4/3)+64，整数近似
	for _, uri := range arr {
		if !dataImagePrefixRe.MatchString(uri) {
			return nil, &RefError{Msg: label + "只支持 PNG / JPEG / WebP 图片"}
		}
		if len(uri) > maxLen {
			return nil, &RefError{Msg: label + "单张超过 " + itoa(maxBytes/1024/1024) + "MB，先压一下再传"}
		}
	}
	return arr, nil
}

// RefError 是参考图校验的用户可读错误。
type RefError struct{ Msg string }

func (e *RefError) Error() string { return e.Msg }

// CoverEngine 出图引擎闸门：真实图像生成（lib/llm/image）未迁。
type CoverEngine interface {
	Generate(ctx context.Context, prompt string, spec CoverSpec) ([]byte, string, error)
}

var ErrCoverNotMigrated = errors.New("cover: image engine not migrated")
