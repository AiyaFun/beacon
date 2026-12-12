package store

// 会话签发与登录票据消费（轮6 auth 域，只写代码不切流量）。
// 与 TS lib/auth.ts createSession 同格式：token=32 字节随机 base64url 明文存 AuthSession，
// TTL 90 天；票据借 VerificationCode 表（purpose + phone 前缀），原子消费防并发重放。

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"time"
)

// SessionTTL 会话寿命（90 天，与 TS SESSION_TTL_MS / AUTH_COOKIE_MAX_AGE_S 配对）。
const SessionTTL = 90 * 24 * time.Hour

type AuthIssueStore interface {
	CreateAuthSession(ctx context.Context, memberID, userAgent string, ttl time.Duration) (string, error)
	DestroyAuthSession(ctx context.Context, token string) error
	// ConsumeLoginTicket 原子消费一次性票据：回 phone 列原值（oa-login:<identity> / local-login:<memberId>）。
	ConsumeLoginTicket(ctx context.Context, purpose, code string) (phone string, ok bool, err error)
	MemberByWechatOpenID(ctx context.Context, openID string) (*MemberBinding, error)
	// ProvisionWechatUser 微信首登自动建号（对位 TS provisionNewWechatUser）：新开租户(trial 30 天)+主工作区+owner 成员+起始账号，一个事务落齐。
	ProvisionWechatUser(ctx context.Context, openID, nickname string) (*MemberBinding, error)
	BindWechatOpenID(ctx context.Context, memberID, openID string) error
	FeishuIntegration(ctx context.Context) (inboundKey, secretsEnc string, found bool, err error)
	JoinMemberByInvite(ctx context.Context, inviteToken, identity, displayName, legalVersion string) (memberID string, ok bool, err error)
	PublishCredSecret(ctx context.Context, accountID, platform string) (appID, secretEnc string, found bool, err error)
	SavePublishToken(ctx context.Context, accountID, platform, token string, expiresAt *time.Time) error
}

func newSessionToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (p *Postgres) CreateAuthSession(ctx context.Context, memberID, userAgent string, ttl time.Duration) (string, error) {
	token, err := newSessionToken()
	if err != nil {
		return "", err
	}
	if ttl <= 0 {
		ttl = SessionTTL
	}
	ua := userAgent
	if len([]rune(ua)) > 200 {
		ua = string([]rune(ua)[:200])
	}
	var uaPtr *string
	if ua != "" {
		uaPtr = &ua
	}
	_, err = p.Pool.Exec(ctx, `INSERT INTO "AuthSession"(id,token,"memberId","userAgent","expiresAt") VALUES($1,$2,$3,$4,$5)`,
		newCUIDish(), token, memberID, uaPtr, time.Now().Add(ttl))
	if err != nil {
		return "", err
	}
	return token, nil
}

func (p *Postgres) DestroyAuthSession(ctx context.Context, token string) error {
	_, err := p.Pool.Exec(ctx, `DELETE FROM "AuthSession" WHERE token=$1`, token)
	return err
}

func (p *Postgres) ConsumeLoginTicket(ctx context.Context, purpose, code string) (string, bool, error) {
	var id, phone string
	err := p.Pool.QueryRow(ctx, `SELECT id,phone FROM "VerificationCode" WHERE code=$1 AND purpose=$2 AND consumed=false AND "expiresAt">now() ORDER BY "createdAt" DESC LIMIT 1`, code, purpose).Scan(&id, &phone)
	if err != nil {
		return "", false, nil
	}
	tag, err := p.Pool.Exec(ctx, `UPDATE "VerificationCode" SET consumed=true WHERE id=$1 AND consumed=false`, id)
	if err != nil {
		return "", false, err
	}
	if tag.RowsAffected() == 0 {
		return "", false, nil // 并发下被先消费
	}
	return phone, true, nil
}

func (p *Postgres) MemberByWechatOpenID(ctx context.Context, openID string) (*MemberBinding, error) {
	var b MemberBinding
	err := p.Pool.QueryRow(ctx, `SELECT id,"tenantId",COALESCE(name,''),COALESCE(role,''),COALESCE(status,'active') FROM "Member" WHERE "wechatOpenId"=$1`, openID).Scan(&b.MemberID, &b.TenantID, &b.Name, &b.Role, &b.Status)
	if err != nil {
		return nil, nil
	}
	return &b, nil
}

// TrialDays 注册试用天数（对位 TS TRIAL_DAYS=30，lib/pay/pricing.ts）。
const TrialDays = 30

const emptyPersonaJSON = "{\"identity\":\"\",\"audience\":\"\",\"valueProp\":\"\",\"canDo\":[],\"cantDo\":[],\"tone\":\"\",\"platforms\":[]}"

func (p *Postgres) ProvisionWechatUser(ctx context.Context, openID, nickname string) (*MemberBinding, error) {
	displayName := nickname
	if displayName == "" {
		displayName = "微信用户"
	}
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	tenantID, wsID, memberID, accID := newCUIDish(), newCUIDish(), newCUIDish(), newCUIDish()
	if _, err := tx.Exec(ctx, `INSERT INTO "Tenant"(id,name,plan,"planExpiresAt") VALUES($1,$2,'trial',$3)`,
		tenantID, displayName+" 的工作室", time.Now().Add(TrialDays*24*time.Hour)); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO "Workspace"(id,"tenantId",name) VALUES($1,$2,'主工作区')`, wsID, tenantID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO "Member"(id,"tenantId",name,"wechatOpenId",role,status) VALUES($1,$2,$3,$4,'owner','active')`,
		memberID, tenantID, displayName, openID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO "CreatorAccount"(id,"workspaceId",name,platform,"personaCard","styleFingerprint") VALUES($1,$2,'我的账号','multi',$3,'{"voice":[],"format":[],"topic":[]}')`,
		accID, wsID, emptyPersonaJSON); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &MemberBinding{MemberID: memberID, TenantID: tenantID, Name: displayName, Role: "owner", Status: "active"}, nil
}

func (p *Postgres) BindWechatOpenID(ctx context.Context, memberID, openID string) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "Member" SET "wechatOpenId"=$2 WHERE id=$1`, memberID, openID)
	return err
}

func (p *Postgres) FeishuIntegration(ctx context.Context) (string, string, bool, error) {
	var inbound *string
	var secrets string
	err := p.Pool.QueryRow(ctx, `SELECT "inboundKey",COALESCE("secretsEnc",'') FROM "BotIntegration" WHERE provider='feishu' AND enabled=true ORDER BY "createdAt" ASC LIMIT 1`).Scan(&inbound, &secrets)
	if err != nil || inbound == nil || *inbound == "" {
		return "", "", false, nil
	}
	return *inbound, secrets, true, nil
}

func (p *Postgres) JoinMemberByInvite(ctx context.Context, inviteToken, identity, displayName, legalVersion string) (string, bool, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback(ctx)
	var invID, tenantID, role string
	err = tx.QueryRow(ctx, `SELECT id,"tenantId",role FROM "Invite" WHERE token=$1 AND status='pending' AND "expiresAt">now()`, inviteToken).Scan(&invID, &tenantID, &role)
	if err != nil {
		return "", false, nil
	}
	tag, err := tx.Exec(ctx, `UPDATE "Invite" SET status='accepted',"acceptedAt"=now() WHERE id=$1 AND status='pending'`, invID)
	if err != nil || tag.RowsAffected() == 0 {
		return "", false, err
	}
	name := displayName
	if name == "" {
		name = "同事"
	}
	memberID := newCUIDish()
	_, err = tx.Exec(ctx, `INSERT INTO "Member"(id,"tenantId",name,role,status,"oaIdentity","consentAt","consentVersion") VALUES($1,$2,$3,$4,'active',$5,now(),$6)`,
		memberID, tenantID, name, role, identity, legalVersion)
	if err != nil {
		return "", false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", false, err
	}
	return memberID, true, nil
}

func (p *Postgres) PublishCredSecret(ctx context.Context, accountID, platform string) (string, string, bool, error) {
	var appID, secret string
	err := p.Pool.QueryRow(ctx, `SELECT COALESCE("appId",''),COALESCE("appSecretEnc",'') FROM "PublishCredential" WHERE "accountId"=$1 AND platform=$2`, accountID, platform).Scan(&appID, &secret)
	if err != nil {
		return "", "", false, nil
	}
	return appID, secret, true, nil
}

func (p *Postgres) SavePublishToken(ctx context.Context, accountID, platform, token string, expiresAt *time.Time) error {
	_, err := p.Pool.Exec(ctx, `UPDATE "PublishCredential" SET "tokenEnc"=$3,"tokenExpiresAt"=$4,status='ok',"lastError"=NULL WHERE "accountId"=$1 AND platform=$2`,
		accountID, platform, token, expiresAt)
	return err
}

// ── Memory ──

type MemAuthTicket struct {
	Phone     string
	Purpose   string
	ExpiresAt time.Time
	Consumed  bool
}

func (m *Memory) CreateAuthSession(_ context.Context, memberID, _ string, ttl time.Duration) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	token, err := newSessionToken()
	if err != nil {
		return "", err
	}
	if ttl <= 0 {
		ttl = SessionTTL
	}
	if m.Sessions == nil {
		m.Sessions = map[string]Session{}
	}
	if m.SessionExpiry == nil {
		m.SessionExpiry = map[string]time.Time{}
	}
	s := Session{MemberID: memberID}
	for _, r := range m.Members {
		if r.ID == memberID {
			s.TenantID, s.MemberName, s.Role = r.TenantID, r.Name, r.Role
		}
	}
	for _, ws := range m.Workspaces {
		if ws.TenantID == s.TenantID {
			s.WorkspaceID = ws.ID
			break
		}
	}
	if accs := m.Accounts[s.WorkspaceID]; len(accs) > 0 {
		s.AccountID = accs[0].ID
	}
	m.Sessions[token] = s
	m.SessionExpiry[token] = time.Now().Add(ttl)
	return token, nil
}

func (m *Memory) DestroyAuthSession(_ context.Context, token string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.Sessions, token)
	delete(m.SessionExpiry, token)
	return nil
}

func (m *Memory) ConsumeLoginTicket(_ context.Context, purpose, code string) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.AuthTickets[code]
	if !ok || t.Purpose != purpose || t.Consumed || time.Now().After(t.ExpiresAt) {
		return "", false, nil
	}
	t.Consumed = true
	m.AuthTickets[code] = t
	return t.Phone, true, nil
}

func (m *Memory) MemberByWechatOpenID(_ context.Context, openID string) (*MemberBinding, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.Members {
		if r.WechatOpenID != nil && *r.WechatOpenID == openID {
			return &MemberBinding{MemberID: r.ID, TenantID: r.TenantID, Name: r.Name, Role: r.Role, Status: r.Status}, nil
		}
	}
	return nil, nil
}

func (m *Memory) ProvisionWechatUser(_ context.Context, openID, nickname string) (*MemberBinding, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	displayName := nickname
	if displayName == "" {
		displayName = "微信用户"
	}
	tenantID, wsID, memberID, accID := newCUIDish(), newCUIDish(), newCUIDish(), newCUIDish()
	if m.Workspaces == nil {
		m.Workspaces = map[string]Workspace{}
	}
	if m.Accounts == nil {
		m.Accounts = map[string][]Account{}
	}
	m.Workspaces[wsID] = Workspace{ID: wsID, TenantID: tenantID, Name: "主工作区"}
	oid := openID
	m.Members = append(m.Members, MemberRecord{ID: memberID, TenantID: tenantID, Name: displayName, Role: "owner", Status: "active", WechatOpenID: &oid})
	m.Accounts[wsID] = []Account{{ID: accID, Name: "我的账号", Platform: "multi", Status: "active"}}
	if m.TenantPlanSeed == nil {
		m.TenantPlanSeed = map[string]struct {
			Plan      string
			ExpiresAt *time.Time
		}{}
	}
	exp := time.Now().Add(TrialDays * 24 * time.Hour)
	m.TenantPlanSeed[tenantID] = struct {
		Plan      string
		ExpiresAt *time.Time
	}{Plan: "trial", ExpiresAt: &exp}
	return &MemberBinding{MemberID: memberID, TenantID: tenantID, Name: displayName, Role: "owner", Status: "active"}, nil
}

func (m *Memory) BindWechatOpenID(_ context.Context, memberID, openID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, r := range m.Members {
		if r.ID == memberID {
			m.Members[i].WechatOpenID = &openID
		}
	}
	return nil
}

func (m *Memory) FeishuIntegration(_ context.Context) (string, string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, b := range m.BotIntegrations {
		if b.Provider == "feishu" && b.Enabled && b.InboundKey != nil && *b.InboundKey != "" {
			return *b.InboundKey, b.SecretsEnc, true, nil
		}
	}
	return "", "", false, nil
}

func (m *Memory) JoinMemberByInvite(_ context.Context, inviteToken, identity, displayName, _ string) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, iv := range m.Invites {
		if iv.Token == inviteToken && iv.Status == "pending" && time.Now().Before(iv.ExpiresAt) {
			m.Invites[i].Status = "accepted"
			name := displayName
			if name == "" {
				name = "同事"
			}
			id := newCUIDish()
			ident := identity
			m.Members = append(m.Members, MemberRecord{ID: id, TenantID: iv.TenantID, Name: name, Role: iv.Role, Status: "active", OaIdentity: &ident})
			return id, true, nil
		}
	}
	return "", false, nil
}

func (m *Memory) PublishCredSecret(_ context.Context, accountID, platform string) (string, string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.PublishCreds {
		if c.AccountID == accountID && c.Platform == platform {
			secret := ""
			if c.TokenEnc != nil {
				secret = *c.TokenEnc
			}
			return c.AppID, secret, true, nil
		}
	}
	return "", "", false, nil
}

func (m *Memory) SavePublishToken(_ context.Context, accountID, platform, token string, expiresAt *time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, c := range m.PublishCreds {
		if c.AccountID == accountID && c.Platform == platform {
			m.PublishCreds[i].TokenEnc = &token
			m.PublishCreds[i].TokenExpiresAt = expiresAt
			m.PublishCreds[i].Status = "ok"
		}
	}
	return nil
}
