package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── ingest 采集令牌 ──

func deviceLabelFromUA(ua string) string {
	if ua == "" {
		return "浏览器插件"
	}
	browser := ""
	switch {
	case strings.Contains(ua, "Edg/"):
		browser = "Edge"
	case strings.Contains(ua, "OPR/"):
		browser = "Opera"
	case strings.Contains(ua, "Firefox/"):
		browser = "Firefox"
	case strings.Contains(ua, "360SE") || strings.Contains(ua, "360EE") || strings.Contains(ua, "QIHU"):
		browser = "360 浏览器"
	case strings.Contains(ua, "Chrome/"):
		browser = "Chrome"
	case strings.Contains(ua, "Safari/"):
		browser = "Safari"
	}
	osName := ""
	switch {
	case strings.Contains(ua, "Windows"):
		osName = "Windows"
	case strings.Contains(ua, "Mac OS X") || strings.Contains(ua, "Macintosh"):
		osName = "macOS"
	case strings.Contains(ua, "Android"):
		osName = "Android"
	case strings.Contains(ua, "iPhone") || strings.Contains(ua, "iPad") || strings.Contains(ua, "iOS"):
		osName = "iOS"
	case strings.Contains(ua, "Linux"):
		osName = "Linux"
	}
	if browser != "" && osName != "" {
		return browser + " · " + osName
	}
	if browser != "" {
		return browser
	}
	if osName != "" {
		return osName
	}
	return "浏览器插件"
}

var ctrlRe = regexp.MustCompile(`[\x00-\x1f\x7f]`)

func (a *App) keysIssueIngest(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "competitor.manage") {
		return
	}
	var body struct {
		Force bool   `json:"force"`
		Agent string `json:"agent"`
		Host  string `json:"host"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	ua := deviceLabelFromUA(r.Header.Get("User-Agent"))
	host := truncRunes(strings.TrimSpace(ctrlRe.ReplaceAllString(body.Host, "")), 30)
	label := ua
	if body.Agent == "desktop" {
		parts := strings.Split(ua, " · ")
		label = "桌面客户端 · " + parts[len(parts)-1]
		if host != "" {
			label += " · " + host
		}
	}
	label = truncRunes(strings.TrimSpace(label), 60)
	if label == "" {
		label = "浏览器插件"
	}
	if !body.Force {
		if ex, _ := ss.IngestFindReusable(r.Context(), s.WorkspaceID, s.MemberID, label); ex != nil {
			httpx.JSON(w, 200, map[string]any{"ok": true, "id": ex.ID, "token": ex.Token, "label": ex.Label, "reused": true})
			return
		}
	}
	rb := make([]byte, 24)
	_, _ = rand.Read(rb)
	plain := "bcn_" + hex.EncodeToString(rb)
	h := sha256.Sum256([]byte(plain))
	id, err := ss.IngestCreate(r.Context(), store.IngestTok{WorkspaceID: s.WorkspaceID, Label: label, Token: plain, TokenHash: hex.EncodeToString(h[:]), MemberID: &s.MemberID})
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	_ = ss.IngestCapRevoke(r.Context(), s.WorkspaceID, 20, "超出 20 枚上限，自动吊销最早的")
	httpx.JSON(w, 200, map[string]any{"ok": true, "id": id, "token": plain, "label": label, "reused": false})
}

func (a *App) keysRevokeIngest(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "competitor.manage") {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	done, _ := ss.IngestRevoke(r.Context(), s.WorkspaceID, body.ID, "由 "+s.MemberName+" 手动吊销")
	httpx.JSON(w, 200, map[string]any{"ok": done})
}

func (a *App) keysRevokeLegacyIngest(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "competitor.manage") {
		return
	}
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	_ = ss.ClearWorkspaceIngestToken(r.Context(), s.WorkspaceID)
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) keysDisableIngest(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "competitor.manage") {
		return
	}
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	n, _ := ss.IngestRevokeAll(r.Context(), s.WorkspaceID, "由 "+s.MemberName+" 全部停用")
	_ = ss.ClearWorkspaceIngestToken(r.Context(), s.WorkspaceID)
	httpx.JSON(w, 200, map[string]any{"ok": true, "revoked": n})
}

// ── account：绑定/解绑/OA 绑码 ──

var bindPhoneRe = regexp.MustCompile(`^1[3-9][0-9]{9}$`)

func (a *App) accountBindPhone(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !demoGuard(w, s) {
		return
	}
	var body struct {
		Phone string `json:"phone"`
		Code  string `json:"code"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	p := strings.TrimSpace(body.Phone)
	if !rateAllow("bind:verify:"+s.MemberID, 20, 10*time.Minute) {
		httpx.JSON(w, 200, map[string]any{"ok": false, "message": "验证尝试过于频繁，请稍后再试"})
		return
	}
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	msg := func(m string) { httpx.JSON(w, 200, map[string]any{"ok": false, "message": m}) }
	rec, _ := ss.LatestCode(r.Context(), p)
	if rec == nil {
		msg("验证码已过期，请重新获取")
		return
	}
	claimed, _ := ss.ClaimCodeAttempt(r.Context(), rec.ID, 5)
	if !claimed {
		msg("尝试次数过多，请重新获取验证码")
		return
	}
	if rec.Code != strings.TrimSpace(body.Code) {
		msg("验证码不正确")
		return
	}
	consumed, _ := ss.ConsumeCode(r.Context(), rec.ID)
	if !consumed {
		msg("验证码已使用，请重新获取")
		return
	}
	if !bindPhoneRe.MatchString(p) {
		msg("手机号格式不正确")
		return
	}
	if other, found, _ := ss.MemberByPhone(r.Context(), p); found && other != s.MemberID {
		msg("该手机号已注册其他账号，如需合并请联系客服")
		return
	}
	_ = ss.SetMemberPhone(r.Context(), s.MemberID, &p)
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) accountUnbind(w http.ResponseWriter, r *http.Request, _ map[string]string, wechat bool) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !demoGuard(w, s) {
		return
	}
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	phone, wx, found, _ := ss.MemberLoginWays(r.Context(), s.MemberID)
	if !found {
		httpx.JSON(w, 200, map[string]any{"ok": false, "message": "账号不存在"})
		return
	}
	msg := func(m string) { httpx.JSON(w, 200, map[string]any{"ok": false, "message": m}) }
	if wechat {
		if wx == nil {
			httpx.JSON(w, 200, map[string]any{"ok": true})
			return
		}
		if phone == nil {
			msg("请先绑定手机号再解绑微信，账号至少要保留一种登录方式")
			return
		}
		_ = ss.SetMemberWechat(r.Context(), s.MemberID, nil)
	} else {
		if phone == nil {
			httpx.JSON(w, 200, map[string]any{"ok": true})
			return
		}
		if wx == nil {
			msg("请先绑定微信再解绑手机号，账号至少要保留一种登录方式")
			return
		}
		_ = ss.SetMemberPhone(r.Context(), s.MemberID, nil)
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) accountOaBindCode(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !demoGuard(w, s) {
		return
	}
	// oaLogin 与形态绑定：saas 无企业应用登录（同 TS can('oaLogin')）。
	if a.Cfg.Edition == "saas" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "message": "本版本不使用企业应用登录。"})
		return
	}
	if !rateAllow("oa:bind:"+s.MemberID, 10, 10*time.Minute) {
		httpx.JSON(w, 200, map[string]any{"ok": false, "message": "操作过于频繁，请稍后再试"})
		return
	}
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	n, _ := rand.Int(rand.Reader, big.NewInt(900000))
	code := itoa(100000 + int(n.Int64()))
	_ = ss.CreateCode(r.Context(), "oa-bind:"+s.MemberID, code, "oa_bind", time.Now().Add(10*time.Minute))
	httpx.JSON(w, 200, map[string]any{"ok": true, "code": code})
}
