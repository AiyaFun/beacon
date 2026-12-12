// Go 版 MCP 薄代理（替代 mcp-server.ts）：stdio 按行 JSON-RPC 2.0，只做 initialize/tools/list/tools/call 转发到 /api/v1。
// 所有判断在服务端，这里不复制任何权限规则（与 TS 版同一原则）。刻意没有 confirm 工具。
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

var apiBase, apiToken string
var tools = []map[string]any{
	{"name": "beacon_run", "description": "让烽火台做一件事（异步，返回 runId；awaiting_confirm 需用户去网页确认）", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"goal": map[string]any{"type": "string"}}, "required": []string{"goal"}}},
	{"name": "beacon_run_status", "description": "看一次执行进度", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"runId": map[string]any{"type": "string"}}, "required": []string{"runId"}}},
	{"name": "beacon_recent_runs", "description": "最近几次执行", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"limit": map[string]any{"type": "number"}}}},
	{"name": "beacon_collect_competitor", "description": "采已订阅竞对（异步，返回 taskId）", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"competitor": map[string]any{"type": "string"}, "limit": map[string]any{"type": "number"}}, "required": []string{"competitor"}}},
	{"name": "beacon_collect_self", "description": "回填自有主页/后台数据（异步）", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"platform": map[string]any{"type": "string"}}, "required": []string{"platform"}}},
	{"name": "beacon_read_page", "description": "让插件读白名单网页正文（异步）", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"url": map[string]any{"type": "string"}}, "required": []string{"url"}}},
	{"name": "beacon_browser_task_status", "description": "看浏览器任务进度", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"taskId": map[string]any{"type": "string"}}, "required": []string{"taskId"}}},
}

func logf(f string, a ...any) { fmt.Fprintf(os.Stderr, "[beacon-mcp-go] "+f+"\n", a...) }
func apiCall(method, path string, body any) (map[string]any, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, apiBase+path, rd)
	req.Header.Set("Authorization", "Bearer "+apiToken)
	req.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	if res.StatusCode >= 300 || out["ok"] == false {
		return nil, fmt.Errorf("%v", out["error"])
	}
	return out, nil
}
func callTool(name string, args map[string]any) (string, error) {
	s := func(k string) string { v, _ := args[k].(string); return v }
	switch name {
	case "beacon_run":
		r, err := apiCall("POST", "/api/v1/runs", map[string]any{"goal": s("goal")})
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已经开始了（runId: %v）。用 beacon_run_status 看进度；awaiting_confirm 需用户去网页确认。", r["runId"]), nil
	case "beacon_run_status":
		r, err := apiCall("GET", "/api/v1/runs/"+s("runId"), nil)
		if err != nil {
			return "", err
		}
		b, _ := json.Marshal(r)
		return string(b), nil
	case "beacon_recent_runs":
		r, err := apiCall("GET", "/api/v1/runs?limit=10", nil)
		if err != nil {
			return "", err
		}
		b, _ := json.Marshal(r)
		return string(b), nil
	case "beacon_collect_competitor":
		r, err := apiCall("POST", "/api/v1/browser-tasks", map[string]any{"kind": "collect_competitor", "competitor": s("competitor")})
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已排队（taskId: %v）", r["taskId"]), nil
	case "beacon_collect_self":
		r, err := apiCall("POST", "/api/v1/browser-tasks", map[string]any{"kind": "collect_self_profile", "platform": s("platform")})
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已排队（taskId: %v）", r["taskId"]), nil
	case "beacon_read_page":
		r, err := apiCall("POST", "/api/v1/browser-tasks", map[string]any{"kind": "open_and_read", "url": s("url")})
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已排队（taskId: %v）", r["taskId"]), nil
	case "beacon_browser_task_status":
		r, err := apiCall("GET", "/api/v1/browser-tasks/"+s("taskId"), nil)
		if err != nil {
			return "", err
		}
		b, _ := json.Marshal(r)
		return string(b), nil
	}
	return "", fmt.Errorf("unknown tool %s", name)
}
func main() {
	apiBase = strings.TrimRight(os.Getenv("BEACON_API_URL"), "/")
	if apiBase == "" {
		apiBase = "http://127.0.0.1:3070"
	}
	apiToken = os.Getenv("BEACON_API_TOKEN")
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	enc := json.NewEncoder(os.Stdout)
	for sc.Scan() {
		var rpc struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params map[string]any  `json:"params"`
		}
		if err := json.Unmarshal(sc.Bytes(), &rpc); err != nil {
			continue
		}
		reply := func(result any) { _ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": rpc.ID, "result": result}) }
		fail := func(msg string) {
			_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": rpc.ID, "error": map[string]any{"code": -32000, "message": msg}})
		}
		switch rpc.Method {
		case "initialize":
			reply(map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{}, "serverInfo": map[string]any{"name": "beacon", "version": "1.0.0"}})
		case "tools/list":
			reply(map[string]any{"tools": tools})
		case "tools/call":
			name, _ := rpc.Params["name"].(string)
			args, _ := rpc.Params["arguments"].(map[string]any)
			if args == nil {
				args = map[string]any{}
			}
			text, err := callTool(name, args)
			if err != nil {
				logf("tool %s: %v", name, err)
				reply(map[string]any{"content": []map[string]any{{"type": "text", "text": "调用失败：" + err.Error()}}, "isError": true})
			} else {
				reply(map[string]any{"content": []map[string]any{{"type": "text", "text": text}}})
			}
		default:
			if len(rpc.ID) > 0 {
				fail("method not found")
			}
		}
	}
}
