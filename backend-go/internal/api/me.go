package api

// GET /api/app/me：会话探活（后台 SPA 化的样板基础设施，轮4）。
// SPA 守卫与任何静态壳判断「我是谁、能不能进」都只认这一条：有会话回身份摘要，
// 无会话 401（口径与 requireSession 一致）。只读、不签发、不续期——签发仍属 auth 域。

import (
	"net/http"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

func (a *App) meGet(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	accounts, _ := a.Store.ListAccounts(r.Context(), s.WorkspaceID)
	if accounts == nil {
		accounts = []store.Account{}
	}
	httpx.JSON(w, 200, map[string]any{
		"ok":       true,
		"accounts": accounts,
		"me": map[string]any{
			"memberId":    s.MemberID,
			"memberName":  s.MemberName,
			"tenantId":    s.TenantID,
			"workspaceId": s.WorkspaceID,
			"accountId":   s.AccountID,
			"role":        s.Role,
			"plan":        s.Plan,
			"accounts":    accounts,
		},
	})
}
