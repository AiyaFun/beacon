package store

import (
	"context"
	"sort"
	"time"
)

func (m *Memory) ListApiTokens(_ context.Context, memberID string) ([]ApiTokenRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []ApiTokenRow
	for _, r := range m.ApiTokens {
		if r.MemberID != memberID || r.RevokedAt != nil {
			continue
		}
		tok := r.Token
		if len(tok) > 12 {
			tok = tok[:12]
		}
		out = append(out, ApiTokenRow{ID: r.ID, Label: r.Label, Prefix: tok + "…", CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (m *Memory) IssueApiToken(_ context.Context, memberID, label, token string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := newCUIDish()
	m.ApiTokens = append(m.ApiTokens, ApiTokenRecord{ID: id, Token: token, MemberID: memberID, Label: label, CreatedAt: time.Now()})
	// 同步 Bearer 索引，便于契约测试验证「签发即可用、吊销即失效」
	m.API[token] = APIPrincipal{TokenID: id, MemberID: memberID, Role: "owner", Status: "active"}
	return id, nil
}

func (m *Memory) RevokeApiToken(_ context.Context, memberID, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, r := range m.ApiTokens {
		if r.ID == id && r.MemberID == memberID && r.RevokedAt == nil {
			now := time.Now()
			m.ApiTokens[i].RevokedAt = &now
			delete(m.API, r.Token)
			return true, nil
		}
	}
	return false, nil
}
