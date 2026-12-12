package store

import (
	"context"
	"time"
)

func (m *Memory) GetTemplate(_ context.Context, id string) (*WfTemplateRec, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.WfTemplates {
		if t.ID == id {
			c := t
			return &c, nil
		}
	}
	return nil, nil
}
func (m *Memory) TemplateVisible(ctx context.Context, tenantID, id string, enabledOnly bool) (*WfTemplateRec, error) {
	t, _ := m.GetTemplate(ctx, id)
	if t == nil {
		return nil, nil
	}
	if enabledOnly && !t.Enabled {
		return nil, nil
	}
	if t.IsBuiltin || (t.TenantID != nil && *t.TenantID == tenantID) {
		return t, nil
	}
	return nil, nil
}
func (m *Memory) TemplateSlugVisible(ctx context.Context, tenantID, slug string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.WfTemplates {
		if t.Slug == slug && t.Enabled && (t.IsBuiltin || (t.TenantID != nil && *t.TenantID == tenantID)) {
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) InstallTemplate(_ context.Context, tenantID, templateID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.WfInstalls == nil {
		m.WfInstalls = map[string]bool{}
	}
	m.WfInstalls[tenantID+"|"+templateID] = true
	return nil
}
func (m *Memory) UninstallTemplate(_ context.Context, tenantID, templateID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.WfInstalls[tenantID+"|"+templateID] = false
	return nil
}
func (m *Memory) SlugExists(_ context.Context, slug string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.WfTemplates {
		if t.Slug == slug {
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) CreateTemplate(_ context.Context, rec WfTemplateRec) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rec.ID == "" {
		rec.ID = newCUIDish()
	}
	m.WfTemplates = append(m.WfTemplates, rec)
	return rec.ID, nil
}
func (m *Memory) SetTemplatePersona(_ context.Context, id, persona string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, t := range m.WfTemplates {
		if t.ID == id {
			m.WfTemplates[i].Persona = persona
		}
	}
	return nil
}
func (m *Memory) DeleteTemplate(_ context.Context, tenantID, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, t := range m.WfTemplates {
		if t.ID == id && !t.IsBuiltin && t.TenantID != nil && *t.TenantID == tenantID {
			m.WfTemplates = append(m.WfTemplates[:i], m.WfTemplates[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) LedgerSet(_ context.Context, ws, slug, key, value string) (bool, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if value == "" {
		for i, e := range m.Ledger {
			if e.WorkspaceID == ws && e.BotSlug == slug && e.Kind == "kv" && e.Key == key {
				m.Ledger = append(m.Ledger[:i], m.Ledger[i+1:]...)
				break
			}
		}
		return true, false, nil
	}
	n := 0
	found := false
	for _, e := range m.Ledger {
		if e.WorkspaceID == ws && e.BotSlug == slug && e.Kind == "kv" {
			n++
			if e.Key == key {
				found = true
			}
		}
	}
	if !found && n >= 30 {
		return false, true, nil
	}
	for i, e := range m.Ledger {
		if e.WorkspaceID == ws && e.BotSlug == slug && e.Kind == "kv" && e.Key == key {
			m.Ledger[i].Value = value
			m.Ledger[i].UpdatedAt = time.Now()
			return false, false, nil
		}
	}
	m.Ledger = append(m.Ledger, LedgerRec{ws, slug, "kv", key, value, time.Now()})
	return false, false, nil
}
func (m *Memory) LedgerClearSeen(_ context.Context, ws, slug string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	out := m.Ledger[:0]
	for _, e := range m.Ledger {
		if e.WorkspaceID == ws && e.BotSlug == slug && e.Kind == "seen" {
			n++
			continue
		}
		out = append(out, e)
	}
	m.Ledger = out
	return n, nil
}
func (m *Memory) KnowledgeBind(_ context.Context, rec KnowledgeRec) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, b := range m.Knowledge {
		if b.WorkspaceID == rec.WorkspaceID && b.TemplateID == rec.TemplateID && b.SourceType == rec.SourceType && b.SourceID == rec.SourceID {
			m.Knowledge[i].Purpose = rec.Purpose
			m.Knowledge[i].Priority = rec.Priority
			m.Knowledge[i].Enabled = true
			return b.ID, nil
		}
	}
	if rec.ID == "" {
		rec.ID = newCUIDish()
	}
	rec.Enabled = true
	m.Knowledge = append(m.Knowledge, rec)
	return rec.ID, nil
}
func (m *Memory) KnowledgeSetEnabled(_ context.Context, ws, id string, enabled bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, b := range m.Knowledge {
		if b.ID == id && b.WorkspaceID == ws {
			m.Knowledge[i].Enabled = enabled
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) KnowledgeRemove(_ context.Context, ws, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, b := range m.Knowledge {
		if b.ID == id && b.WorkspaceID == ws {
			m.Knowledge = append(m.Knowledge[:i], m.Knowledge[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) KnowledgeMaterialTypeExists(_ context.Context, ws, typ string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	accs := map[string]bool{}
	for _, a := range m.Accounts[ws] {
		accs[a.ID] = true
	}
	for _, mt := range m.Materials {
		if accs[mt.AccountID] && mt.Type == typ {
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) KnowledgeItemExists(_ context.Context, ws, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, it := range m.Inspirations {
		if it.ID == id && it.WorkspaceID == ws {
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) PresetCreate(_ context.Context, rec PresetRec) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rec.ID == "" {
		rec.ID = newCUIDish()
	}
	rec.Enabled = true
	m.Presets = append(m.Presets, rec)
	return rec.ID, nil
}
func (m *Memory) PresetUpdate(_ context.Context, rec PresetRec) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, pr := range m.Presets {
		if pr.ID == rec.ID && pr.WorkspaceID == rec.WorkspaceID {
			m.Presets[i].Title = rec.Title
			m.Presets[i].Goal = rec.Goal
			m.Presets[i].AgentTemplateID = rec.AgentTemplateID
			m.Presets[i].AuthMode = rec.AuthMode
			m.Presets[i].PreauthorizedTools = rec.PreauthorizedTools
			m.Presets[i].ProviderID = rec.ProviderID
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) PresetToggle(_ context.Context, ws, id string, enabled bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, pr := range m.Presets {
		if pr.ID == id && pr.WorkspaceID == ws {
			m.Presets[i].Enabled = enabled
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) PresetDelete(_ context.Context, ws, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, pr := range m.Presets {
		if pr.ID == id && pr.WorkspaceID == ws {
			m.Presets = append(m.Presets[:i], m.Presets[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) PresetFind(_ context.Context, ws, id string) (*PresetRec, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, pr := range m.Presets {
		if pr.ID == id && pr.WorkspaceID == ws {
			c := pr
			return &c, nil
		}
	}
	return nil, nil
}
func (m *Memory) PresetFindByTemplateTitle(_ context.Context, ws, templateID, title string) (*PresetRec, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, pr := range m.Presets {
		if pr.WorkspaceID == ws && pr.AgentTemplateID != nil && *pr.AgentTemplateID == templateID && pr.Title == title {
			c := pr
			return &c, nil
		}
	}
	return nil, nil
}
func (m *Memory) PresetEnable(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, pr := range m.Presets {
		if pr.ID == id {
			m.Presets[i].Enabled = true
		}
	}
	return nil
}
func (m *Memory) ProviderExists(_ context.Context, tenantID, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.Providers {
		if p.ID == id && p.TenantID == tenantID && p.Status != "failed" {
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) ScheduleCount(_ context.Context, ws string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, sc := range m.Schedules {
		if sc.WorkspaceID == ws {
			n++
		}
	}
	return n, nil
}
func (m *Memory) ScheduleCreate(_ context.Context, rec ScheduleRec) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rec.ID == "" {
		rec.ID = newCUIDish()
	}
	rec.Enabled = true
	m.Schedules = append(m.Schedules, rec)
	return rec.ID, nil
}
func (m *Memory) ScheduleGet(_ context.Context, ws, id string) (*ScheduleRec, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, sc := range m.Schedules {
		if sc.ID == id && sc.WorkspaceID == ws {
			c := sc
			return &c, nil
		}
	}
	return nil, nil
}
func (m *Memory) ScheduleSetProvider(_ context.Context, ws, id string, provider *string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, sc := range m.Schedules {
		if sc.ID == id && sc.WorkspaceID == ws {
			m.Schedules[i].ProviderID = provider
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) ScheduleToggle(_ context.Context, ws, id string, enabled bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, sc := range m.Schedules {
		if sc.ID == id && sc.WorkspaceID == ws {
			m.Schedules[i].Enabled = enabled
			if enabled {
				m.Schedules[i].FailStreak = 0
				m.Schedules[i].LastError = nil
			}
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) ScheduleDelete(_ context.Context, ws, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, sc := range m.Schedules {
		if sc.ID == id && sc.WorkspaceID == ws {
			m.Schedules = append(m.Schedules[:i], m.Schedules[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) ScheduleSkipToday(_ context.Context, ws, id, today string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, sc := range m.Schedules {
		if sc.ID == id && sc.WorkspaceID == ws {
			if sc.LastRunDay != nil && *sc.LastRunDay == today {
				return false, nil
			}
			m.Schedules[i].LastRunDay = &today
			st := "skipped_manual"
			m.Schedules[i].LastStatus = &st
			m.Schedules[i].LastError = nil
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) ScheduleFindByPreset(_ context.Context, ws, presetID string) (*ScheduleRec, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, sc := range m.Schedules {
		if sc.WorkspaceID == ws && sc.TargetKind == "task" && sc.TaskPresetID != nil && *sc.TaskPresetID == presetID {
			c := sc
			return &c, nil
		}
	}
	return nil, nil
}
func (m *Memory) ScheduleEnable(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, sc := range m.Schedules {
		if sc.ID == id {
			m.Schedules[i].Enabled = true
			m.Schedules[i].FailStreak = 0
		}
	}
	return nil
}
func (m *Memory) WorkflowInstallEnabled(_ context.Context, tenantID, templateID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.WfInstalls[tenantID+"|"+templateID], nil
}

func (m *Memory) ScheduleMarkDispatched(_ context.Context, ws, id, today string, countsAsToday bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, sc := range m.Schedules {
		if sc.ID == id && sc.WorkspaceID == ws {
			st := "running"
			m.Schedules[i].LastStatus = &st
			m.Schedules[i].LastError = nil
			if countsAsToday {
				m.Schedules[i].LastRunDay = &today
			}
			return true, nil
		}
	}
	return false, nil
}

func (m *Memory) ScheduleSetLastStatus(_ context.Context, ws, id, status string, errText *string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, sc := range m.Schedules {
		if sc.ID == id && sc.WorkspaceID == ws {
			m.Schedules[i].LastStatus = &status
			m.Schedules[i].LastError = errText
			return true, nil
		}
	}
	return false, nil
}
