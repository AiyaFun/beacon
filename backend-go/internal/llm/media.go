package llm

// 出图（方舟/OpenAI 兼容 /images/generations）与视频分析（方舟 chat+video_url）客户端。
// 只做协议：key 由调用方从 env/渠道注入（变量名见 docs），绝不打日志；无配置时调用方闸门报错。

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ImageClient 图像生成客户端（b64_json 优先，url 时服务端取回字节）。
type ImageClient struct {
	Name, Model, BaseURL, APIKey string
	HTTP                         *http.Client
}

func (c *ImageClient) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

// Generate 对位 TS generateImage：POST /images/generations，response_format=b64_json。
func (c *ImageClient) Generate(ctx context.Context, prompt, size string) ([]byte, string, error) {
	base := strings.TrimRight(c.BaseURL, "/")
	url := base + "/images/generations"
	if strings.HasSuffix(base, "/images/generations") {
		url = base
	}
	body := map[string]any{"model": c.Model, "prompt": prompt, "response_format": "b64_json", "watermark": false}
	if size != "" {
		body["size"] = size
	}
	raw, _ := json.Marshal(body)
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", &HTTPError{Status: resp.StatusCode, Detail: readErrDetail(resp)}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, "", err
	}
	var out struct {
		Data []struct {
			B64 string `json:"b64_json"`
			URL string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &out); err != nil || len(out.Data) == 0 {
		return nil, "", fmt.Errorf("image: 上游无图数据")
	}
	d := out.Data[0]
	if d.B64 != "" {
		b, err := base64.StdEncoding.DecodeString(d.B64)
		if err != nil {
			return nil, "", fmt.Errorf("image: b64 解码失败")
		}
		return b, c.Model, nil
	}
	if d.URL != "" {
		greq, _ := http.NewRequestWithContext(cctx, http.MethodGet, d.URL, nil)
		gresp, err := c.httpClient().Do(greq)
		if err != nil {
			return nil, "", err
		}
		defer gresp.Body.Close()
		b, err := io.ReadAll(io.LimitReader(gresp.Body, 32<<20))
		return b, c.Model, err
	}
	return nil, "", fmt.Errorf("image: 上游无图数据")
}

// ArkVideoClient 方舟视频理解：chat/completions + video_url 分片（对位 lib/llm/ark.ts llmVideo）。
type ArkVideoClient struct {
	Name, Model, BaseURL, APIKey string
	HTTP                         *http.Client
}

// Analyze channel=video 时 source 为视频直链；inline 上传一期明确报错（需转存，见回报卡点）。
func (c *ArkVideoClient) Analyze(ctx context.Context, channel, source string) (string, error) {
	if channel != "video" || source == "" || source == "inline" {
		return "", fmt.Errorf("video: 仅支持视频直链分析，本地上传需先转存（未配置转存通道）")
	}
	base := strings.TrimRight(c.BaseURL, "/")
	url := base + "/chat/completions"
	body := map[string]any{
		"model": c.Model,
		"messages": []any{map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "text", "text": "请拆解这条视频：主题、开头钩子、结构、口播/字幕要点、爆点与可复刻改法。只输出分析正文。"},
			map[string]any{"type": "video_url", "video_url": map[string]any{"url": source}},
		}}},
	}
	raw, _ := json.Marshal(body)
	cctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", &HTTPError{Status: resp.StatusCode, Detail: readErrDetail(resp)}
	}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &out); err != nil || len(out.Choices) == 0 || strings.TrimSpace(out.Choices[0].Message.Content) == "" {
		return "", fmt.Errorf("video: 方舟无分析结果")
	}
	return strings.TrimSpace(out.Choices[0].Message.Content), nil
}

// AnalyzeVideo 方舟视频理解整段调用（对位 TS llmVideo 的协议面）：system + [video_url(fps), facts]，
// JSON 模式、温度 0.3、超时 300s（视频推理分钟级）。source 为公网直链或 data: 内联源。
// 绝不降级 Mock：上游失败原样回 err，由调用方如实告诉用户。
func (c *ArkVideoClient) AnalyzeVideo(ctx context.Context, system, facts, source string, fps float64) (string, error) {
	base := strings.TrimRight(c.BaseURL, "/")
	url := base + "/chat/completions"
	if strings.HasSuffix(base, "/chat/completions") {
		url = base
	}
	body := map[string]any{
		"model": c.Model,
		"messages": []any{
			map[string]any{"role": "system", "content": system},
			map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "video_url", "video_url": map[string]any{"url": source, "fps": fps}},
				map[string]any{"type": "text", "text": facts},
			}},
		},
		"temperature":     0.3,
		"response_format": map[string]any{"type": "json_object"},
	}
	raw, _ := json.Marshal(body)
	cctx, cancel := context.WithTimeout(ctx, 300*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", &HTTPError{Status: resp.StatusCode, Detail: readErrDetail(resp)}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", err
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &out); err != nil || len(out.Choices) == 0 || strings.TrimSpace(out.Choices[0].Message.Content) == "" {
		return "", fmt.Errorf("video: 方舟无分析结果")
	}
	return strings.TrimSpace(out.Choices[0].Message.Content), nil
}
