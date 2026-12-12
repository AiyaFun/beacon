package api

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── settings/api-token 域（替代 api-token-actions.ts 的 actIssue/actRevoke + account 页 RSC listApiTokens）──
// 契约与 TS Server Action 返回形状对齐：{ok:true,token,label} / {ok:false,error}。明文只在签发响应出现一次。

func (a *App) apiTokenStore(w http.ResponseWriter) (store.ApiTokenStore, bool) {
	ss, ok := a.Store.(store.ApiTokenStore)
	if !ok {
		notMigrated(w, "api-token store")
		return nil, false
	}
	return ss, true
}

func demoGuard(w http.ResponseWriter, s *store.Session) bool {
	if s.TenantID == store.DemoTenantID {
		httpx.JSON(w, 403, map[string]any{"ok": false, "code": "DEMO_READONLY", "error": "当前是演示模式（只读体验）。注册一个账号即可开启你自己的工作台。"})
		return false
	}
	return true
}

func (a *App) apiTokensList(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	ss, ok := a.apiTokenStore(w)
	if !ok {
		return
	}
	rows, err := ss.ListApiTokens(r.Context(), s.MemberID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if rows == nil {
		rows = []store.ApiTokenRow{}
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "tokens": rows})
}

func (a *App) apiTokensIssue(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.Cfg.APIEnabled() {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "SaaS 版不提供对外调用令牌（这条能力是给本机部署的）"})
		return
	}
	if !demoGuard(w, s) {
		return
	}
	var body struct {
		Label string `json:"label"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	label := strings.TrimSpace(body.Label)
	// 与 TS: label.trim().slice(0,40) || '未命名'（按 rune 截断，避免切碎中文）
	if rs := []rune(label); len(rs) > 40 {
		label = string(rs[:40])
	}
	if label == "" {
		label = "未命名"
	}
	ss, ok := a.apiTokenStore(w)
	if !ok {
		return
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	token := "bck_" + base64.RawURLEncoding.EncodeToString(b) // TS: 'bck_' + randomBytes(24).toString('base64url')
	if _, err := ss.IssueApiToken(r.Context(), s.MemberID, label, token); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "token": token, "label": label})
}

func (a *App) apiTokensRevoke(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !demoGuard(w, s) {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.apiTokenStore(w)
	if !ok {
		return
	}
	done, err := ss.RevokeApiToken(r.Context(), s.MemberID, body.ID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": done})
}
