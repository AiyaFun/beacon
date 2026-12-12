package api

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// ── members 域（替代 members/actions.ts 全部 6 个 act* + 成员页 RSC 直查）──
// RBAC 与 TS lib/rbac.ts 矩阵逐项对齐；越权返回 403（TS 为 throw，REST 化后以状态码承载，文案不变）。

var roleLabel = map[string]string{"owner": "所有者", "admin": "管理员", "editor": "编辑", "viewer": "只读"}
var actionLabel = map[string]string{"member.view": "查看成员", "member.invite": "邀请成员", "member.role": "修改成员角色", "member.suspend": "停用成员", "member.remove": "移除成员", "byok.manage": "修改模型接入配置", "content.create": "创作内容", "content.publish": "发布内容", "topic.manage": "管理选题", "content.view": "查看内容", "competitor.manage": "管理对标账号", "task.manage": "管理任务清单"}

// 动作→角色矩阵（lib/rbac.ts MATRIX 的成员子集）
var memberActions = map[string][]string{
	"member.view":        {"owner", "admin"},
	"member.invite":      {"owner", "admin"},
	"member.role":        {"owner", "admin"},
	"member.suspend":     {"owner", "admin"},
	"member.remove":      {"owner", "admin"},
	"billing.manage":     {"owner"},
	"data.export":        {"owner", "admin"},
	"byok.manage":        {"owner", "admin"},
	"content.create":     {"owner", "admin", "editor"},
	"content.publish":    {"owner", "admin", "editor"},
	"topic.manage":       {"owner", "admin", "editor"},
	"content.view":       {"owner", "admin", "editor", "viewer"},
	"competitor.manage":  {"owner", "admin", "editor"},
	"task.manage":        {"owner", "admin", "editor"},
	"compliance.check":   {"owner", "admin", "editor"},
	"persona.edit":       {"owner", "admin", "editor"},
	"compliance.resolve": {"owner", "admin"},
}

func canRole(role, action string) bool {
	for _, r := range memberActions[action] {
		if r == role {
			return true
		}
	}
	return false
}

// requireAction 通用 RBAC（文案同 TS requireRole）；requireMemberAction 为成员域别名。
func (a *App) requireAction(w http.ResponseWriter, s *store.Session, action string) bool {
	return a.requireMemberAction(w, s, action)
}

func (a *App) requireMemberAction(w http.ResponseWriter, s *store.Session, action string) bool {
	if canRole(s.Role, action) {
		return true
	}
	label := roleLabel[s.Role]
	if label == "" {
		label = s.Role
	}
	httpx.JSON(w, 403, map[string]any{"ok": false, "error": "权限不足：" + label + "无权" + actionLabel[action]})
	return false
}

// assignableRoles 与 TS assignableRoles() 一致：企业版（oaLogin，edition!=saas）只给 admin/editor，SaaS 给三档。owner 永不在内。
func (a *App) assignableRoles() []string {
	if a.Cfg.Edition != "saas" {
		return []string{"admin", "editor"}
	}
	return []string{"admin", "editor", "viewer"}
}
func isAssignable(list []string, role string) bool {
	for _, r := range list {
		if r == role {
			return true
		}
	}
	return false
}

func maskPhone(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	if len(v) < 7 {
		return &v
	}
	m := v[:3] + "****" + v[len(v)-4:]
	return &m
}

func (a *App) memberStore(w http.ResponseWriter) (store.MemberStore, bool) {
	ss, ok := a.Store.(store.MemberStore)
	if !ok {
		notMigrated(w, "member store")
		return nil, false
	}
	return ss, true
}

func (a *App) membersList(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireMemberAction(w, s, "member.view") {
		return
	}
	ss, ok := a.memberStore(w)
	if !ok {
		return
	}
	_ = ss.ExpirePendingInvites(r.Context(), s.TenantID)
	members, err := ss.ListMembers(r.Context(), s.TenantID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	invites, err := ss.ListPendingInvites(r.Context(), s.TenantID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	type mOut struct {
		ID        string    `json:"id"`
		Name      string    `json:"name"`
		Phone     *string   `json:"phone"`
		Role      string    `json:"role"`
		Status    string    `json:"status"`
		CreatedAt time.Time `json:"createdAt"`
	}
	out := []mOut{}
	for _, m := range members {
		out = append(out, mOut{m.ID, m.Name, maskPhone(m.Phone), m.Role, m.Status, m.CreatedAt})
	}
	if invites == nil {
		invites = []store.InviteRecord{}
	}
	// 邀请 token 是链接凭证，只回给有 member.invite 权限者（本接口已要求 owner/admin），与 TS 页面把 token 渲染进复制按钮一致。
	active := 0
	for _, m := range members {
		if m.Status == "active" {
			active++
		}
	}
	roleDesc := map[string]string{
		"owner":  "全部权限，含删除工作区、转让所有权、管理计费",
		"admin":  "管理成员与模型配置 + 全部内容操作，不能动所有者",
		"editor": "内容创作全流程（选题/创作/合规/发布），不能管成员与模型",
		"viewer": "只读，看得到所有内容但不能改",
	}
	roles := []map[string]any{}
	for _, rk := range []string{"owner", "admin", "editor", "viewer"} {
		roles = append(roles, map[string]any{"key": rk, "label": roleLabel[rk], "desc": roleDesc[rk]})
	}
	invOut := []map[string]any{}
	nameByID := map[string]string{}
	for _, m := range members {
		nameByID[m.ID] = m.Name
	}
	for _, iv := range invites {
		invOut = append(invOut, map[string]any{
			"id": iv.ID, "phone": maskPhone(iv.Phone), "role": iv.Role, "token": iv.Token,
			"invitedBy": iv.InvitedBy, "inviterName": nameByID[iv.InvitedBy], "status": iv.Status,
			"expiresAt": iv.ExpiresAt, "createdAt": iv.CreatedAt,
		})
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "members": out, "invites": invOut,
		"stats":  map[string]any{"total": len(out), "active": active, "pendingInvites": len(invOut), "billedSeats": active},
		"myRole": s.Role, "canManage": canRole(s.Role, "member.role"), "assignableRoles": a.assignableRoles(),
		"roles": roles, "canIssueLoginLink": a.Cfg.Edition != "saas"})
}

var phoneRe = regexp.MustCompile(`^1[3-9]\d{9}$`)

func (a *App) membersCreateInvite(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireMemberAction(w, s, "member.invite") {
		return
	}
	var body struct {
		Phone *string `json:"phone"`
		Role  string  `json:"role"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if !isAssignable(a.assignableRoles(), body.Role) {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "不支持的角色：所有权只能通过转让流转，不能靠邀请授予"})
		return
	}
	var phone *string
	if body.Phone != nil && strings.TrimSpace(*body.Phone) != "" {
		p := strings.TrimSpace(*body.Phone)
		phone = &p
	}
	if phone != nil && !phoneRe.MatchString(*phone) {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "手机号格式不正确"})
		return
	}
	ss, ok := a.memberStore(w)
	if !ok {
		return
	}
	if phone != nil {
		if ex, _ := ss.FindMemberByPhone(r.Context(), *phone); ex != nil {
			if ex.TenantID == s.TenantID {
				httpx.JSON(w, 200, map[string]any{"ok": false, "error": "该手机号已是本工作区成员"})
			} else {
				httpx.JSON(w, 200, map[string]any{"ok": false, "error": "该手机号已属于其他工作区，无法邀请"})
			}
			return
		}
		if pend, _ := ss.FindPendingInviteByPhone(r.Context(), s.TenantID, *phone); pend != nil {
			httpx.JSON(w, 200, map[string]any{"ok": false, "error": "该手机号已有待处理邀请，请先撤销再重新邀请"})
			return
		}
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	token := base64.RawURLEncoding.EncodeToString(b) // TS: randomBytes(32).toString('base64url')
	inv := store.InviteRecord{TenantID: s.TenantID, Phone: phone, Role: body.Role, Token: token, InvitedBy: s.MemberID, ExpiresAt: time.Now().Add(7 * 24 * time.Hour)}
	if err := ss.CreateInvite(r.Context(), inv); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "token": token})
}

func (a *App) membersRevokeInvite(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireMemberAction(w, s, "member.invite") {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.memberStore(w)
	if !ok {
		return
	}
	done, err := ss.RevokeInvite(r.Context(), s.TenantID, body.ID)
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	if !done {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "邀请不存在或已处理"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) membersChangeRole(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireMemberAction(w, s, "member.role") {
		return
	}
	var body struct {
		MemberID string `json:"memberId"`
		Role     string `json:"role"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if !isAssignable(a.assignableRoles(), body.Role) {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "不支持的角色：所有权只能通过转让流转"})
		return
	}
	ss, ok := a.memberStore(w)
	if !ok {
		return
	}
	target, _ := ss.GetMember(r.Context(), s.TenantID, body.MemberID)
	if target == nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "成员不存在"})
		return
	}
	if target.ID == s.MemberID {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "不能修改自己的角色"})
		return
	}
	if target.Role == "owner" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "所有者角色不可变更，请使用转让所有权"})
		return
	}
	if target.Role == body.Role {
		httpx.JSON(w, 200, map[string]any{"ok": true})
		return
	}
	if err := ss.UpdateMemberRole(r.Context(), target.ID, body.Role); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "message": "已将 " + target.Name + " 设为" + roleLabel[body.Role]})
}

func (a *App) membersSetStatus(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireMemberAction(w, s, "member.suspend") {
		return
	}
	var body struct {
		MemberID string `json:"memberId"`
		Status   string `json:"status"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.Status != "active" && body.Status != "suspended" {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "status 仅支持 active|suspended"})
		return
	}
	ss, ok := a.memberStore(w)
	if !ok {
		return
	}
	target, _ := ss.GetMember(r.Context(), s.TenantID, body.MemberID)
	if target == nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "成员不存在"})
		return
	}
	if target.ID == s.MemberID {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "不能停用自己"})
		return
	}
	if target.Role == "owner" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "不能停用所有者"})
		return
	}
	if err := ss.UpdateMemberStatus(r.Context(), target.ID, body.Status); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) membersRemove(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireMemberAction(w, s, "member.remove") {
		return
	}
	var body struct {
		MemberID string `json:"memberId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.memberStore(w)
	if !ok {
		return
	}
	target, _ := ss.GetMember(r.Context(), s.TenantID, body.MemberID)
	if target == nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "成员不存在"})
		return
	}
	if target.ID == s.MemberID {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "不能移除自己"})
		return
	}
	if target.Role == "owner" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "不能移除所有者，请先转让所有权"})
		return
	}
	if err := ss.DeleteMember(r.Context(), target.ID); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) membersLoginLink(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireMemberAction(w, s, "member.invite") {
		return
	}
	if a.Cfg.Edition == "saas" {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "SaaS 版用短信或微信登录，不提供本机登录链接"})
		return
	}
	if !demoGuard(w, s) {
		return
	}
	var body struct {
		MemberID string `json:"memberId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.memberStore(w)
	if !ok {
		return
	}
	target, _ := ss.GetMember(r.Context(), s.TenantID, body.MemberID)
	if target == nil {
		httpx.JSON(w, 200, map[string]any{"ok": false, "error": "这个成员不存在，或不属于当前团队"})
		return
	}
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	ticket := hex.EncodeToString(b) // TS: randomBytes(24).toString('hex')，5 分钟一次票据（借 VerificationCode）
	if err := ss.CreateLoginTicket(r.Context(), target.ID, ticket, time.Now().Add(5*time.Minute)); err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	base := strings.TrimRight(a.Cfg.SiteURL, "/")
	if base == "" {
		base = "http://localhost:3000"
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "memberName": target.Name, "url": base + "/api/auth/local/magic?t=" + ticket})
}
