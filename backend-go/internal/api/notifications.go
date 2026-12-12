package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// 网页会话鉴权（beacon_session cookie 或云磁平台 Bearer token），与 TS getSession 同口径；未登录 401。
func (a *App) requireSession(w http.ResponseWriter, r *http.Request) (*store.Session, bool) {
	ss, ok := a.Store.(store.SessionStore)
	if !ok {
		notMigrated(w, "session store")
		return nil, false
	}
	tok, _ := r.Cookie("beacon_session")
	var token string
	if tok != nil {
		token = tok.Value
	}
	pref, _ := r.Cookie("beacon_account")
	var prefID string
	if pref != nil {
		prefID = pref.Value
	}
	if token != "" {
		if s, err := ss.ResolveSession(r.Context(), token, prefID); err == nil && s != nil {
			return s, true
		}
	}

	// 兼容云磁统一账号中心 access token（Authorization: Bearer <jwt>）
	if authH := r.Header.Get("Authorization"); authH != "" && a.Platform != nil {
		rawToken := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(authH, "Bearer "), "bearer "))
		if rawToken != "" && !strings.HasPrefix(rawToken, "bck_") {
			if claims, err := a.Platform.VerifyToken(r.Context(), rawToken); err == nil && claims != nil {
				type platformSessionResolver interface {
					ResolveSessionByAccountID(ctx context.Context, accountID, preferredAccountID string) (*store.Session, error)
				}
				if psr, ok := a.Store.(platformSessionResolver); ok {
					if s, err := psr.ResolveSessionByAccountID(r.Context(), claims.UID, prefID); err == nil && s != nil {
						return s, true
					}
				} else if ms, ok := a.Store.(store.MemberStore); ok {
					if m, err := ms.FindMemberByAccountID(r.Context(), claims.UID); err == nil && m != nil && (m.Status == "" || m.Status == "active") {
						return &store.Session{
							MemberID:    m.ID,
							TenantID:    m.TenantID,
							MemberName:  m.Name,
							Role:        m.Role,
							PlatformUID: claims.UID,
						}, true
					}
				}
			}
		}
	}

	httpx.JSON(w, 401, map[string]any{"ok": false, "error": "未登录"})
	return nil, false
}

// GET /api/app/notifications —— 通知域 REST（替代 RSC 直查 listNotifications + unreadNotificationCount）
func (a *App) notificationsList(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	ss := a.Store.(store.SessionStore)
	items, unread, err := ss.ListNotifications(r.Context(), s.WorkspaceID, s.MemberID, 12)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "count": unread, "items": items})
}

// POST /api/app/notifications/read —— 替代 Server Action actMarkNotificationsRead；body {id?}，无 id=全部已读。
func (a *App) notificationsRead(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	var body struct {
		ID *string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss := a.Store.(store.SessionStore)
	if err := ss.MarkNotificationsRead(r.Context(), s.WorkspaceID, body.ID); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}
