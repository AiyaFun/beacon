package executor

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

// RodDriver go-rod 真驱动（批5）：只 Connect 到已有 CDP（本机 Chrome --remote-debugging-port），
// 绝不 Launch 下载浏览器。选择器以 selectors.go（与 TS lib/publish/selectors.ts 同步）为准。
// 未真机校准的平台填不进时如实 FillResult 失败，绝不假成功。
type RodDriver struct {
	CDPURL  string // 如 http://127.0.0.1:9222
	browser *rod.Browser
	page    *rod.Page
}

func NewRodDriver(cdpURL string) *RodDriver { return &RodDriver{CDPURL: cdpURL} }

func (d *RodDriver) connect(ctx context.Context) (*rod.Page, error) {
	if d.CDPURL == "" {
		return nil, fmt.Errorf("rod: 未配置 CDP 地址（BEACON_CDP_URL，如 http://127.0.0.1:9222）")
	}
	if d.browser == nil {
		b := rod.New().ControlURL(d.CDPURL)
		if err := b.Connect(); err != nil {
			return nil, fmt.Errorf("rod 连接 CDP 失败（本机 Chrome 未开远程调试？）: %w", err)
		}
		d.browser = b
	}
	if d.page == nil {
		p, err := d.browser.Page(proto.TargetCreateTarget{})
		if err != nil {
			d.browser = nil
			return nil, err
		}
		d.page = p
	}
	return d.page.Context(ctx).Timeout(60 * time.Second), nil
}

func (d *RodDriver) OpenAndRead(ctx context.Context, url string) (ReadResult, error) {
	page, err := d.connect(ctx)
	if err != nil {
		return ReadResult{}, err
	}
	if err := page.Navigate(url); err != nil {
		return ReadResult{}, err
	}
	if err := page.WaitLoad(); err != nil {
		return ReadResult{}, err
	}
	info, err := page.Info()
	if err != nil {
		return ReadResult{}, err
	}
	text, err := page.Eval(`() => document.body ? document.body.innerText : ''`)
	if err != nil {
		return ReadResult{}, err
	}
	return ReadResult{Text: text.Value.Str(), FinalURL: info.URL}, nil
}

// Screenshot CDP Page.captureScreenshot（参照桌面 executor.rs 行为）；返回 PNG 字节。
func (d *RodDriver) Screenshot(ctx context.Context) ([]byte, error) {
	page, err := d.connect(ctx)
	if err != nil {
		return nil, err
	}
	res, err := proto.PageCaptureScreenshot{Format: proto.PageCaptureScreenshotFormatPng}.Call(page)
	if err != nil {
		return nil, err
	}
	return res.Data, nil
}

func tryFill(page *rod.Page, selectors []string, value string) bool {
	if value == "" {
		return false
	}
	for _, sel := range selectors {
		el, err := page.Timeout(2 * time.Second).Element(sel)
		if err != nil || el == nil {
			continue
		}
		// contenteditable 用 Input 亦可触发键盘事件；input/textarea 同样走 Input。
		if err := el.Input(value); err == nil {
			return true
		}
	}
	return false
}

// fillFunc 按候选选择器顺序尝试填入一个字段，任一命中即 true（空值恒 false）。
type fillFunc func(selectors []string, value string) bool

// fillPublishWith 与具体页面实现无关的填表判定：标题/正文分别按 sel 候选顺序填，
// 正文末尾拼 topics；任一未命中如实失败并给校准原因，绝不假成功。
// RodDriver 用 tryFill 适配 *rod.Page，测试用 fake-DOM 的 fill 适配，同一判定路径。
func fillPublishWith(fill fillFunc, sel PlatformSelectors, task PublishTask) FillResult {
	content := task.Content
	if len(task.Topics) > 0 {
		content += "\n" + strings.Join(task.Topics, " ")
	}
	titleOK := fill(sel.Title, task.Title)
	bodyOK := fill(sel.Body, content)
	if !titleOK || !bodyOK {
		return FillResult{TitleOK: titleOK, BodyOK: bodyOK, Reason: "选择器未命中（未真机校准，需人工校准 selectors）"}
	}
	return FillResult{TitleOK: true, BodyOK: true}
}

func (d *RodDriver) FillPublish(ctx context.Context, sel PlatformSelectors, task PublishTask) (FillResult, error) {
	page, err := d.connect(ctx)
	if err != nil {
		return FillResult{}, err
	}
	if err := page.Navigate(sel.URL); err != nil {
		return FillResult{Reason: "打不开创作页: " + err.Error()}, nil
	}
	if err := page.WaitLoad(); err != nil {
		return FillResult{Reason: "创作页加载超时"}, nil
	}
	return fillPublishWith(func(selectors []string, value string) bool {
		return tryFill(page, selectors, value)
	}, sel, task), nil
}

// ClickPublish 只点文案精确命中 IsPublishButton 的按钮。
func (d *RodDriver) ClickPublish(ctx context.Context) (bool, error) {
	page, err := d.connect(ctx)
	if err != nil {
		return false, err
	}
	els, err := page.Elements("button, a, div[role='button']")
	if err != nil {
		return false, err
	}
	for _, el := range els {
		t, err := el.Text()
		if err != nil {
			continue
		}
		if IsPublishButton(strings.TrimSpace(t)) {
			if err := el.Click(proto.InputMouseButtonLeft, 1); err != nil {
				return false, err
			}
			return true, nil
		}
	}
	return false, nil
}

var _ BrowserDriver = (*RodDriver)(nil)
