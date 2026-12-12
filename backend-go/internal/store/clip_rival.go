package store

// rival 读者提问（轮23-3）：对位 lib/insight/reader-questions.ts rivalReaderQuestions。
// source='rival-comment'、state open/used、按平台取全量后以 CanonicalRemovalHandle 双侧归一过滤（量级几十行）。

import (
	"context"
	"sort"
)

type RivalQuestion struct {
	Text  string
	Count int
	Works int
}

type ClipRivalStore interface {
	RivalReaderQuestions(ctx context.Context, workspaceID, platform, handle string) ([]RivalQuestion, error)
}

func (p *Postgres) RivalReaderQuestions(ctx context.Context, workspaceID, platform, handle string) ([]RivalQuestion, error) {
	want := CanonicalRemovalHandle(platform, handle)
	if want == "" {
		return []RivalQuestion{}, nil
	}
	rows, err := p.Pool.Query(ctx, `SELECT title,"askedCount","askedWorks",COALESCE(author,'') FROM "InspirationItem" WHERE "workspaceId"=$1 AND source='rival-comment' AND state IN ('open','used') AND platform=$2 ORDER BY "askedCount" DESC`, workspaceID, platform)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RivalQuestion{}
	for rows.Next() {
		var title, author string
		var cnt, works int
		if err := rows.Scan(&title, &cnt, &works, &author); err != nil {
			continue
		}
		if CanonicalRemovalHandle(platform, author) != want {
			continue
		}
		out = append(out, RivalQuestion{Text: title, Count: cnt, Works: works})
	}
	if len(out) > 8 {
		out = out[:8]
	}
	if out == nil {
		out = []RivalQuestion{}
	}
	return out, nil
}

func (m *Memory) RivalReaderQuestions(_ context.Context, workspaceID, platform, handle string) ([]RivalQuestion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	want := CanonicalRemovalHandle(platform, handle)
	if want == "" {
		return []RivalQuestion{}, nil
	}
	out := []RivalQuestion{}
	for _, in := range m.Inspirations {
		if in.WorkspaceID != workspaceID || in.Source != "rival-comment" {
			continue
		}
		if in.State != "open" && in.State != "used" {
			continue
		}
		if in.Platform == nil || *in.Platform != platform {
			continue
		}
		author := ""
		if in.Author != nil {
			author = *in.Author
		}
		if CanonicalRemovalHandle(platform, author) != want {
			continue
		}
		out = append(out, RivalQuestion{Text: in.Title, Count: in.AskedCount, Works: in.AskedWorks})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	if len(out) > 8 {
		out = out[:8]
	}
	return out, nil
}
