package store

import (
	"context"
	"time"
)

func (m *Memory) RecordLlmCall(_ context.Context, row LlmCallRow) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if row.ID == "" {
		row.ID = newCUIDish()
	}
	if row.CreatedAt.IsZero() {
		row.CreatedAt = time.Now()
	}
	m.LlmCalls = append(m.LlmCalls, row)
	return nil
}

func (m *Memory) CountLlmCalls(_ context.Context, tenantID, source string, since time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, r := range m.LlmCalls {
		if r.Mocked || r.TenantID == nil || *r.TenantID != tenantID {
			continue
		}
		if source != "" && r.Source != source {
			continue
		}
		if !r.CreatedAt.Before(since) {
			n++
		}
	}
	return n, nil
}

func (m *Memory) CountRunLlmCalls(_ context.Context, runID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, r := range m.LlmCalls {
		if !r.Mocked && r.RunID != nil && *r.RunID == runID {
			n++
		}
	}
	return n, nil
}

func (m *Memory) CountTenantCallsSince(_ context.Context, tenantID string, since time.Time, excludeByJob bool) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, r := range m.LlmCalls {
		if r.Mocked || r.TenantID == nil || *r.TenantID != tenantID {
			continue
		}
		if excludeByJob && r.ByJob != nil {
			continue
		}
		if !r.CreatedAt.Before(since) {
			n++
		}
	}
	return n, nil
}
