package store

import "context"

// MemberBinding 企业应用身份绑定行（Member.oaIdentity = "<provider>:<openId>"，大小写敏感不转小写）。
type MemberBinding struct {
	MemberID, TenantID, Name, Role, Status string
}

// MemberBindingByOaIdentity 按合成身份查 active 成员（对位 TS memberByOaIdentity；查不到回 nil）。
func (m *Memory) MemberBindingByOaIdentity(_ context.Context, identity string) (*MemberBinding, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.Members {
		if r.OaIdentity != nil && *r.OaIdentity == identity {
			return &MemberBinding{MemberID: r.ID, TenantID: r.TenantID, Name: r.Name, Role: r.Role, Status: r.Status}, nil
		}
	}
	return nil, nil
}

func (p *Postgres) MemberBindingByOaIdentity(ctx context.Context, identity string) (*MemberBinding, error) {
	var b MemberBinding
	err := p.Pool.QueryRow(ctx, `SELECT id,"tenantId",COALESCE(name,''),COALESCE(role,''),COALESCE(status,'active') FROM "Member" WHERE "oaIdentity"=$1 AND COALESCE(status,'active')='active'`, identity).Scan(&b.MemberID, &b.TenantID, &b.Name, &b.Role, &b.Status)
	if err != nil {
		return nil, nil
	}
	return &b, nil
}
