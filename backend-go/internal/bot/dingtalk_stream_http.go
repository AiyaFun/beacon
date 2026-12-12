package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// dingtalkOpenGatewayReal 钉钉 Stream 官方开口：POST /v1.0/gateway/connections/open。
func dingtalkOpenGatewayReal(ctx context.Context, clientID, clientSecret, openURL string) (string, string, error) {
	if openURL == "" {
		openURL = "https://api.dingtalk.com/v1.0/gateway/connections/open"
	}
	body, _ := json.Marshal(map[string]any{
		"clientId": clientID, "clientSecret": clientSecret,
		"subscriptions": []map[string]string{{"type": "EVENT", "topic": "*"}, {"type": "CALLBACK", "topic": "/v1.0/im/bot/messages/get"}},
		"ua":            "beacon-go",
		"localIp":       "",
	})
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodPost, openURL, bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var v struct {
		Endpoint string `json:"endpoint"`
		Ticket   string `json:"ticket"`
		Message  string `json:"message"`
		Code     string `json:"code"`
	}
	_ = json.Unmarshal(data, &v)
	if v.Endpoint == "" || v.Ticket == "" {
		if strings.Contains(strings.ToLower(v.Code+v.Message), "auth") || resp.StatusCode == 401 {
			return "", "", &authErr{"dingtalk stream open auth: " + v.Message}
		}
		return "", "", fmt.Errorf("dingtalk stream open: %s %s", v.Code, v.Message)
	}
	return v.Endpoint, v.Ticket, nil
}
