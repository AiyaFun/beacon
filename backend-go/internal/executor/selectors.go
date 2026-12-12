package executor

import "regexp"

// PlatformSelectors 各平台创作后台的发布页与输入框选择器（与 TS
// lib/publish/selectors.ts 逐字同口径；全部未真机校准，填不进必须诚实降级）。
type PlatformSelectors struct {
	URL   string
	Title []string
	Body  []string
}

// PublishSelectors 选择器表（平台键与 TS 一致）。
var PublishSelectors = map[string]PlatformSelectors{
	"douyin": {
		URL:   "https://creator.douyin.com/creator-micro/content/upload",
		Title: []string{`input[placeholder*="标题"]`, ".title-input input", "input.semi-input[maxlength]"},
		Body:  []string{`div[data-placeholder*="作品简介"]`, `.editor-kit-container [contenteditable="true"]`, `div[contenteditable="true"]`},
	},
	"xiaohongshu": {
		URL:   "https://creator.xiaohongshu.com/publish/publish",
		Title: []string{`input[placeholder*="标题"]`, ".title-input input", ".d-text input"},
		Body:  []string{`div[contenteditable="true"]`, "#post-textarea", `textarea[placeholder*="正文"]`},
	},
	"bilibili": {
		URL:   "https://member.bilibili.com/platform/upload/video/frame",
		Title: []string{`input[placeholder*="标题"]`, ".video-title input", "input.input-val"},
		Body:  []string{`div[contenteditable="true"]`, `textarea[placeholder*="简介"]`, ".video-desc textarea"},
	},
	"shipinhao": {
		URL:   "https://channels.weixin.qq.com/platform/post/create",
		Title: []string{`input[placeholder*="标题"]`, ".post-title input"},
		Body:  []string{`div[contenteditable="true"]`, `textarea[placeholder*="描述"]`},
	},
	"zhihu": {
		URL:   "https://zhuanlan.zhihu.com/write",
		Title: []string{`textarea[placeholder*="标题"]`, ".WriteIndex-titleInput textarea", `input[placeholder*="标题"]`},
		Body:  []string{`div[contenteditable="true"]`, ".public-DraftEditor-content", ".Editable-unstyled"},
	},
	"toutiao": {
		URL:   "https://mp.toutiao.com/profile_v4/graphic/publish",
		Title: []string{`input[placeholder*="标题"]`, `textarea[placeholder*="标题"]`, ".article-title input"},
		Body:  []string{`div[contenteditable="true"]`, ".ProseMirror", ".ql-editor"},
	},
	"baijiahao": {
		URL:   "https://baijiahao.baidu.com/builder/rc/edit?type=news",
		Title: []string{`input[placeholder*="标题"]`, `textarea[placeholder*="标题"]`, ".cheetah-input"},
		Body:  []string{`div[contenteditable="true"]`, ".editor-content", ".ql-editor"},
	},
	"kuaishou": {
		URL:   "https://cp.kuaishou.com/article/publish/video",
		Title: []string{`input[placeholder*="标题"]`, ".title-input input"},
		Body:  []string{`div[contenteditable="true"]`, `textarea[placeholder*="描述"]`, `textarea[placeholder*="简介"]`},
	},
}

var publishButtonText = regexp.MustCompile(`^(发布|立即发布|发表|确认发布|发布视频|发布笔记|发布文章)$`)
var publishButtonDeny = regexp.MustCompile(`(草稿|预览|定时|设置|取消|返回|删除)`)

// SelectorsFor 这个平台能不能由执行体填表。
func SelectorsFor(platform string) (PlatformSelectors, bool) {
	s, ok := PublishSelectors[platform]
	return s, ok
}

// IsPublishButton 只认精确文案白名单且不命中拒绝名单（宁可漏，不可错）。
func IsPublishButton(text string) bool {
	return publishButtonText.MatchString(text) && !publishButtonDeny.MatchString(text)
}
