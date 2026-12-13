package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client 执行体与服务端的 HTTP 契约（与 TS publisher.ts 的 api() 同口径：
// x-beacon-ingest-token 头、{ok:false,error} 视为失败、20s 量级超时）。
type Client struct {
	Base  string
	Token string
	HTTP  *http.Client
}

// NewClient 组装客户端（base 去尾斜杠）。
func NewClient(base, token string) *Client {
	return &Client{
		Base:  strings.TrimRight(base, "/"),
		Token: token,
		HTTP:  &http.Client{Timeout: 20 * time.Second},
	}
}

func (c *Client) do(ctx context.Context, method, path string, body any) (map[string]any, error) {
	return c.doWithHeaders(ctx, method, path, body, nil)
}

func (c *Client) doWithHeaders(ctx context.Context, method, path string, body any, headers map[string]string) (map[string]any, error) {
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, rdr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("content-type", "application/json")
	if c.Token != "" {
		req.Header.Set("x-beacon-ingest-token", c.Token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	res, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return out, fmt.Errorf("接口失败 %s：%s", path, errTextOf(out, res.StatusCode))
	}
	if ok, present := out["ok"].(bool); present && !ok {
		return out, fmt.Errorf("接口失败 %s：%s", path, errTextOf(out, res.StatusCode))
	}
	return out, nil
}

func errTextOf(out map[string]any, code int) string {
	if s, ok := out["error"].(string); ok && s != "" {
		return s
	}
	return fmt.Sprintf("HTTP %d", code)
}

// Version GET /api/ingest/version（自检①：连通性）。
func (c *Client) Version(ctx context.Context) (map[string]any, error) {
	return c.do(ctx, "GET", "/api/ingest/version", nil)
}

// Handshake GET /api/ingest/competitor（自检②：令牌握手，只读不领活）。
func (c *Client) Handshake(ctx context.Context) (map[string]any, error) {
	return c.do(ctx, "GET", "/api/ingest/competitor", nil)
}

// PublishTask 一条待发布任务（与服务端 publish/tasks 出参同形）。
type PublishTask struct {
	ID       string   `json:"id"`
	Platform string   `json:"platform"`
	Title    string   `json:"title"`
	Content  string   `json:"content"`
	Topics   []string `json:"topics"`
}

// ClaimPublishTasks 拉（并领取）某平台等着发的任务。注意这是领活动作：
// 驱动未就位时禁止调用（见 Runner 闸门）。
func (c *Client) ClaimPublishTasks(ctx context.Context, platform string) ([]PublishTask, error) {
	out, err := c.do(ctx, "GET", "/api/publish/tasks?platform="+url.QueryEscape(platform), nil)
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(out["tasks"])
	tasks := []PublishTask{}
	_ = json.Unmarshal(raw, &tasks)
	return tasks, nil
}

// Receipt 发布回执：filled | published | failed。
func (c *Client) Receipt(ctx context.Context, taskID, status, errText string) error {
	body := map[string]any{"taskId": taskID, "status": status}
	if errText != "" {
		body["error"] = errText
	}
	_, err := c.do(ctx, "POST", "/api/publish/receipt", body)
	return err
}

// BrowserTask 一条浏览器任务（payload 按 kind 解读）。
type BrowserTask struct {
	ID      string         `json:"id"`
	Kind    string         `json:"kind"`
	Payload map[string]any `json:"payload"`
}

// ClaimBrowserTask 领一条浏览器任务（一次一条，串行执行）；只声明 open_and_read 防止误领插件采集任务。
func (c *Client) ClaimBrowserTask(ctx context.Context) (*BrowserTask, error) {
	out, err := c.doWithHeaders(ctx, "GET", "/api/ingest/tasks", nil, map[string]string{
		"x-beacon-ingest-kinds": "open_and_read",
	})
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(out["task"])
	if string(raw) == "null" {
		return nil, nil
	}
	task := &BrowserTask{}
	if err := json.Unmarshal(raw, task); err != nil {
		return nil, err
	}
	return task, nil
}

// ReportBrowserTask 交活：ok 时 note 进 result、data 附加；失败 note 进 error（截 300）。
func (c *Client) ReportBrowserTask(ctx context.Context, taskID string, ok bool, note string, data map[string]any) error {
	if r := []rune(note); len(r) > 300 {
		note = string(r[:300])
	}
	body := map[string]any{"taskId": taskID, "ok": ok}
	if ok {
		body["result"] = note
	} else {
		body["error"] = note
	}
	if data != nil {
		body["data"] = data
	}
	_, err := c.do(ctx, "POST", "/api/ingest/tasks", body)
	return err
}
