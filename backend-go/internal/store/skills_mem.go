package store

import "context"

func (m *Memory) GetSkill(_ context.Context, id string) (*ContentSkillRec, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.Skills {
		if s.ID == id {
			c := s
			return &c, nil
		}
	}
	return nil, nil
}
func (m *Memory) ExportSkill(_ context.Context, tenantID, id string) (*ContentSkillRec, error) {
	s, _ := m.GetSkill(nil, id)
	if s == nil {
		return nil, nil
	}
	if s.IsBuiltin || (s.TenantID != nil && *s.TenantID == tenantID) {
		return s, nil
	}
	return nil, nil
}
func (m *Memory) InstallSkill(_ context.Context, tenantID, skillID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.SkillInstalls == nil {
		m.SkillInstalls = map[string]bool{}
	}
	m.SkillInstalls[tenantID+"|"+skillID] = true
	return nil
}
func (m *Memory) UninstallSkill(_ context.Context, tenantID, skillID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.SkillInstalls, tenantID+"|"+skillID)
	return nil
}
func (m *Memory) CreateSkill(_ context.Context, rec ContentSkillRec) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rec.ID == "" {
		rec.ID = newCUIDish()
	}
	m.Skills = append(m.Skills, rec)
	return rec.ID, nil
}
func (m *Memory) DeleteProcedure(_ context.Context, ws, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, p := range m.Procedures {
		if p.ID == id && p.WorkspaceID == ws {
			m.Procedures = append(m.Procedures[:i], m.Procedures[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) DeleteRecipe(_ context.Context, ws, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, r := range m.ScrapeRecipes {
		if r.ID == id && r.WorkspaceID == ws {
			m.ScrapeRecipes = append(m.ScrapeRecipes[:i], m.ScrapeRecipes[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) GetAiToolStatus(_ context.Context, ws, id string) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.AiTools {
		if t.ID == id && t.WorkspaceID == ws {
			return t.Status, true, nil
		}
	}
	return "", false, nil
}
func (m *Memory) SetAiToolStatus(_ context.Context, ws, id, status string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, t := range m.AiTools {
		if t.ID == id && t.WorkspaceID == ws {
			m.AiTools[i].Status = status
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) DeleteAiTool(_ context.Context, ws, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, t := range m.AiTools {
		if t.ID == id && t.WorkspaceID == ws {
			m.AiTools = append(m.AiTools[:i], m.AiTools[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}

func (m *Memory) SkillInstalled(_ context.Context, tenantID, skillID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.SkillInstalls[tenantID+"|"+skillID], nil
}
