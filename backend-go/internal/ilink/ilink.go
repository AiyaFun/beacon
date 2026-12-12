// Package ilink 是微信官方 iLink 机器人接口的协议客户端（对位 lib/bot/wechat-ilink.ts）。
//
// 四个动作：get_bot_qrcode（拿码）→ get_qrcode_status（等扫码，回 bot_token）
// → getupdates（长轮询收消息）→ sendmessage（回复，必须带 context_token）。
// 硬口径：只答不推（回复必须带入站 context_token）；get_updates_buf 消费性游标只许单进程拉；
// ret=-14 登录态过期清游标停轮询、不重试。收信监督者（poller）本包只给协议函数，进程装配另行。
// 本包不持有任何真实 token 值之外的配置；base 可注入以便合成验证，绝不打日志记录 token。
package ilink

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultBase iLink 正式域名。
const DefaultBase = "https://ilinkai.weixin.qq.com"

const channelVersion = "1.0.2"

// TextMax 单条文本上限约 2000 字符，留余量按 1500 拆段（拆段在调用方）。
const TextMax = 1500

// QRStatusWait 服务端单次查状态的等待上限（微信会 hold 到变化或约 35 秒，12 秒封顶防撞代理超时）。
const QRStatusWait = 12 * time.Second

// Client 协议客户端（HTTP 可注入假服务器做合成验证）。
type Client struct {
	Base string
	HTTP *http.Client
}

func (c *Client) base() string {
	b := strings.TrimRight(c.Base, "/")
	if b == "" {
		return DefaultBase
	}
	return b
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func uinHeader() string {
	n, err := rand.Int(rand.Reader, big.NewInt(0xffffffff))
	if err != nil {
		return base64.StdEncoding.EncodeToString([]byte("0"))
	}
	return base64.StdEncoding.EncodeToString([]byte(fmt.Sprint(n.Int64())))
}

func (c *Client) headers(token string) http.Header {
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	h.Set("AuthorizationType", "ilink_bot_token")
	h.Set("X-WECHAT-UIN", uinHeader())
	h.Set("iLink-App-ClientVersion", "1")
	if token != "" {
		h.Set("Authorization", "Bearer "+token)
	}
	return h
}

func readJSON(r io.Reader, v any) bool {
	data, err := io.ReadAll(io.LimitReader(r, 4<<20))
	if err != nil || len(data) == 0 {
		return false
	}
	return json.Unmarshal(data, v) == nil
}

// QR 拿码结果。
type QR struct {
	OK     bool
	Code   string
	URL    string
	ErrMsg string
}

// GetQR 对位 ilinkGetQr：拿一张登录码（URL 自行编二维码图，Code 是轮询键）。
func (c *Client) GetQR(ctx context.Context) QR {
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, c.base()+"/ilink/bot/get_bot_qrcode?bot_type=3", nil)
	if err != nil {
		return QR{ErrMsg: err.Error()}
	}
	req.Header = c.headers("")
	resp, err := c.http().Do(req)
	if err != nil {
		return QR{ErrMsg: "连不上微信 iLink：" + err.Error()}
	}
	defer resp.Body.Close()
	var d struct {
		Qrcode     string `json:"qrcode"`
		ImgContent string `json:"qrcode_img_content"`
		ErrMsg     string `json:"errmsg"`
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || !readJSON(resp.Body, &d) {
		return QR{ErrMsg: fmt.Sprintf("iLink 返回 HTTP %d", resp.StatusCode)}
	}
	if d.Qrcode == "" || d.ImgContent == "" {
		if d.ErrMsg != "" {
			return QR{ErrMsg: d.ErrMsg}
		}
		return QR{ErrMsg: "iLink 没返回二维码"}
	}
	return QR{OK: true, Code: d.Qrcode, URL: d.ImgContent}
}

// StatusResult 扫码状态。
type StatusResult struct {
	OK       bool
	Status   string // wait | scaned | confirmed | expired
	BotToken string
	BotID    string
	UserID   string
	BaseURL  string
	ErrMsg   string
}

// QRStatus 对位 ilinkQrStatus：到等待上限没变化 = wait（不是错误），调用方按序再来一轮。
func (c *Client) QRStatus(ctx context.Context, qrcode string) StatusResult {
	cctx, cancel := context.WithTimeout(ctx, QRStatusWait)
	defer cancel()
	u := c.base() + "/ilink/bot/get_qrcode_status?qrcode=" + url.QueryEscape(qrcode)
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, u, nil)
	if err != nil {
		return StatusResult{ErrMsg: err.Error()}
	}
	req.Header = c.headers("")
	resp, err := c.http().Do(req)
	if err != nil {
		if ctx.Err() != nil || cctx.Err() != nil {
			return StatusResult{OK: true, Status: "wait"}
		}
		return StatusResult{ErrMsg: err.Error()}
	}
	defer resp.Body.Close()
	var d struct {
		Status   string `json:"status"`
		BotToken string `json:"bot_token"`
		BotID    string `json:"ilink_bot_id"`
		UserID   string `json:"ilink_user_id"`
		BaseURL  string `json:"baseurl"`
		ErrMsg   string `json:"errmsg"`
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || !readJSON(resp.Body, &d) {
		return StatusResult{ErrMsg: fmt.Sprintf("iLink 返回 HTTP %d", resp.StatusCode)}
	}
	st := d.Status
	if st == "" {
		st = "wait"
	}
	if st == "confirmed" && d.BotToken == "" {
		return StatusResult{ErrMsg: "已确认但 iLink 没下发 bot_token"}
	}
	return StatusResult{OK: true, Status: st, BotToken: d.BotToken, BotID: d.BotID, UserID: d.UserID, BaseURL: d.BaseURL}
}

// Msg 入站消息（只取本包需要的字段）。
type Msg struct {
	Seq          int    `json:"seq"`
	MessageID    any    `json:"message_id"`
	FromUserID   string `json:"from_user_id"`
	ToUserID     string `json:"to_user_id"`
	ContextToken string `json:"context_token"`
	MessageType  int    `json:"message_type"`
	ItemList     []Item `json:"item_list"`
}

// Item 消息分片。
type Item struct {
	Type     int `json:"type"`
	TextItem *struct {
		Text string `json:"text"`
	} `json:"text_item"`
}

// Updates 长轮询结果。
type Updates struct {
	OK      bool
	Msgs    []Msg
	Cursor  string
	Expired bool
	ErrMsg  string
}

// GetUpdates 对位 ilinkGetUpdates：cursor 首次传空串；ret=-14 标 Expired（清游标停轮询）。
func (c *Client) GetUpdates(ctx context.Context, token, cursor string) Updates {
	cctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	body, _ := json.Marshal(map[string]any{"get_updates_buf": cursor, "base_info": map[string]any{"channel_version": channelVersion}})
	req, err := http.NewRequestWithContext(cctx, http.MethodPost, c.base()+"/ilink/bot/getupdates", strings.NewReader(string(body)))
	if err != nil {
		return Updates{ErrMsg: err.Error()}
	}
	req.Header = c.headers(token)
	resp, err := c.http().Do(req)
	if err != nil {
		return Updates{ErrMsg: err.Error()}
	}
	defer resp.Body.Close()
	var d struct {
		Ret     *int   `json:"ret"`
		ErrCode *int   `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
		Msgs    []Msg  `json:"msgs"`
		Buf     string `json:"get_updates_buf"`
	}
	if !readJSON(resp.Body, &d) {
		return Updates{ErrMsg: fmt.Sprintf("iLink 返回 HTTP %d", resp.StatusCode)}
	}
	ret := 0
	if d.Ret != nil {
		ret = *d.Ret
	} else if d.ErrCode != nil {
		ret = *d.ErrCode
	}
	if ret == -14 {
		return Updates{Expired: true, ErrMsg: "登录态过期（ret=-14）"}
	}
	if ret != 0 {
		return Updates{ErrMsg: fmt.Sprintf("getupdates %d: %s", ret, d.ErrMsg)}
	}
	cur := d.Buf
	if cur == "" {
		cur = cursor
	}
	return Updates{OK: true, Msgs: d.Msgs, Cursor: cur}
}

// TextOf 对位 ilinkTextOf：多段 text_item 合并。
func TextOf(m Msg) string {
	var parts []string
	for _, it := range m.ItemList {
		if it.Type == 1 && it.TextItem != nil {
			parts = append(parts, it.TextItem.Text)
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

// SplitWechatText 对位 lib/bot/wechat-text.ts splitWechatText：段落→换行→句末标点→硬切，
// 每段 ≤ max 字，最多 5 段，超出末段标「…（后文略）」。
func SplitWechatText(text string, max int) []string {
	t := strings.TrimSpace(text)
	if t == "" {
		return nil
	}
	r := []rune(t)
	if len(r) <= max {
		return []string{t}
	}
	var parts []string
	rest := r
	for len(rest) > max {
		window := rest[:max]
		cut := -1
		// 从后往前找自然停顿（段落/换行/句末），且须在 30% 之后
		for _, finder := range []func([]rune) int{lastDoubleNewline, lastNewline, lastSentenceEnd} {
			if idx := finder(window); idx > 0 && idx > max*3/10 {
				cut = idx
				break
			}
		}
		if cut <= 0 {
			cut = max
		}
		parts = append(parts, strings.TrimSpace(string(rest[:cut])))
		rest = []rune(strings.TrimSpace(string(rest[cut:])))
		if len(parts) >= 4 { // WECHAT_TEXT_MAX_PARTS-1
			break
		}
	}
	if len(rest) > 0 {
		if len(rest) > max {
			parts = append(parts, strings.TrimSpace(string(rest[:max-12]))+"…（后文略）")
		} else {
			parts = append(parts, string(rest))
		}
	}
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func lastIndexRunes(r []rune, pred func(rune) bool) int {
	for i := len(r) - 1; i >= 0; i-- {
		if pred(r[i]) {
			return i
		}
	}
	return -1
}

func lastDoubleNewline(r []rune) int {
	for i := len(r) - 2; i >= 0; i-- {
		if r[i] == '\n' && r[i+1] == '\n' {
			return i + 2
		}
	}
	return -1
}

func lastNewline(r []rune) int {
	if i := lastIndexRunes(r, func(c rune) bool { return c == '\n' }); i >= 0 {
		return i + 1
	}
	return -1
}

func lastSentenceEnd(r []rune) int {
	if i := lastIndexRunes(r, func(c rune) bool {
		switch c {
		case '。', '！', '？', '；', '!', '?', ';':
			return true
		}
		return false
	}); i >= 0 {
		return i + 1
	}
	return -1
}

// SendText 对位 ilinkSendText：回复必须带入站 context_token；超长拆段按序发、任一段失败即停。
// 返回发送段数。client_id 带随机后缀防重。
func (c *Client) SendText(ctx context.Context, token, toUserID, contextToken, text string) (int, error) {
	parts := SplitWechatText(text, TextMax)
	if len(parts) == 0 {
		return 0, nil
	}
	stamp := time.Now().UnixMilli()
	for i, part := range parts {
		sfx, _ := rand.Int(rand.Reader, big.NewInt(0xffffffff))
		body, _ := json.Marshal(map[string]any{
			"msg": map[string]any{
				"from_user_id":  "",
				"to_user_id":    toUserID,
				"client_id":     fmt.Sprintf("beacon-%d-%d-%x", stamp, i, sfx.Int64()),
				"message_type":  2,
				"message_state": 2,
				"context_token": contextToken,
				"item_list":     []any{map[string]any{"type": 1, "text_item": map[string]any{"text": part}}},
			},
			"base_info": map[string]any{"channel_version": channelVersion},
		})
		cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		req, err := http.NewRequestWithContext(cctx, http.MethodPost, c.base()+"/ilink/bot/sendmessage", strings.NewReader(string(body)))
		if err != nil {
			cancel()
			return i, err
		}
		req.Header = c.headers(token)
		resp, err := c.http().Do(req)
		if err != nil {
			cancel()
			return i, err
		}
		var d struct {
			Ret     *int   `json:"ret"`
			ErrCode *int   `json:"errcode"`
			ErrMsg  string `json:"errmsg"`
		}
		okBody := readJSON(resp.Body, &d)
		status := resp.StatusCode
		resp.Body.Close()
		cancel()
		ret := 0
		if d.Ret != nil {
			ret = *d.Ret
		} else if d.ErrCode != nil {
			ret = *d.ErrCode
		}
		if status < 200 || status >= 300 || !okBody || ret != 0 {
			return i, fmt.Errorf("sendmessage %d ret=%d: %s", status, ret, d.ErrMsg)
		}
	}
	return len(parts), nil
}
