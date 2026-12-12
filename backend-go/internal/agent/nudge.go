package agent

// 纠偏闸（对位 lib/agent/run.ts 的 looksLike* 与 nudge 文案）：报告与事实不符的三种形状
// 只在零工具调用时判；摊手未记缺口只打回一次不判失败。判据/文案/上限逐字移植。

import (
	"regexp"
	"strings"
)

const (
	ToolSyntaxNudgePrefix = "【系统·工具调用格式】"
	FactNudgePrefix       = "【系统·不许谎报】"
	GapNudgePrefix        = "【系统·做不到要记缺口】"
	MaxToolSyntaxNudges   = 2
	MaxFactNudges         = 2
	MaxGapNudges          = 1
)

var unsentShapes = []*regexp.Regexp{
	regexp.MustCompile(`(?:^|[^\w.])functions?\.(\w+)\s*\(`),
	regexp.MustCompile(`<invoke\s+name=["'](\w+)["']`),
	regexp.MustCompile(`["']?tool(?:_name|Name)?["']?\s*[:=]\s*["'](\w+)["']`),
	regexp.MustCompile(`["']?function(?:_name|Name)?["']?\s*[:=]\s*["'](\w+)["']`),
	regexp.MustCompile(`["']name["']\s*:\s*["'](\w+)["']`),
}

// LooksLikeUnsentToolCall 把工具调用写成了正文（形状命中且工具名在可用清单里）。
func LooksLikeUnsentToolCall(text string, toolNames []string) bool {
	if text == "" || len(toolNames) == 0 {
		return false
	}
	names := map[string]bool{}
	for _, n := range toolNames {
		names[n] = true
	}
	for _, re := range unsentShapes {
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			if len(m) > 1 && names[m[1]] {
				return true
			}
		}
	}
	return false
}

var (
	sampleRe  = regexp.MustCompile(`示例数据|模拟数据|不代表真实|仅为示例|虚构的数据|假设的数据|示例结果`)
	routeRe   = regexp.MustCompile(`(插件|客户端|本机浏览器)[\s\S]{0,300}(您希望|你希望|请告诉我|告诉我您|告诉我你|请选择|如何操作|您的选择|你的选择|您可以选择|你可以选择|是否需要我|需要我为您|需要我帮您)`)
	promiseRe = regexp.MustCompile(`请稍等|稍等片刻|正在为您|正在为你|我这就去|马上为您|马上为你`)
)

// LooksLikeFabricatedCompletion 零工具调用却宣称做完：sample/promise/route_question。
func LooksLikeFabricatedCompletion(text string, toolNames []string) string {
	if text == "" || len(toolNames) == 0 {
		return ""
	}
	if sampleRe.MatchString(text) {
		return "sample"
	}
	if routeRe.MatchString(text) {
		return "route_question"
	}
	if len([]rune(text)) < 600 && promiseRe.MatchString(text) {
		return "promise"
	}
	return ""
}

var (
	gaveUpRe1 = regexp.MustCompile(`(无法|没法|做不到|不能)(直接)?(执行|完成|帮|操作|进行|做|处理|添加|修改|删除)`)
	gaveUpRe2 = regexp.MustCompile(`没有(这个|相应|对应|相关|此|这样的)?(的)?(工具|权限|能力|接口|API)`)
	gaveUpRe3 = regexp.MustCompile(`(需要|请)(您|你)?(自己|手动|前往|进入|登录|到).{0,20}(页面|界面|后台|管理|设置)`)
)

// LooksLikeGaveUp 说做不到却没调 report_capability_gap。
func LooksLikeGaveUp(text string, toolNames []string, calledGap bool) bool {
	if text == "" || calledGap {
		return false
	}
	has := false
	for _, n := range toolNames {
		if n == "report_capability_gap" {
			has = true
		}
	}
	if !has {
		return false
	}
	return gaveUpRe1.MatchString(text) || gaveUpRe2.MatchString(text) || gaveUpRe3.MatchString(text)
}

func ToolSyntaxNudgeText() string {
	return ToolSyntaxNudgePrefix + "你刚才是想调用工具，但把调用写在了正文里，系统收不到，那一步**没有执行**。" +
		"请用工具调用的方式重新发一次；如果你其实不需要调工具，就直接把结论说完，不要再写 functions.xxx(...) 这种文本。"
}

func GapNudgeText(toolNames []string) string {
	names := []string{}
	for _, n := range toolNames {
		if n != "report_capability_gap" {
			names = append(names, n)
		}
	}
	return GapNudgePrefix + "你说做不到，但没有按规矩处理。先对照可用工具清单看看有没有能做这件事的（" + strings.Join(names, "、") + "）；有就现在调用去做。" +
		"真的没有，就调用 report_capability_gap 把缺口记下来（need / missing / tool / params / manual 都填），" +
		"然后再告诉用户：已记下、开发会补上，以及现在在页面上怎么手动做。不要只回一句抱歉。"
}

var FabStepNote = map[string]string{
	"sample":         "模型没有调用任何工具，却给出了「示例数据」冒充结果，已打回让它真的去做。",
	"promise":        "模型把「请稍等」当成了最终回答（之后什么都不会再发生），已打回让它真的去做。",
	"route_question": "模型让用户选走插件还是客户端——路由由系统定，已打回让它直接派活。",
}

var FabFailError = map[string]string{
	"sample":         "模型没有调用任何工具就宣称做完了，内容是它编的示例数据。已判失败，没有任何数据入库——上面那些数字不是真的。换一个更会用工具的模型（接入与密钥 → 执行模式渠道）再派。",
	"promise":        "模型只说了「请稍等」就收工了，什么都没做。已判失败。换一个更会用工具的模型（接入与密钥 → 执行模式渠道）再派。",
	"route_question": "模型一直在问你选哪条采集路由，而没有真的去派。已判失败。直接再派一次；仍然这样就换一个更会用工具的模型。",
}

func FabNudgeText(kind string, toolNames []string) string {
	dispatch := ""
	for _, n := range toolNames {
		if n == "dispatch_browser_task" {
			dispatch = "（采集就调用 dispatch_browser_task）"
		}
	}
	tail := "要做就**现在**用工具调用去做" + dispatch + "；做不了就如实说做不了、为什么、用户该做什么。不要写「请稍等」，不要编任何数字。"
	switch kind {
	case "sample":
		return FactNudgePrefix + "你这一轮没有调用任何工具，却给出了「示例/模拟」数据。这是谎报——用户会把那些数字当真。" + tail
	case "promise":
		return FactNudgePrefix + "你把「请稍等 / 正在为您…」当成了最终回答。最终回答之后什么都不会再发生，没人会替你继续。" + tail
	default:
		return FactNudgePrefix + "你让用户选走插件还是客户端——路由由系统定，别甩给用户。" + tail
	}
}
