package store

import (
	"context"
	"time"
)

func (m *Memory) ResolveSession(_ context.Context, token, preferredAccountID string) (*Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Sessions == nil {
		return nil, nil
	}
	if s, ok := m.Sessions[token]; ok {
		if exp, has := m.SessionExpiry[token]; has {
			if time.Now().After(exp) {
				return nil, nil
			}
			if s.TenantID != DemoTenantID && time.Until(exp) < SessionTTL/2 {
				m.SessionExpiry[token] = time.Now().Add(SessionTTL)
			}
		}
		c := s
		if preferredAccountID != "" {
			for _, a := range m.Accounts[c.WorkspaceID] {
				if a.ID == preferredAccountID {
					c.AccountID = preferredAccountID
					break
				}
			}
		}
		return &c, nil
	}
	return nil, nil
}
func (m *Memory) ListNotifications(_ context.Context, workspaceID, memberID string, take int) ([]Notification, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Notification
	unread := 0
	for _, n := range m.Notifications {
		out = append(out, n)
		if !n.Read {
			unread++
		}
	}
	if len(out) > take {
		out = out[:take]
	}
	if out == nil {
		out = []Notification{}
	}
	return out, unread, nil
}
func (m *Memory) MarkNotificationsRead(_ context.Context, workspaceID string, id *string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.Notifications {
		if id == nil || m.Notifications[i].ID == *id {
			m.Notifications[i].Read = true
		}
	}
	return nil
}
