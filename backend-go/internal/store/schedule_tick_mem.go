package store

import (
	"context"
	"time"
)

func (m *Memory) schedIdx(id string) int {
	for i, s := range m.AgentData.Schedules {
		if s.ID == id {
			return i
		}
	}
	return -1
}

func (m *Memory) ListSchedulesForHours(_ context.Context, hours []int, limit int) ([]ScheduleTickRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	hit := map[int]bool{}
	for _, h := range hours {
		hit[h] = true
	}
	out := []ScheduleTickRow{}
	if m.AgentData == nil {
		return out, nil
	}
	for _, s := range m.AgentData.Schedules {
		if !s.Enabled || !hit[s.AtHour] {
			continue
		}
		row := ScheduleTickRow{ID: s.ID, WorkspaceID: s.WorkspaceID, AccountID: s.AccountID, TargetKind: s.TargetKind,
			TemplateID: s.TemplateID, TaskPresetID: s.TaskPresetID, AtHour: s.AtHour, AtMinute: s.AtMinute,
			Weekdays: s.Weekdays, Enabled: s.Enabled, FailStreak: s.FailStreak}
		if s.LastRunDay != "" {
			d := s.LastRunDay
			row.LastRunDay = &d
		}
		out = append(out, row)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *Memory) CountScheduleRunsToday(_ context.Context, workspaceID, dayKey string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	if m.AgentData == nil {
		return 0, nil
	}
	for _, s := range m.AgentData.Schedules {
		if s.WorkspaceID == workspaceID && s.LastRunDay == dayKey {
			n++
		}
	}
	return n, nil
}

func (m *Memory) ClaimScheduleRun(_ context.Context, id, dayKey string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.AgentData == nil {
		return nil
	}
	if i := m.schedIdx(id); i >= 0 {
		m.AgentData.Schedules[i].LastRunDay = dayKey
		st := "running"
		m.AgentData.Schedules[i].LastStatus = &st
		m.AgentData.Schedules[i].LastError = nil
	}
	return nil
}

func (m *Memory) MarkScheduleOutcome(_ context.Context, id string, ok bool, errMsg string, autoPauseAt int) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.AgentData == nil {
		return false, nil
	}
	i := m.schedIdx(id)
	if i < 0 {
		return false, nil
	}
	s := &m.AgentData.Schedules[i]
	if ok {
		st := "ok"
		s.LastStatus = &st
		s.LastError = nil
		s.FailStreak = 0
		return false, nil
	}
	st := "failed"
	s.LastStatus = &st
	s.LastError = &errMsg
	s.FailStreak++
	if s.FailStreak >= autoPauseAt {
		s.Enabled = false
		return true, nil
	}
	return false, nil
}

func (m *Memory) MarkScheduleSkipped(_ context.Context, id, why string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.AgentData == nil {
		return nil
	}
	if i := m.schedIdx(id); i >= 0 {
		st := "skipped"
		m.AgentData.Schedules[i].LastStatus = &st
		m.AgentData.Schedules[i].LastError = &why
	}
	return nil
}
