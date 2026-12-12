package studio

// 视频分析纯逻辑：对位 TS lib/video/analyze.ts 的可迁面（URL 闸、选档、
// 字幕清洗、依据文案、文本载体三档）。方舟真分析（llmVideo）依赖外部，
// 以 VideoAnalyzer 接口隔离标闸门——不得声称已看过视频。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// PlatformOfLink 对位 clip/platform.platformOfLink 的规则子集。
type LinkPlatform struct {
	Key      string // "" = 认不出
	Name     string
	CanFetch bool
}

var linkRules = []struct {
	re       *regexp.Regexp
	platform LinkPlatform
}{
	{regexp.MustCompile(`(?i)(^|\.)mp\.weixin\.qq\.com`), LinkPlatform{"wechat", "微信公众号", false}},
	{regexp.MustCompile(`(?i)(^|\.)xiaohongshu\.com|xhslink\.com`), LinkPlatform{"xiaohongshu", "小红书", false}},
	{regexp.MustCompile(`(?i)(^|\.)douyin\.com|iesdouyin\.com`), LinkPlatform{"douyin", "抖音", false}},
	{regexp.MustCompile(`(?i)(^|\.)toutiao\.com|toutiaocdn\.com`), LinkPlatform{"", "头条号", false}},
	{regexp.MustCompile(`(?i)(^|\.)zhihu\.com`), LinkPlatform{"", "知乎", false}},
	{regexp.MustCompile(`(?i)(^|\.)(x|twitter)\.com`), LinkPlatform{"x", "X", false}},
	{regexp.MustCompile(`(?i)(^|\.)(youtube\.com|youtu\.be)`), LinkPlatform{"youtube", "YouTube", false}},
	{regexp.MustCompile(`(?i)(^|\.)bilibili\.com|b23\.tv`), LinkPlatform{"bilibili", "B站", false}},
	{regexp.MustCompile(`(?i)(^|\.)tiktok\.com`), LinkPlatform{"tiktok", "TikTok", false}},
	{regexp.MustCompile(`(?i)(^|\.)weibo\.(com|cn)`), LinkPlatform{"", "微博", false}},
	{regexp.MustCompile(`(?i)(^|\.)kuaishou\.com`), LinkPlatform{"", "快手", false}},
	{regexp.MustCompile(`(?i)(^|\.)(36kr|huxiu|geekpark|infoq|sspai|ifanr|leiphone)\.com`), LinkPlatform{"", "资讯站", true}},
	{regexp.MustCompile(`(?i)(^|\.)(github|medium|substack|notion|juejin|csdn|cnblogs|segmentfault)\.(com|io|site)`), LinkPlatform{"", "技术站", true}},
}

// PlatformOfLink 认不出/非法 URL 回 {key:"", 网页， canFetch:true}（与 TS 一致）。
func PlatformOfLink(raw string) LinkPlatform {
	u, err := url.Parse(raw)
	if err != nil {
		return LinkPlatform{"", "网页", true}
	}
	host := strings.ToLower(u.Hostname())
	for _, r := range linkRules {
		if r.re.MatchString(host) {
			return r.platform
		}
	}
	return LinkPlatform{"", "网页", true}
}

// CheckVideoURL 对位 checkVideoUrl（错误文案逐字）。
func CheckVideoURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return errors.New("这不是一个合法的链接。")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return errors.New("只支持 http/https 链接。")
	}
	plat := PlatformOfLink(raw)
	if plat.Key != "" || !plat.CanFetch {
		return errors.New("这是" + plat.Name + "的作品页链接，不是视频文件——平台的播放地址带鉴权和防盗链，我们不去解也不去绕。请把视频下载到本地后上传，或改贴一个能直接播放的 .mp4 直链。")
	}
	return nil
}

// PickChannel 对位 pickChannel：source→video、cover→cover、text≥20 或字幕≥2 行→text、皆无→""。
func PickChannel(hasSource, hasCover bool, text string, transcriptLines int) string {
	if hasSource {
		return "video"
	}
	if hasCover {
		return "cover"
	}
	if len([]rune(strings.TrimSpace(text))) >= 20 {
		return "text"
	}
	if transcriptLines >= 2 {
		return "text"
	}
	return ""
}

// TranscriptLine 对位 TranscriptLine。
type TranscriptLine struct {
	At   int
	Text string
}

const maxTranscriptLines = 400

// NormalizeTranscript 对位 normalizeTranscript：丢空行/非法时间、排序、截 400、单行 200 字。
func NormalizeTranscript(raw []TranscriptLine) []TranscriptLine {
	out := []TranscriptLine{}
	for _, l := range raw {
		if l.At < 0 || strings.TrimSpace(l.Text) == "" {
			continue
		}
		t := wsRun.ReplaceAllString(strings.TrimSpace(l.Text), " ")
		r := []rune(t)
		if len(r) > 200 {
			r = r[:200]
		}
		out = append(out, TranscriptLine{At: l.At, Text: string(r)})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	if len(out) > maxTranscriptLines {
		out = out[:maxTranscriptLines]
	}
	return out
}

// ChannelBasis 对位 CHANNEL_BASIS（逐字；video 档故意不写「口播」，理由见 TS 注释）。
var ChannelBasis = map[string]string{
	"video": "完整视频的逐帧画面 + 画面内字幕（按抽帧读画面，不含音轨；口播要靠硬字幕才读得到）",
	"cover": "封面图 + 标题文案 —— 没有看视频内容，想要画面级拆解请下载视频后上传",
	"text":  "标题与文案 —— 没有画面，想要画面级拆解请下载视频后上传",
}

// BasisOf 对位 basisOf。
func BasisOf(channel string, hasTranscript bool) string {
	base := ChannelBasis[channel]
	if hasTranscript {
		return base + "；另有平台字幕轨的完整文字稿（口播内容精确到时间点）"
	}
	return base
}

// TextCarrierState 对位 textCarrierState：checked/hasTranscript 不许用清洗后数组反推
// （「没人查过」不许抹成「查过、没有」）。
func TextCarrierState(originURL string, checked, hasTranscript bool) (string, string) {
	if hasTranscript {
		return "ok", ""
	}
	platform := transcriptSourceOf(originURL)
	if !checked || platform == "" {
		return "unknown", ""
	}
	return "missing", platform
}

func transcriptSourceOf(raw string) string {
	if raw == "" {
		return ""
	}
	plat := PlatformOfLink(raw)
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	switch plat.Key {
	case "youtube":
		host := strings.ToLower(u.Hostname())
		if strings.HasSuffix(host, "youtu.be") {
			if len(u.Path) > 1 {
				return "YouTube"
			}
			return ""
		}
		if strings.HasPrefix(u.Path, "/watch") || strings.HasPrefix(u.Path, "/shorts/") || strings.HasPrefix(u.Path, "/live/") || strings.HasPrefix(u.Path, "/embed/") {
			return "YouTube"
		}
		return ""
	case "bilibili":
		if strings.HasPrefix(u.Path, "/video/") {
			return "B站"
		}
		return ""
	}
	return ""
}

// TextCarrierLines 对位 textCarrierLines（missing 档正文逐字）。
func TextCarrierLines(platform string) []string {
	return []string{
		"## 检索可见性：没有取到字幕文字稿",
		"- 这条视频里说了什么，现在没有文本载体：平台站内搜索、AI 检索能读到的只有标题、简介这类文字，口播内容不在其中（我们这边同样读不到——视频理解只抽帧看画面，听不见声音）。",
		"- 可做的：把核心结论落进标题/简介，或在评论区置顶一条文字版要点，或给这条视频上字幕。",
		"- 依据：插件在你的浏览器里向" + platform + "要过这条视频的字幕轨，回来是空的。登录态或风控也可能让它回空，拿不准就去作品页自己看一眼。",
		"",
	}
}

// VideoAnalyzer 方舟真分析闸门：视频理解依赖外部（方舟 BYOK），未迁。
type VideoAnalyzer interface {
	Analyze(ctx context.Context, channel string, source string) (string, error)
}

var ErrVideoNotMigrated = errors.New("video: ark analysis not migrated")

// llmStripFences 复用 llm 的围栏剥除（小写包装，避免导出面扩大）。
func llmStripFences(s string) string {
	t := strings.TrimSpace(s)
	if strings.HasPrefix(t, "```") {
		if i := strings.Index(t, "\n"); i >= 0 {
			t = t[i+1:]
		}
		t = strings.TrimSuffix(strings.TrimSpace(t), "```")
	}
	return strings.TrimSpace(t)
}

// ── 轮18：方舟视频理解补齐（对位 lib/video/analyze.ts 的 prompt/brief/报告） ──

// ClampFps 对位 clampFps：[0.2, 5]，默认 1。
func ClampFps(fps *float64) float64 {
	if fps == nil || *fps != *fps {
		return 1
	}
	if *fps < 0.2 {
		return 0.2
	}
	if *fps > 5 {
		return 5
	}
	return *fps
}

// LooksVideoCapable 对位 looksVideoCapable：只给提示、绝不拦调用；ep- 接入点一律放行。
func LooksVideoCapable(model string) bool {
	m := strings.ToLower(model)
	if strings.HasPrefix(m, "ep-") {
		return true
	}
	return regexp.MustCompile(`vision|seed-\d|seed-[a-z]|omni`).MatchString(m)
}

// VideoModelHint 对位 VIDEO_MODEL_HINT（逐字）。
const VideoModelHint = "模型名推荐填 doubao-seed-evolving（已实测跑通）。" +
	"doubao-pro 这类纯文本的不行；doubao-seedance 是「文生视频」不是「看视频」，更不能填。" +
	"注意豆包视频理解只看画面不听声音，口播要靠视频里的硬字幕才读得到。" +
	"若报模型不存在，改填控制台「推理接入点」里 ep- 开头的 ID。"

// VideoNotConfigured 对位 llmVideo 未配渠道文案（逐字）。
const VideoNotConfigured = "视频分析要用你自己的火山方舟 API Key。到「接入与密钥」加一个「火山引擎 豆包」渠道即可。" + VideoModelHint

// MaxInlineVideoBytes 对位 MAX_INLINE_VIDEO_BYTES（方舟 50MB 档，注释口径见 TS）。
const MaxInlineVideoBytes = 50 * 1024 * 1024

var allowedVideoMIME = map[string]bool{
	"video/mp4": true, "video/quicktime": true, "video/x-matroska": true, "video/webm": true,
}

// InlineSource 对位 inlineSource：本地文件 → data URI 内联源（格式/大小文案逐字）。
func InlineSource(b []byte, mime string) (dataURI string, sizeMB float64, err error) {
	typ := strings.ToLower(strings.TrimSpace(strings.Split(mime, ";")[0]))
	if !allowedVideoMIME[typ] {
		if typ == "" {
			typ = "未知"
		}
		return "", 0, fmt.Errorf("不支持的视频格式（%s）。请用 mp4 / mov / mkv / webm。", typ)
	}
	if len(b) > MaxInlineVideoBytes {
		return "", 0, fmt.Errorf("视频 %.1fMB，超过 %dMB 上限。先压一下，或改用公网直链。", float64(len(b))/1024/1024, MaxInlineVideoBytes/1024/1024)
	}
	return "data:" + typ + ";base64," + base64Std(b), float64(len(b)) / 1024 / 1024, nil
}

func base64Std(b []byte) string {
	const table = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	var sb strings.Builder
	for i := 0; i < len(b); i += 3 {
		var n uint32
		rem := len(b) - i
		n = uint32(b[i]) << 16
		if rem > 1 {
			n |= uint32(b[i+1]) << 8
		}
		if rem > 2 {
			n |= uint32(b[i+2])
		}
		sb.WriteByte(table[(n>>18)&63])
		sb.WriteByte(table[(n>>12)&63])
		if rem > 1 {
			sb.WriteByte(table[(n>>6)&63])
		} else {
			sb.WriteByte('=')
		}
		if rem > 2 {
			sb.WriteByte(table[n&63])
		} else {
			sb.WriteByte('=')
		}
	}
	return sb.String()
}

// Mmss 对位 mmss。
func Mmss(s int) string { return fmt.Sprintf("%d:%02d", s/60, s%60) }

// FormatTranscript 对位 formatTranscript。
func FormatTranscript(lines []TranscriptLine) string {
	parts := make([]string, len(lines))
	for i, l := range lines {
		parts[i] = "[" + Mmss(l.At) + "] " + l.Text
	}
	return strings.Join(parts, "\n")
}

var videoMetricNames = map[string]string{
	"views": "播放", "likes": "点赞", "comments": "评论", "collects": "收藏",
	"shares": "转发", "danmaku": "弹幕", "coins": "投币", "reads": "阅读",
}

// FormatVideoMetrics 对位 formatMetrics（正数才列，名称表同源）。
func FormatVideoMetrics(m map[string]float64, order []string) string {
	var parts []string
	for _, k := range order {
		v, ok := m[k]
		if !ok || v <= 0 {
			continue
		}
		name := videoMetricNames[k]
		if name == "" {
			name = k
		}
		parts = append(parts, fmt.Sprintf("%s %v", name, formatNum(v)))
	}
	return strings.Join(parts, "、")
}

func formatNum(v float64) string {
	if v == float64(int64(v)) {
		return fmt.Sprintf("%d", int64(v))
	}
	return fmt.Sprintf("%v", v)
}

// VideoBrief 对位 VideoBrief（模型吐回的结构）。
type VideoBrief struct {
	Summary   string      `json:"summary"`
	Hook      string      `json:"hook"`
	Beats     []VideoBeat `json:"beats"`
	Points    []string    `json:"points"`
	Uncertain []string    `json:"uncertain"`
	Takeaway  string      `json:"takeaway"`
}

// VideoBeat 节奏时间线一段。
type VideoBeat struct {
	At   string `json:"at"`
	What string `json:"what"`
}

// ParseVideoBrief 对位 parseJson(text, {})：解析失败回空 brief（由调用方空产物闸处理）。
func ParseVideoBrief(text string) VideoBrief {
	var b VideoBrief
	_ = json.Unmarshal([]byte(llmStripFences(text)), &b)
	return b
}

// VideoSystemPrompt 对位 systemPrompt（逐段对位：三分法护栏/无视频禁 beats/模式收尾）。
func VideoSystemPrompt(mode, channel, rivalName, ctxText string, hasTranscript bool) string {
	who := "**同行"
	if rivalName != "" {
		who += "「" + rivalName + "」"
	}
	who += "的作品**"
	if mode == "self" {
		who = "**这位创作者自己的作品**"
	}
	material := map[string]string{
		"video": "你能看到这条视频的**逐帧画面**（含烧录在画面里的字幕）。你**听不到任何声音**：没有音轨、没有口播、没有音效——这些一律不许臆测。",
		"cover": "你只能看到**封面图**和文字信息，**看不到视频内容本身**。",
		"text":  "你只能看到**文字信息**，看不到任何画面。",
	}[channel]
	transcriptNote := ""
	if hasTranscript {
		if channel == "video" {
			transcriptNote = "\n另外你拿到了**平台字幕轨的完整文字稿**（带精确时间戳）：口播说了什么以它为准，不要凭画面猜。画面看到的和字幕说到的要分开写。"
		} else {
			transcriptNote = "\n另外你拿到了**平台字幕轨的完整文字稿**（带精确时间戳）：这条视频的口播内容以它为准，可以据此分析开场怎么说、信息怎么铺、结尾怎么收。" +
				"但字幕只告诉你**说了什么**，**没有告诉你画面上发生了什么**——不许据此描述任何画面、镜头或分镜。"
		}
	}
	rules := []string{
		"1. **只说材料里真实出现的东西**。没看到、没写到的，一个字都不许加。",
		"2. 价格、参数、型号、日期、数据这类**具体数字，看不清就不要写**，放进 uncertain 说明「未明确」。",
		"   编一个看起来合理的数字，比留空糟糕得多——用户会拿它当事实用。",
		"3. 分不清是看到的还是推断的时候，按推断处理，放进 uncertain。",
	}
	if channel == "video" {
		rules = append(rules,
			"4. beats 是节奏时间线：这条视频**在什么时间点做了什么**（画面切了什么、口播说到哪、字幕打了什么）。",
			"   最多 12 段，at 用 \"0:00-0:05\" 这种格式，what 一句话说清那几秒发生了什么。",
			"5. hook：前 3 秒具体用什么抓人（悬念？冲突？结果前置？数字？），要说**做法**不要说「开头吸引人」。",
		)
	} else {
		r4 := "4. **beats 必须是空数组 []**。你没看到视频，不许编造任何时间线或分镜。"
		r5 := "5. hook：只根据**标题和文案**说它用什么抓人。不要猜画面。"
		if channel == "cover" {
			r5 = "5. hook：只根据**封面图和标题**说它用什么抓人（画面主体、大字、表情、对比、悬念文案）。不要猜视频里怎么开头。"
		}
		rules = append(rules, r4, r5)
	}
	rules = append(rules,
		"6. points：6 条以内「它凭什么能跑起来」，每条要指出具体做法（选题角度、信息密度、",
		"   情绪节奏、画面呈现、字幕/音效运用、结尾引导）。「内容优质」「制作精良」这种话一条都不要。",
	)
	if mode == "self" {
		rules = append(rules, "7. takeaway：结合下面这个账号，说这条**下次可以怎么改进**——具体到某一段、某个做法。")
	} else {
		rules = append(rules, "7. takeaway：结合下面这个账号，说这一层**他能不能借鉴、怎么借鉴**。只借鉴方法，不搬文字与画面；照抄是洗稿，明确不要那么建议。")
	}
	parts := []string{
		"你在帮一位内容创作者拆解一条作品。这是" + who + "。" + material + transcriptNote,
		"",
		"硬要求（违反任何一条这次输出就是废的）：",
	}
	parts = append(parts, rules...)
	if ctxText != "" {
		parts = append(parts, "\n【这个账号是谁】\n"+ctxText)
	}
	parts = append(parts, "",
		"严格输出 JSON（不要 markdown 代码块）：",
		`{"summary":"","hook":"","beats":[{"at":"0:00-0:05","what":""}],"points":[""],"uncertain":[""],"takeaway":""}`)
	return strings.Join(parts, "\n")
}

// VideoReportMeta 对位 renderReport 的 meta。
type VideoReportMeta struct {
	Mode, Channel, RivalName, Model       string
	HasTranscript                         bool
	Transcript                            []TranscriptLine
	TextCarrierState, TextCarrierPlatform string
}

const transcriptRenderLines = 60

// RenderVideoReport 对位 renderReport（代码拼 Markdown；beats 仅 video 档、口播时间线代码直渲染）。
func RenderVideoReport(b VideoBrief, meta VideoReportMeta) string {
	var lines []string
	if meta.Mode == "self" {
		lines = append(lines, "# 自有作品拆解")
	} else if meta.RivalName != "" {
		lines = append(lines, "# 竞对作品拆解："+meta.RivalName)
	} else {
		lines = append(lines, "# 竞对作品拆解")
	}
	lines = append(lines, "", "> 分析依据："+BasisOf(meta.Channel, meta.HasTranscript), "")
	if strings.TrimSpace(b.Summary) != "" {
		lines = append(lines, b.Summary, "")
	}
	if strings.TrimSpace(b.Hook) != "" {
		lines = append(lines, "## 开头钩子", b.Hook, "")
	}
	if meta.Channel == "video" {
		var beats []VideoBeat
		for _, bt := range b.Beats {
			if strings.TrimSpace(bt.What) != "" {
				beats = append(beats, bt)
			}
		}
		if len(beats) > 12 {
			beats = beats[:12]
		}
		if len(beats) > 0 {
			lines = append(lines, "## 节奏时间线（画面）")
			for _, bt := range beats {
				at := truncRunes(bt.At, 20)
				if at == "" {
					at = "—"
				}
				lines = append(lines, "- `"+at+"` "+truncRunes(bt.What, 200))
			}
			lines = append(lines, "")
		}
	}
	tr := meta.Transcript
	if len(tr) > 0 {
		lines = append(lines, "## 口播时间线（平台字幕轨原文）")
		n := len(tr)
		if n > transcriptRenderLines {
			n = transcriptRenderLines
		}
		for _, l := range tr[:n] {
			lines = append(lines, "- `"+Mmss(l.At)+"` "+l.Text)
		}
		if len(tr) > transcriptRenderLines {
			lines = append(lines, fmt.Sprintf("- …（共 %d 句，此处只列前 %d 句）", len(tr), transcriptRenderLines))
		}
		lines = append(lines, "")
	}
	var points []string
	for _, p := range b.Points {
		if strings.TrimSpace(p) != "" {
			points = append(points, p)
		}
	}
	if len(points) > 6 {
		points = points[:6]
	}
	if len(points) > 0 {
		h := "## 它凭什么跑起来"
		if meta.Mode == "self" {
			h = "## 这条做对了什么"
		}
		lines = append(lines, h)
		for _, p := range points {
			lines = append(lines, "- "+truncRunes(p, 200))
		}
		lines = append(lines, "")
	}
	if strings.TrimSpace(b.Takeaway) != "" {
		h := "## 你能借鉴哪一层"
		if meta.Mode == "self" {
			h = "## 下次可以怎么改"
		}
		lines = append(lines, h, b.Takeaway, "")
	}
	if meta.TextCarrierState == "missing" && meta.TextCarrierPlatform != "" {
		lines = append(lines, TextCarrierLines(meta.TextCarrierPlatform)...)
	}
	lines = append(lines, "## 视频里没说清的（需人工复核）")
	var uncertain []string
	for _, u := range b.Uncertain {
		if strings.TrimSpace(u) != "" {
			uncertain = append(uncertain, u)
		}
	}
	if len(uncertain) > 0 {
		for _, u := range uncertain {
			lines = append(lines, "- "+truncRunes(u, 200))
		}
	} else {
		lines = append(lines, "- （模型未标注存疑项，但仍建议对具体数字自行复核）")
	}
	lines = append(lines, "", "---", "> 由 `"+meta.Model+"` 生成，仅供你自己分析参考。原作品内容归原作者所有，请勿直接复用其文字或画面。")
	return strings.Join(lines, "\n")
}

// ChannelTag 对位 CHANNEL_TAG。
func ChannelTag(channel string) string {
	switch channel {
	case "video":
		return "视频拆解"
	case "cover":
		return "封面拆解"
	default:
		return "文案拆解"
	}
}
