package api

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/scrypt"
	"golang.org/x/text/unicode/norm"

	"iyunci.cn/beacon/internal/httpx"
)

// ── 本机密码（scrypt，与 lib/auth/password.ts 逐格式对齐）──
// 格式 scrypt:N:r:p:saltB64:hashB64；参数存串里，校验按串中参数（含 DoS 上限闸）。

const minPasswordLength = 8

func hashPasswordGo(plain string) (string, error) {
	pwd := norm.NFKC.String(plain)
	if len([]rune(pwd)) < minPasswordLength {
		return "", fmt.Errorf("密码至少 %d 位", minPasswordLength)
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	derived, err := scrypt.Key([]byte(pwd), salt, 16384, 8, 1, 64)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("scrypt:16384:8:1:%s:%s", base64.StdEncoding.EncodeToString(salt), base64.StdEncoding.EncodeToString(derived)), nil
}

func verifyPasswordGo(plain string, stored *string) bool {
	if stored == nil || *stored == "" {
		return false
	}
	parts := strings.Split(*stored, ":")
	if len(parts) != 6 || parts[0] != "scrypt" {
		return false
	}
	n, err1 := strconv.Atoi(parts[1])
	r, err2 := strconv.Atoi(parts[2])
	p, err3 := strconv.Atoi(parts[3])
	if err1 != nil || err2 != nil || err3 != nil {
		return false
	}
	if n < 1024 || n > 1<<20 || r < 1 || r > 32 || p < 1 || p > 4 {
		return false
	}
	salt, err := base64.StdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	expect, err := base64.StdEncoding.DecodeString(parts[5])
	if err != nil || len(salt) < 8 || len(expect) < 32 {
		return false
	}
	derived, err := scrypt.Key([]byte(norm.NFKC.String(plain)), salt, n, r, p, len(expect))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(derived, expect) == 1
}

func (a *App) settingsSetPassword(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	// passwordLogin 仅 appliance/private（同 edition 矩阵）。
	if a.Cfg.Edition == "saas" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "message": "本版本不提供密码登录"})
		return
	}
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !rateAllow("password:set:"+s.MemberID, 10, 10*time.Minute) {
		httpx.JSON(w, 200, map[string]any{"ok": false, "message": "操作过于频繁，请稍后再试"})
		return
	}
	var body struct {
		OldPassword *string `json:"oldPassword"`
		Next        string  `json:"next"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if len([]rune(body.Next)) < minPasswordLength {
		httpx.JSON(w, 200, map[string]any{"ok": false, "message": "新密码至少 8 位"})
		return
	}
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	hash, found, _ := ss.MemberPassword(r.Context(), s.MemberID)
	if !found {
		httpx.JSON(w, 200, map[string]any{"ok": false, "message": "成员不存在"})
		return
	}
	if hash != nil && *hash != "" {
		old := ""
		if body.OldPassword != nil {
			old = *body.OldPassword
		}
		if !verifyPasswordGo(old, hash) {
			httpx.JSON(w, 200, map[string]any{"ok": false, "message": "当前密码不对"})
			return
		}
	}
	newHash, err := hashPasswordGo(body.Next)
	if err != nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "message": err.Error()})
		return
	}
	_ = ss.SetMemberPassword(r.Context(), s.MemberID, newHash)
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

// ── shell 策略 + CDP 探测 ──

func vetCdpURL(raw string) (string, string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "没配浏览器调试端点"
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", "端点地址格式不对"
	}
	if u.Scheme != "http" {
		return "", "调试端点只能是 http://"
	}
	h := u.Hostname()
	if h != "127.0.0.1" && h != "localhost" && h != "::1" {
		return "", "调试端点只能指向本机（127.0.0.1 / localhost）"
	}
	origin := u.Scheme + "://" + u.Host
	return origin, ""
}

func localShellAllowed(edition string) bool { return edition == "appliance" || edition == "private" }

func (a *App) settingsShellSave(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if !localShellAllowed(a.Cfg.Edition) {
		setFail(w, "这个版本不提供本机命令执行")
		return
	}
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	var body struct {
		Enabled    bool   `json:"enabled"`
		Allow      string `json:"allow"`
		Root       string `json:"root"`
		Full       bool   `json:"full"`
		TimeoutSec string `json:"timeoutSec"`
		CdpURL     string `json:"cdpUrl"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	root := strings.TrimSpace(body.Root)
	var allow []string
	for _, x := range strings.Fields(body.Allow) {
		allow = append(allow, x)
	}
	for _, c := range allow {
		if strings.Contains(c, "/") || strings.Contains(c, "\\") {
			setFail(w, "命令名不能带路径："+c)
			return
		}
	}
	if body.Enabled && root == "" {
		setFail(w, "开启前必须指定工作目录")
		return
	}
	secs, _ := strconv.Atoi(strings.TrimSpace(body.TimeoutSec))
	if secs == 0 {
		secs = 20
	}
	if secs < 1 {
		secs = 1
	}
	if secs > 1800 {
		secs = 1800
	}
	var cdp *string
	cdpRaw := strings.TrimSpace(body.CdpURL)
	if cdpRaw != "" {
		if !localShellAllowed(a.Cfg.Edition) {
			setFail(w, "这个版本不提供本机浏览器驱动")
			return
		}
		v, emsg := vetCdpURL(cdpRaw)
		if emsg != "" {
			setFail(w, emsg)
			return
		}
		cdp = &v
	}
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	allowJSON, _ := json.Marshal(allow)
	var rootPtr *string
	if root != "" {
		rootPtr = &root
	}
	mode := "allowlist"
	if body.Full {
		mode = "full"
	}
	_ = ss.ShellSave(r.Context(), s.WorkspaceID, body.Enabled, string(allowJSON), rootPtr, mode, secs, cdp)
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) settingsDetectCdp(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if !localShellAllowed(a.Cfg.Edition) {
		setFail(w, "这个版本不提供本机浏览器驱动")
		return
	}
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	client := &http.Client{Timeout: 1200 * time.Millisecond}
	for _, port := range []int{9222, 9223, 9333} {
		u := fmt.Sprintf("http://127.0.0.1:%d", port)
		resp, err := client.Get(u + "/json/version")
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode != 200 {
			continue
		}
		var j struct {
			Browser              string `json:"Browser"`
			WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
		}
		if json.Unmarshal(body, &j) != nil || j.WebSocketDebuggerURL == "" {
			continue
		}
		v, emsg := vetCdpURL(u)
		if emsg != "" {
			continue
		}
		_ = ss.SetBrowserCdp(r.Context(), s.WorkspaceID, &v)
		browser := j.Browser
		if browser == "" {
			browser = "浏览器"
		}
		httpx.JSON(w, 200, map[string]any{"ok": true, "url": v + "（" + browser + "）"})
		return
	}
	setFail(w, "没找到带调试端口的浏览器。先用客户端托盘里的「启动采集浏览器」把 Chrome 起起来，再点这里。")
}

func (a *App) settingsToggleBrowserOff(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	// 只处理关闭支：清空端点不动浏览器。开启要拉起本机 Chrome（进程驱动），走 501 闸门由 handler 分流。
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	_ = ss.SetBrowserCdp(r.Context(), s.WorkspaceID, nil)
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) settingsToggleBrowser(w http.ResponseWriter, r *http.Request, p map[string]string) {
	var body struct {
		On bool `json:"on"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if !body.On {
		if !localShellAllowed(a.Cfg.Edition) {
			setFail(w, "这个版本不提供本机浏览器驱动")
			return
		}
		a.settingsToggleBrowserOff(w, r, p)
		return
	}
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	// 开启支（批4）：本机开关闸——BEACON_LOCAL_BROWSER_ENABLED=1 且本机形态才拉起带 CDP 的 Chrome；
	// 其余形态明确拒绝，绝不在服务器上拉浏览器。
	if !localShellAllowed(a.Cfg.Edition) || os.Getenv("BEACON_LOCAL_BROWSER_ENABLED") != "1" {
		setFail(w, "本机浏览器拉起未开启：需整机/本机形态且 BEACON_LOCAL_BROWSER_ENABLED=1")
		return
	}
	if err := launchLocalChrome(); err != nil {
		setFail(w, "拉起 Chrome 失败："+err.Error())
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "detail": "已请求拉起带调试端口的 Chrome，请再点检测连接"})
}

// launchLocalChrome 拉起带 CDP 调试端口的本机 Chrome（仅本机形态+开关开时被调，见 settingsToggleBrowser）。
func launchLocalChrome() error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", "-a", "Google Chrome", "--args", "--remote-debugging-port=9222").Start()
	case "linux":
		return exec.Command("google-chrome", "--remote-debugging-port=9222").Start()
	default:
		return fmt.Errorf("当前系统不支持自动拉起 Chrome")
	}
}
