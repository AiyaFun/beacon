package store

import (
	"context"
	"fmt"
	"time"
)

func (m *Memory) CreateJobRun(_ context.Context, name, track string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := fmt.Sprintf("jr%d", len(m.JobRuns)+1)
	m.JobRuns = append(m.JobRuns, JobRunRow{ID: id, Name: name, Track: track, Status: "running", StartedAt: time.Now()})
	return id, nil
}

func (m *Memory) FinishJobRun(_ context.Context, id, status string, detail string, finishedAt time.Time, durationMs int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.JobRuns {
		if m.JobRuns[i].ID == id {
			m.JobRuns[i].Status = status
			d := detail
			m.JobRuns[i].Detail = &d
			m.JobRuns[i].FinishedAt = &finishedAt
			m.JobRuns[i].DurationMs = &durationMs
			return nil
		}
	}
	return nil
}
