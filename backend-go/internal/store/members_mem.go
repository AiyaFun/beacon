package store

import (
	"context"
	"time"
)

func (m *Memory) ListMembers(_ context.Context, tenantID string) ([]MemberRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []MemberRecord
	for _, r := range m.Members {
		if r.TenantID == tenantID {
			out = append(out, r)
		}
	}
	return out, nil
}
func (m *Memory) ListPendingInvites(_ context.Context, tenantID string) ([]InviteRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []InviteRecord
	for _, v := range m.Invites {
		if v.TenantID == tenantID && v.Status == "pending" {
			out = append(out, v)
		}
	}
	return out, nil
}
func (m *Memory) ExpirePendingInvites(_ context.Context, tenantID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	for i, v := range m.Invites {
		if v.TenantID == tenantID && v.Status == "pending" && v.ExpiresAt.Before(now) {
			m.Invites[i].Status = "expired"
		}
	}
	return nil
}
func (m *Memory) FindMemberByPhone(_ context.Context, phone string) (*MemberRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.Members {
		if r.Phone != nil && *r.Phone == phone {
			c := r
			return &c, nil
		}
	}
	return nil, nil
}
func (m *Memory) FindPendingInviteByPhone(_ context.Context, tenantID, phone string) (*InviteRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, v := range m.Invites {
		if v.TenantID == tenantID && v.Phone != nil && *v.Phone == phone && v.Status == "pending" && v.ExpiresAt.After(time.Now()) {
			c := v
			return &c, nil
		}
	}
	return nil, nil
}
func (m *Memory) CreateInvite(_ context.Context, inv InviteRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if inv.ID == "" {
		inv.ID = newCUIDish()
	}
	inv.Status = "pending"
	inv.CreatedAt = time.Now()
	m.Invites = append(m.Invites, inv)
	return nil
}
func (m *Memory) RevokeInvite(_ context.Context, tenantID, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, v := range m.Invites {
		if v.ID == id && v.TenantID == tenantID && v.Status == "pending" {
			m.Invites[i].Status = "revoked"
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) GetMember(_ context.Context, tenantID, memberID string) (*MemberRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.Members {
		if r.ID == memberID && r.TenantID == tenantID {
			c := r
			return &c, nil
		}
	}
	return nil, nil
}
func (m *Memory) UpdateMemberRole(_ context.Context, memberID, role string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.Members {
		if m.Members[i].ID == memberID {
			m.Members[i].Role = role
		}
	}
	return nil
}
func (m *Memory) UpdateMemberStatus(_ context.Context, memberID, status string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.Members {
		if m.Members[i].ID == memberID {
			m.Members[i].Status = status
		}
	}
	if status == "suspended" {
		for tok, s := range m.Sessions {
			if s.MemberID == memberID {
				delete(m.Sessions, tok)
			}
		}
	}
	return nil
}
func (m *Memory) DeleteMember(_ context.Context, memberID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, r := range m.Members {
		if r.ID == memberID {
			m.Members = append(m.Members[:i], m.Members[i+1:]...)
			break
		}
	}
	for tok, s := range m.Sessions {
		if s.MemberID == memberID {
			delete(m.Sessions, tok)
		}
	}
	return nil
}
func (m *Memory) CreateLoginTicket(_ context.Context, memberID, ticket string, expiresAt time.Time) error {
	// 内存版无 VerificationCode 表，仅记录最近票据供测试断言「已签发」（不回显票据值）
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.loginTickets == nil {
		m.loginTickets = map[string]time.Time{}
	}
	m.loginTickets[memberID] = expiresAt
	if m.AuthTickets == nil {
		m.AuthTickets = map[string]MemAuthTicket{}
	}
	m.AuthTickets[ticket] = MemAuthTicket{Phone: "local-login:" + memberID, Purpose: "local-login", ExpiresAt: expiresAt}
	return nil
}

func (m *Memory) FindMemberByAccountID(_ context.Context, accountID string) (*MemberRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.Members {
		if r.AccountID != nil && *r.AccountID == accountID {
			c := r
			return &c, nil
		}
	}
	return nil, nil
}

func (m *Memory) FindMemberByWechatOpenID(_ context.Context, openID string) (*MemberRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.Members {
		if r.WechatOpenID != nil && *r.WechatOpenID == openID {
			c := r
			return &c, nil
		}
	}
	return nil, nil
}

func (m *Memory) SetMemberAccountID(_ context.Context, memberID, accountID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.Members {
		if m.Members[i].ID == memberID {
			m.Members[i].AccountID = &accountID
			return nil
		}
	}
	return nil
}

func (m *Memory) UpdateTenantPlanByAccountID(_ context.Context, accountID, plan string, expiresAt *time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.Members {
		if r.AccountID != nil && *r.AccountID == accountID {
			if m.tenants == nil {
				m.tenants = map[string]*memTenant{}
			}
			tn := m.tenants[r.TenantID]
			if tn == nil {
				tn = &memTenant{}
				m.tenants[r.TenantID] = tn
			}
			tn.Plan = plan
			tn.ExpiresAt = expiresAt
			m.BillingPlan = plan
			m.BillingExpiresAt = expiresAt
			return nil
		}
	}
	return nil
}

func (m *Memory) DeleteMemberByAccountID(_ context.Context, accountID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var deletedMemberID string
	for i, r := range m.Members {
		if r.AccountID != nil && *r.AccountID == accountID {
			deletedMemberID = r.ID
			m.Members = append(m.Members[:i], m.Members[i+1:]...)
			break
		}
	}
	if deletedMemberID != "" {
		for tok, s := range m.Sessions {
			if s.MemberID == deletedMemberID {
				delete(m.Sessions, tok)
			}
		}
	}
	return nil
}

func (m *Memory) MergeMembersByAccountID(_ context.Context, absorbedUID, targetUID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var targetIdx = -1
	var absorbedIdx = -1
	for i, r := range m.Members {
		if r.AccountID != nil {
			if *r.AccountID == targetUID {
				targetIdx = i
			}
			if *r.AccountID == absorbedUID {
				absorbedIdx = i
			}
		}
	}
	if absorbedIdx >= 0 {
		if targetIdx >= 0 {
			m.Members = append(m.Members[:absorbedIdx], m.Members[absorbedIdx+1:]...)
		} else {
			m.Members[absorbedIdx].AccountID = &targetUID
		}
	}
	return nil
}

func (m *Memory) CreateMemberWithAccountID(_ context.Context, tenantID, name string, phone, accountID *string, role string) (*MemberRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if role == "" {
		role = "owner"
	}
	rec := MemberRecord{
		ID:        newCUIDish(),
		TenantID:  tenantID,
		Name:      name,
		Phone:     phone,
		AccountID: accountID,
		Role:      role,
		Status:    "active",
		CreatedAt: time.Now(),
	}
	m.Members = append(m.Members, rec)
	return &rec, nil
}

