// Package sms 火山短信客户端（批4）：只做协议与配置闸门。
// 配置名（只列名，值不进日志）：BEACON_SMS_VENDOR=volc、BEACON_VOLC_SMS_AK/SK/ACCOUNT/SIGN/TEMPLATE/REGION/PARAM_NAME。
// AK/SK 签名按火山开放 API HMAC-SHA256 口径；fake 服务器可验请求形状，真实发送需测试签名/模板联调。
package sms

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

type Sender interface {
	SendCode(ctx context.Context, phone, code string) error
}

type Config struct {
	Vendor, AK, SK, Account, Sign, Template, Region, ParamName string
	Endpoint                                                   string // 测试注入；空=https://sms.volcengineapi.com
	HTTP                                                       *http.Client
}

// FromEnv 组装；配置不齐回 (nil, 缺的配置名列表)。
func FromEnv() (*Config, []string) {
	c := &Config{
		Vendor: os.Getenv("BEACON_SMS_VENDOR"), AK: os.Getenv("BEACON_VOLC_SMS_AK"), SK: os.Getenv("BEACON_VOLC_SMS_SK"),
		Account: os.Getenv("BEACON_VOLC_SMS_ACCOUNT"), Sign: os.Getenv("BEACON_VOLC_SMS_SIGN"),
		Template: os.Getenv("BEACON_VOLC_SMS_TEMPLATE"), Region: os.Getenv("BEACON_VOLC_SMS_REGION"),
		ParamName: os.Getenv("BEACON_VOLC_SMS_PARAM_NAME"),
	}
	var missing []string
	if c.Vendor != "volc" {
		missing = append(missing, "BEACON_SMS_VENDOR")
	}
	for name, v := range map[string]string{"BEACON_VOLC_SMS_AK": c.AK, "BEACON_VOLC_SMS_SK": c.SK, "BEACON_VOLC_SMS_ACCOUNT": c.Account, "BEACON_VOLC_SMS_SIGN": c.Sign, "BEACON_VOLC_SMS_TEMPLATE": c.Template} {
		if v == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return nil, missing
	}
	if c.Region == "" {
		c.Region = "cn-north-1"
	}
	if c.ParamName == "" {
		c.ParamName = "code"
	}
	return c, nil
}

func (c *Config) endpoint() string {
	if c.Endpoint != "" {
		return strings.TrimRight(c.Endpoint, "/")
	}
	return "https://sms.volcengineapi.com"
}

// SendCode 发送一条验证码短信（SendSms, Version=2020-01-01）。
func (c *Config) SendCode(ctx context.Context, phone, code string) error {
	params, _ := json.Marshal(map[string]string{c.ParamName: code})
	body, _ := json.Marshal(map[string]any{
		"SmsAccount": c.Account, "Sign": c.Sign, "TemplateID": c.Template,
		"PhoneNumbers": phone, "TemplateParam": string(params),
	})
	url := c.endpoint() + "/?Action=SendSms&Version=2020-01-01"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	c.sign(req, body)
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("sms: 上游 %d", resp.StatusCode)
	}
	// 火山业务错误在 ResponseMetadata.Error 里。
	var out struct {
		ResponseMetadata struct {
			Error *struct {
				Code    string `json:"Code"`
				Message string `json:"Message"`
			} `json:"Error"`
		} `json:"ResponseMetadata"`
	}
	if err := json.Unmarshal(data, &out); err == nil && out.ResponseMetadata.Error != nil {
		return fmt.Errorf("sms: %s %s", out.ResponseMetadata.Error.Code, out.ResponseMetadata.Error.Message)
	}
	return nil
}

// sign 火山 V4 签名（简化口径：host/content-type/x-date 参与签名）。
func (c *Config) sign(req *http.Request, body []byte) {
	now := time.Now().UTC()
	req.Header.Set("X-Date", now.Format("20060102T150405Z"))
	bodyHash := sha256.Sum256(body)
	req.Header.Set("X-Content-Sha256", hex.EncodeToString(bodyHash[:]))
	// 签名串与 Authorization 只在请求头里流转，绝不打日志。
	signedHeaders := "content-type;host;x-content-sha256;x-date"
	canonical := strings.Join([]string{
		req.Method,
		"/",
		"Action=SendSms&Version=2020-01-01",
		"content-type:" + req.Header.Get("Content-Type"),
		"host:" + req.URL.Host,
		"x-content-sha256:" + req.Header.Get("X-Content-Sha256"),
		"x-date:" + req.Header.Get("X-Date"),
		"", signedHeaders, hex.EncodeToString(bodyHash[:]),
	}, "\n")
	date := now.Format("20060102")
	scope := date + "/" + c.Region + "/sms/request"
	ch := sha256.Sum256([]byte(canonical))
	stringToSign := "HMAC-SHA256\n" + now.Format("20060102T150405Z") + "\n" + scope + "\n" + hex.EncodeToString(ch[:])
	kDate := hmacSHA([]byte(c.SK), date)
	kRegion := hmacSHA(kDate, c.Region)
	kService := hmacSHA(kRegion, "sms")
	kSigning := hmacSHA(kService, "request")
	sig := hex.EncodeToString(hmacSHA(kSigning, stringToSign))
	req.Header.Set("Authorization", fmt.Sprintf("HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s", c.AK, scope, signedHeaders, sig))
}

func hmacSHA(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}
