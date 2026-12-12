package store

import (
	"context"
	"time"
)

func (m *Memory) GetAutomation(_ context.Context, ws string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.AutomationCfg != nil {
		if v, ok := m.AutomationCfg[ws]; ok {
			return v, nil
		}
	}
	return "{}", nil
}
func (m *Memory) SetAutomation(_ context.Context, ws, cfg string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.AutomationCfg == nil {
		m.AutomationCfg = map[string]string{}
	}
	m.AutomationCfg[ws] = cfg
	return nil
}
func (m *Memory) MemberPassword(_ context.Context, memberID string) (*string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.MemberPasswords == nil {
		// 契约测试可直接种 MemberPasswords；无记录时成员视为存在但未设密码（与 members 冒烟口径一致）
		return nil, true, nil
	}
	if v, ok := m.MemberPasswords[memberID]; ok {
		vv := v
		return &vv, true, nil
	}
	return nil, true, nil
}
func (m *Memory) SetMemberPassword(_ context.Context, memberID, hash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.MemberPasswords == nil {
		m.MemberPasswords = map[string]string{}
	}
	m.MemberPasswords[memberID] = hash
	return nil
}
func (m *Memory) ProvidersList(_ context.Context, tenantID string) ([]KeysProvider, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []KeysProvider{}
	for _, p := range m.KeysProviders {
		if p.TenantID == tenantID {
			out = append(out, p)
		}
	}
	return out, nil
}
func (m *Memory) ProvidersForLLM(_ context.Context, tenantID string) ([]KeysProvider, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []KeysProvider{}
	for _, p := range m.KeysProviders {
		if p.TenantID == tenantID && p.Status != "failed" {
			out = append(out, p)
		}
	}
	return out, nil
}
func (m *Memory) ProviderCreate(_ context.Context, rec KeysProvider) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rec.ID == "" {
		rec.ID = newCUIDish()
	}
	m.KeysProviders = append(m.KeysProviders, rec)
	return rec.ID, nil
}
func (m *Memory) ProviderDelete(_ context.Context, tenantID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, p := range m.KeysProviders {
		if p.ID == id && p.TenantID == tenantID {
			m.KeysProviders = append(m.KeysProviders[:i], m.KeysProviders[i+1:]...)
		}
	}
	return nil
}
func (m *Memory) ProviderSetDefault(_ context.Context, tenantID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, p := range m.KeysProviders {
		if p.TenantID == tenantID {
			m.KeysProviders[i].IsDefault = p.ID == id
		}
	}
	return nil
}
func (m *Memory) ProviderSetRouting(_ context.Context, id, routing string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, p := range m.KeysProviders {
		if p.ID == id {
			m.KeysProviders[i].Routing = routing
		}
	}
	return nil
}
func (m *Memory) PublishCredGet(_ context.Context, accountID, platform string) (*PublishCred, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.PublishCreds {
		if c.AccountID == accountID && c.Platform == platform {
			cc := c
			return &cc, nil
		}
	}
	return nil, nil
}
func (m *Memory) PublishCredUpsert(_ context.Context, accountID, platform, appID, secretEnc string, linkURL *string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, c := range m.PublishCreds {
		if c.AccountID == accountID && c.Platform == platform {
			m.PublishCreds[i].AppID = appID
			m.PublishCreds[i].Status = "untested"
			m.PublishCreds[i].TokenEnc = nil
			m.PublishCreds[i].TokenExpiresAt = nil
			m.PublishCreds[i].ExternalUID = nil
			return nil
		}
	}
	m.PublishCreds = append(m.PublishCreds, PublishCred{ID: newCUIDish(), AccountID: accountID, Platform: platform, AppID: appID, Status: "untested"})
	return nil
}
func (m *Memory) PublishCredDelete(_ context.Context, accountID, platform string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, c := range m.PublishCreds {
		if c.AccountID == accountID && c.Platform == platform {
			m.PublishCreds = append(m.PublishCreds[:i], m.PublishCreds[i+1:]...)
		}
	}
	return nil
}
func (m *Memory) BotGet(_ context.Context, ws, id string) (*BotRec, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, b := range m.BotIntegrations {
		if b.ID == id && b.WorkspaceID == ws {
			c := b
			return &c, nil
		}
	}
	return nil, nil
}
func (m *Memory) BotByInboundKey(_ context.Context, key string) (*BotRec, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, b := range m.BotIntegrations {
		if b.InboundKey != nil && *b.InboundKey == key {
			c := b
			return &c, nil
		}
	}
	return nil, nil
}
func (m *Memory) BotCreate(_ context.Context, rec BotRec) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rec.ID == "" {
		rec.ID = newCUIDish()
	}
	rec.Enabled = true
	m.BotIntegrations = append(m.BotIntegrations, rec)
	return rec.ID, nil
}
func (m *Memory) BotUpdate(_ context.Context, id string, rec BotRec) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, b := range m.BotIntegrations {
		if b.ID == id {
			rec.ID = id
			rec.WorkspaceID = b.WorkspaceID
			rec.Enabled = b.Enabled
			m.BotIntegrations[i] = rec
		}
	}
	return nil
}
func (m *Memory) BotToggle(_ context.Context, ws, id string, enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, b := range m.BotIntegrations {
		if b.ID == id && b.WorkspaceID == ws {
			m.BotIntegrations[i].Enabled = enabled
		}
	}
	return nil
}
func (m *Memory) BotDelete(_ context.Context, ws, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, b := range m.BotIntegrations {
		if b.ID == id && b.WorkspaceID == ws {
			m.BotIntegrations = append(m.BotIntegrations[:i], m.BotIntegrations[i+1:]...)
		}
	}
	return nil
}
func (m *Memory) BotSetAgent(_ context.Context, ws, id string, templateID *string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, b := range m.BotIntegrations {
		if b.ID == id && b.WorkspaceID == ws {
			m.BotIntegrations[i].AgentTemplateID = templateID
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) ShellSave(_ context.Context, ws string, enabled bool, allowJSON string, root *string, mode string, timeoutSec int, cdp *string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ShellCfg == nil {
		m.ShellCfg = map[string]string{}
	}
	m.ShellCfg[ws] = allowJSON
	return nil
}
func (m *Memory) SetBrowserCdp(_ context.Context, ws string, cdp *string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ShellCfg == nil {
		m.ShellCfg = map[string]string{}
	}
	if cdp == nil {
		m.ShellCfg[ws+":cdp"] = ""
	} else {
		m.ShellCfg[ws+":cdp"] = *cdp
	}
	return nil
}
func (m *Memory) IngestFindReusable(_ context.Context, ws, memberID, label string) (*IngestTok, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.IngestTokens) - 1; i >= 0; i-- {
		t := m.IngestTokens[i]
		if t.WorkspaceID == ws && t.MemberID != nil && *t.MemberID == memberID && t.Label == label && !t.Revoked {
			c := t
			return &c, nil
		}
	}
	return nil, nil
}
func (m *Memory) IngestCreate(_ context.Context, rec IngestTok) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rec.ID == "" {
		rec.ID = newCUIDish()
	}
	m.IngestTokens = append(m.IngestTokens, rec)
	return rec.ID, nil
}
func (m *Memory) IngestCapRevoke(_ context.Context, ws string, keep int, note string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	active := []int{}
	for i, t := range m.IngestTokens {
		if t.WorkspaceID == ws && !t.Revoked {
			active = append(active, i)
		}
	}
	// active 按 created 顺序（追加即时间序），保留最后 keep 枚
	if len(active) > keep {
		for _, i := range active[:len(active)-keep] {
			m.IngestTokens[i].Revoked = true
		}
	}
	return nil
}
func (m *Memory) IngestRevoke(_ context.Context, ws, id, note string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, t := range m.IngestTokens {
		if t.ID == id && t.WorkspaceID == ws && !t.Revoked {
			m.IngestTokens[i].Revoked = true
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) IngestRevokeAll(_ context.Context, ws, note string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for i, t := range m.IngestTokens {
		if t.WorkspaceID == ws && !t.Revoked {
			m.IngestTokens[i].Revoked = true
			n++
		}
	}
	return n, nil
}
func (m *Memory) ClearWorkspaceIngestToken(_ context.Context, ws string) error { return nil }
func (m *Memory) MemberByPhone(_ context.Context, phone string) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, p := range m.MemberPhones {
		if p == phone {
			return id, true, nil
		}
	}
	return "", false, nil
}
func (m *Memory) MemberLoginWays(_ context.Context, memberID string) (*string, *string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var phone, wechat *string
	if m.MemberPhones != nil {
		if v, ok := m.MemberPhones[memberID]; ok {
			phone = &v
		}
	}
	if m.MemberWechats != nil {
		if v, ok := m.MemberWechats[memberID]; ok {
			wechat = &v
		}
	}
	return phone, wechat, true, nil
}
func (m *Memory) SetMemberPhone(_ context.Context, memberID string, phone *string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.MemberPhones == nil {
		m.MemberPhones = map[string]string{}
	}
	if phone == nil {
		delete(m.MemberPhones, memberID)
	} else {
		m.MemberPhones[memberID] = *phone
	}
	return nil
}
func (m *Memory) SetMemberWechat(_ context.Context, memberID string, openID *string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.MemberWechats == nil {
		m.MemberWechats = map[string]string{}
	}
	if openID == nil {
		delete(m.MemberWechats, memberID)
	} else {
		m.MemberWechats[memberID] = *openID
	}
	return nil
}
func (m *Memory) LatestCode(_ context.Context, phone string) (*CodeRec, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.Codes) - 1; i >= 0; i-- {
		c := m.Codes[i]
		if c.Phone == phone && !c.Consumed && c.ExpiresAt.After(time.Now()) {
			return &CodeRec{ID: c.ID, Code: c.Code, Attempts: c.Attempts}, nil
		}
	}
	return nil, nil
}
func (m *Memory) ClaimCodeAttempt(_ context.Context, id string, maxAttempts int) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, c := range m.Codes {
		if c.ID == id && !c.Consumed && c.Attempts < maxAttempts {
			m.Codes[i].Attempts++
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) ConsumeCode(_ context.Context, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, c := range m.Codes {
		if c.ID == id && !c.Consumed {
			m.Codes[i].Consumed = true
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) CreateCode(_ context.Context, phone, code, purpose string, expires time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Codes = append(m.Codes, MemCode{ID: newCUIDish(), Phone: phone, Code: code, Purpose: purpose, ExpiresAt: expires})
	return nil
}

func (m *Memory) ProviderSetAPIKeyEnc(_ context.Context, id, apiKeyEnc string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, p := range m.KeysProviders {
		if p.ID == id {
			m.KeysProviders[i].APIKeyEnc = apiKeyEnc
		}
	}
	return nil
}
