package executor

import (
	"context"
	"errors"
)

// ErrBrowserNotMigrated 浏览器驱动未注入（配置闸门）：注入 rod 驱动后真跑，未注入绝不领活。
var ErrBrowserNotMigrated = errors.New("executor: browser driver not migrated")

// ReadResult 代读结果：正文 + 落地最终 URL（调用方必须用最终 URL 复验白名单）。
type ReadResult struct {
	Text     string
	FinalURL string
}

// FillResult 填表结果：标题与正文分别成败（三条硬闸之②：都成才可能代点）。
type FillResult struct {
	TitleOK bool
	BodyOK  bool
	Reason  string
}

// BrowserDriver 浏览器驱动接口（生产实现为 RodDriver，只连本机 CDP）：
// Driver=nil 时 Runner 恒以 ErrBrowserNotMigrated 闸门，绝不领活。
type BrowserDriver interface {
	OpenAndRead(ctx context.Context, url string) (ReadResult, error)
	FillPublish(ctx context.Context, sel PlatformSelectors, task PublishTask) (FillResult, error)
	ClickPublish(ctx context.Context) (bool, error)
	Screenshot(ctx context.Context) ([]byte, error)
}

// Runner 一轮执行编排（领取→执行→回执）；Driver=nil 时整轮闸门、不发领取请求。
type Runner struct {
	Client    *Client
	Driver    BrowserDriver
	Platforms []string
	AutoClick bool // 硬闸①：默认只填不点，显式开才代点
}

// ScreenshotAndReport 截图并按现有浏览器任务回执结构交活（taskId/ok/result|error/data，
// 不新造顶层字段；data 只放截图字节数与格式，不塞大图本身）。
// 此前 Screenshot 只有 RodDriver 方法、未进 BrowserDriver 接口也未接入回执，这是最小接入。
// 驱动未注入时恒 ErrBrowserNotMigrated 闸门且不发任何回执请求；截图失败/为空如实报 ok=false，绝不假成功。
// 返回 ok 表示截图并回执成功；截图本身失败已如实回执时返回 (false, nil)，仅回执请求失败才返回 error。
func (r *Runner) ScreenshotAndReport(ctx context.Context, taskID string) (bool, error) {
	if r.Driver == nil {
		return false, ErrBrowserNotMigrated
	}
	png, err := r.Driver.Screenshot(ctx)
	if err != nil {
		_ = r.Client.ReportBrowserTask(ctx, taskID, false, err.Error(), nil)
		return false, nil
	}
	if len(png) == 0 {
		_ = r.Client.ReportBrowserTask(ctx, taskID, false, "截图为空", nil)
		return false, nil
	}
	if err := r.Client.ReportBrowserTask(ctx, taskID, true, "截图成功", map[string]any{"screenshotBytes": len(png), "screenshotFormat": "png"}); err != nil {
		return false, err
	}
	return true, nil
}

// RunBrowserOnce 领一条浏览器任务并执行/回执；返回是否领到活。
func (r *Runner) RunBrowserOnce(ctx context.Context) (bool, error) {
	if r.Driver == nil {
		return false, ErrBrowserNotMigrated
	}
	task, err := r.Client.ClaimBrowserTask(ctx)
	if err != nil {
		return false, err
	}
	if task == nil {
		return false, nil
	}
	if task.Kind != "open_and_read" {
		// 本执行体只接代读；其余 kind 如实回失败让服务端按重试口径处理，不假装能做。
		_ = r.Client.ReportBrowserTask(ctx, task.ID, false, "本执行体暂不支持这类浏览器任务", nil)
		return true, nil
	}
	rawURL, _ := task.Payload["url"].(string)
	if !IsReadAllowed(rawURL) {
		_ = r.Client.ReportBrowserTask(ctx, task.ID, false, "这个网址不在允许打开的站点清单里", nil)
		return true, nil
	}
	res, err := r.Driver.OpenAndRead(ctx, rawURL)
	if err != nil {
		_ = r.Client.ReportBrowserTask(ctx, task.ID, false, err.Error(), nil)
		return true, nil
	}
	if !IsReadAllowed(res.FinalURL) {
		_ = r.Client.ReportBrowserTask(ctx, task.ID, false, "页面跳转到了清单以外的站点，没有读取", nil)
		return true, nil
	}
	_ = r.Client.ReportBrowserTask(ctx, task.ID, true, res.Text, map[string]any{"url": res.FinalURL})
	return true, nil
}

// RunPublishOnce 拉一个平台的待发任务并逐条填表/回执；返回处理条数。
func (r *Runner) RunPublishOnce(ctx context.Context, platform string) (int, error) {
	if r.Driver == nil {
		return 0, ErrBrowserNotMigrated
	}
	sel, ok := SelectorsFor(platform)
	if !ok {
		return 0, nil // 这个平台不由执行体填表
	}
	tasks, err := r.Client.ClaimPublishTasks(ctx, platform)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, task := range tasks {
		fill, err := r.Driver.FillPublish(ctx, sel, task)
		if err != nil || !fill.TitleOK || !fill.BodyOK {
			reason := fill.Reason
			if err != nil {
				reason = err.Error()
			}
			if reason == "" {
				reason = "标题或正文没填进去"
			}
			_ = r.Client.Receipt(ctx, task.ID, "failed", reason)
			done++
			continue
		}
		status := "filled"
		if r.AutoClick {
			if clicked, _ := r.Driver.ClickPublish(ctx); clicked {
				status = "published"
			}
		}
		_ = r.Client.Receipt(ctx, task.ID, status, "")
		done++
	}
	return done, nil
}

// SelfCheck 自检（只读、不领活）：版本连通 + 令牌握手。
type SelfCheck struct {
	VersionOK   bool
	Latest      any
	HandshakeOK bool
	Workspace   any
	DriverReady bool
}

// Check 跑自检；DriverReady 恒按注入与否如实报（生产未注入=未迁）。
func (r *Runner) Check(ctx context.Context) SelfCheck {
	out := SelfCheck{DriverReady: r.Driver != nil}
	if v, err := r.Client.Version(ctx); err == nil {
		out.VersionOK = true
		out.Latest = v["latest"]
	}
	if r.Client.Token != "" {
		if h, err := r.Client.Handshake(ctx); err == nil {
			out.HandshakeOK = true
			out.Workspace = h["workspace"]
		}
	}
	return out
}
