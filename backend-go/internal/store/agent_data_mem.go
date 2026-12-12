package store

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

func (m *Memory) ad() *AgentDataState {
	if m.AgentData == nil {
		m.AgentData = &AgentDataState{}
	}
	return m.AgentData
}

var agentSeq int

func nextAgentID(prefix string) string {
	agentSeq++
	return fmt.Sprintf("%s%d", prefix, agentSeq)
}

func (m *Memory) ListAgentTopics(_ context.Context, accountID, state string, limit int) ([]AgentTopicRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []AgentTopicRow{}
	for _, t := range m.ad().Topics {
		if t.AccountID == accountID && (state == "" || t.State == state) {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TotalScore > out[j].TotalScore })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Memory) CreateAgentTopics(_ context.Context, accountID string, rows []AgentTopicRow) ([]AgentTopicRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []AgentTopicRow{}
	for _, r := range rows {
		r.ID = nextAgentID("tp")
		r.AccountID = accountID
		if r.State == "" {
			r.State = "recommended"
		}
		m.ad().Topics = append(m.ad().Topics, r)
		out = append(out, r)
	}
	return out, nil
}

func (m *Memory) ListAgentDrafts(_ context.Context, workspaceID string, limit int) ([]AgentDraftRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []AgentDraftRow{}
	for _, d := range m.ad().Drafts {
		if d.WorkspaceID == workspaceID {
			d.Content = ""
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Memory) GetAgentDraft(_ context.Context, workspaceID, id string) (*AgentDraftRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range m.ad().Drafts {
		if d.ID == id && d.WorkspaceID == workspaceID {
			c := d
			return &c, nil
		}
	}
	return nil, nil
}

func (m *Memory) CreateAgentDraft(_ context.Context, workspaceID, accountID, title, platform, content string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := nextAgentID("draft")
	m.ad().Drafts = append(m.ad().Drafts, AgentDraftRow{ID: id, WorkspaceID: workspaceID, AccountID: accountID, Title: title, Platform: platform, Status: "editing", Content: content, VersionCount: 1, UpdatedAt: time.Now()})
	return id, nil
}

func (m *Memory) ListAgentHot(_ context.Context, limit int) ([]AgentHotRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := append([]AgentHotRow{}, m.ad().Hot...)
	sort.Slice(out, func(i, j int) bool {
		if !out[i].FetchedAt.Equal(out[j].FetchedAt) {
			return out[i].FetchedAt.After(out[j].FetchedAt)
		}
		return out[i].Rank < out[j].Rank
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Memory) ListAgentCompetitors(_ context.Context, workspaceID string) ([]AgentCompetitorRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []AgentCompetitorRow{}
	for _, w := range m.ad().Watch {
		if w.WorkspaceID == workspaceID {
			out = append(out, w.AgentCompetitorRow)
		}
	}
	return out, nil
}

func (m *Memory) AddAgentCompetitor(_ context.Context, workspaceID, platform, handle, name, label string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ad := m.ad()
	compID := ""
	for _, w := range ad.Watch {
		if w.Platform == platform && w.Handle == handle {
			compID = w.CompetitorID
		}
	}
	if compID == "" {
		compID = nextAgentID("comp")
	}
	for _, w := range ad.Watch {
		if w.WorkspaceID == workspaceID && w.CompetitorID == compID {
			return w.WatchID, nil
		}
	}
	id := nextAgentID("watch")
	var lp *string
	if label != "" {
		lp = &label
	}
	ad.Watch = append(ad.Watch, AgentWatchRow{WorkspaceID: workspaceID, AgentCompetitorRow: AgentCompetitorRow{WatchID: id, CompetitorID: compID, Platform: platform, Handle: handle, Name: name, Label: lp}})
	return id, nil
}

func (m *Memory) ListAgentAccounts(_ context.Context, workspaceID string) ([]AgentAccountRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []AgentAccountRow{}
	for _, a := range m.ad().Accounts {
		if a.WorkspaceID == workspaceID {
			out = append(out, a)
		}
	}
	return out, nil
}

func (m *Memory) AddAgentAccount(_ context.Context, workspaceID, currentID, platform, handle, name string) (AgentAccountRow, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ad := m.ad()
	if handle != "" {
		for _, a := range ad.Accounts {
			if a.WorkspaceID == workspaceID && a.Platform == platform && a.Handle != nil && *a.Handle == handle {
				return a, "reused", nil
			}
		}
	}
	for i, a := range ad.Accounts {
		if a.ID == currentID && a.WorkspaceID == workspaceID && (a.Handle == nil || *a.Handle == "") && (a.Platform == "multi" || a.Platform == platform) {
			var hp *string
			if handle != "" {
				hp = &handle
			}
			ad.Accounts[i].Platform = platform
			ad.Accounts[i].Handle = hp
			if name != "" {
				ad.Accounts[i].Name = name
			}
			return ad.Accounts[i], "upgraded", nil
		}
	}
	var hp *string
	if handle != "" {
		hp = &handle
	}
	row := AgentAccountRow{ID: nextAgentID("acc"), WorkspaceID: workspaceID, Name: name, Platform: platform, Handle: hp}
	ad.Accounts = append(ad.Accounts, row)
	return row, "created", nil
}

func (m *Memory) UpdateAgentAccount(_ context.Context, workspaceID, id string, name, handle, platform *string) (*AgentAccountRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ad := m.ad()
	for i, a := range ad.Accounts {
		if a.ID == id && a.WorkspaceID == workspaceID {
			if name != nil {
				ad.Accounts[i].Name = *name
			}
			if handle != nil {
				if *handle == "" {
					ad.Accounts[i].Handle = nil
				} else {
					ad.Accounts[i].Handle = handle
				}
			}
			if platform != nil {
				ad.Accounts[i].Platform = *platform
			}
			c := ad.Accounts[i]
			return &c, nil
		}
	}
	return nil, nil
}

func (m *Memory) SensitiveWordsForCheck(_ context.Context, tenantID, platform string) ([]SensitiveRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []SensitiveRow{}
	for _, w := range m.ad().Sensitives {
		_ = tenantID
		out = append(out, w)
	}
	_ = platform
	return out, nil
}

func (m *Memory) SearchAgentLibrary(_ context.Context, workspaceID, accountID, keyword string, limit int) ([]AgentLibraryRow, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []AgentLibraryRow{}
	kw := strings.ToLower(keyword)
	for _, it := range m.ad().Library {
		if it.WorkspaceID != workspaceID {
			continue
		}
		if it.AccountID != nil && *it.AccountID != accountID {
			continue
		}
		if kw != "" {
			hay := strings.ToLower(it.Title + " " + strVal(it.Note) + " " + strVal(it.Summary) + " " + it.Points)
			if !strings.Contains(hay, kw) {
				continue
			}
		}
		out = append(out, it.AgentLibraryRow)
	}
	total := len(out)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, total, nil
}

func strVal(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (m *Memory) ListAgentMaterials(_ context.Context, accountID string) ([]AgentMaterialRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []AgentMaterialRow{}
	for _, x := range m.ad().Materials {
		if x.AccountID == accountID {
			out = append(out, x)
		}
	}
	return out, nil
}

func (m *Memory) ListPersonaMemories(_ context.Context, workspaceID, accountID string) ([]AgentMemoryRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []AgentMemoryRow{}
	for _, x := range m.ad().Memories {
		if x.WorkspaceID == workspaceID && (x.AccountID == nil || *x.AccountID == accountID) {
			out = append(out, x.AgentMemoryRow)
		}
	}
	return out, nil
}

func (m *Memory) WritePersonaMemory(_ context.Context, workspaceID, accountID, typ, content string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := nextAgentID("mem")
	var ap *string
	if accountID != "" {
		ap = &accountID
	}
	m.ad().Memories = append(m.ad().Memories, AgentMemoryRowW{WorkspaceID: workspaceID, AccountID: ap, AgentMemoryRow: AgentMemoryRow{ID: id, Type: typ, Content: content, Confidence: 0.5}})
	return id, nil
}

func (m *Memory) ListAgentTemplates(_ context.Context, tenantID string) ([]AgentTemplateRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_ = tenantID
	return append([]AgentTemplateRow{}, m.ad().Templates...), nil
}

func (m *Memory) GetAgentTemplate(ctx context.Context, tenantID, id string) (*AgentTemplateRow, error) {
	rows, _ := m.ListAgentTemplates(ctx, tenantID)
	for _, r := range rows {
		if r.ID == id {
			c := r
			return &c, nil
		}
	}
	return nil, nil
}

func (m *Memory) ListAgentSkills(_ context.Context, tenantID string) ([]AgentSkillRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_ = tenantID
	return append([]AgentSkillRow{}, m.ad().Skills...), nil
}

func (m *Memory) ListAgentSchedules(_ context.Context, workspaceID string) ([]AgentScheduleRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []AgentScheduleRow{}
	for _, s := range m.ad().Schedules {
		if s.WorkspaceID == workspaceID {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].AtHour != out[j].AtHour {
			return out[i].AtHour < out[j].AtHour
		}
		return out[i].AtMinute < out[j].AtMinute
	})
	return out, nil
}

func (m *Memory) CreateAgentSchedule(_ context.Context, rec AgentScheduleRow, createdBy string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec.ID = nextAgentID("sched")
	m.ad().Schedules = append(m.ad().Schedules, rec)
	return rec.ID, nil
}

func (m *Memory) ListAgentBrowserTasks(_ context.Context, workspaceID string, limit int) ([]AgentBrowserTaskRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []AgentBrowserTaskRow{}
	for _, t := range m.ad().Tasks {
		if t.WorkspaceID == workspaceID {
			out = append(out, t.AgentBrowserTaskRow)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Memory) ListPublishPlans(_ context.Context, workspaceID, accountID, status string, limit int) ([]AgentPublishPlanRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []AgentPublishPlanRow{}
	for _, p := range m.ad().Plans {
		if p.WorkspaceID == workspaceID && p.AccountID == accountID {
			out = append(out, p.AgentPublishPlanRow)
		}
	}
	_ = status
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Memory) CreatePublishPlan(_ context.Context, workspaceID, accountID, draftID, memberID string, tasks []PublishTaskSeed) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	draft, err := m.getDraftLocked(workspaceID, draftID)
	if err != nil || draft == nil {
		return "", fmt.Errorf("草稿不存在")
	}
	id := nextAgentID("plan")
	plan := AgentPublishPlanRowW{WorkspaceID: workspaceID, AccountID: accountID, AgentPublishPlanRow: AgentPublishPlanRow{ID: id, DraftID: draftID, DraftTitle: draft.Title, CreatedAt: time.Now()}}
	for _, t := range tasks {
		plan.Tasks = append(plan.Tasks, AgentPublishTaskRow{Platform: t.Platform, Status: "ready"})
	}
	m.ad().Plans = append(m.ad().Plans, plan)
	return id, nil
}

func (m *Memory) getDraftLocked(workspaceID, id string) (*AgentDraftRow, error) {
	for _, d := range m.ad().Drafts {
		if d.ID == id && d.WorkspaceID == workspaceID {
			c := d
			return &c, nil
		}
	}
	return nil, nil
}

func (m *Memory) LedgerList(_ context.Context, workspaceID, botSlug string) ([]AgentLedgerRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []AgentLedgerRow{}
	for _, l := range m.ad().Ledger {
		if l.WorkspaceID == workspaceID && l.BotSlug == botSlug && l.Kind == "kv" {
			out = append(out, l.AgentLedgerRow)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	if len(out) > 30 {
		out = out[:30]
	}
	return out, nil
}

func (m *Memory) LedgerSetKV(_ context.Context, workspaceID, botSlug, key, value string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ad := m.ad()
	k := strings.TrimSpace(key)
	if len([]rune(k)) > 40 {
		k = string([]rune(k)[:40])
	}
	if k == "" {
		return false, fmt.Errorf("键不能为空")
	}
	v := strings.TrimSpace(value)
	if len([]rune(v)) > 4000 {
		v = string([]rune(v)[:4000])
	}
	for i, l := range ad.Ledger {
		if l.WorkspaceID == workspaceID && l.BotSlug == botSlug && l.Kind == "kv" && l.Key == k {
			if v == "" {
				ad.Ledger = append(ad.Ledger[:i], ad.Ledger[i+1:]...)
				return true, nil
			}
			ad.Ledger[i].Value = v
			ad.Ledger[i].UpdatedAt = time.Now()
			return false, nil
		}
	}
	if v == "" {
		return true, nil
	}
	n := 0
	for _, l := range ad.Ledger {
		if l.WorkspaceID == workspaceID && l.BotSlug == botSlug && l.Kind == "kv" {
			n++
		}
	}
	if n >= 30 {
		return false, fmt.Errorf("台账最多 30 条，先把不用的写空删掉")
	}
	ad.Ledger = append(ad.Ledger, AgentLedgerRowW{WorkspaceID: workspaceID, BotSlug: botSlug, Kind: "kv", AgentLedgerRow: AgentLedgerRow{Key: k, Value: v, UpdatedAt: time.Now()}, CreatedAt: time.Now()})
	return false, nil
}

func (m *Memory) MarkSeen(_ context.Context, workspaceID, botSlug string, ids []string, note string) ([]string, []string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ad := m.ad()
	uniq := []string{}
	seenSet := map[string]bool{}
	for _, id := range ids {
		s := strings.TrimSpace(id)
		if len([]rune(s)) > 500 {
			s = string([]rune(s)[:500])
		}
		if s == "" || seenSet[s] {
			continue
		}
		seenSet[s] = true
		uniq = append(uniq, s)
	}
	if len(uniq) > 200 {
		uniq = uniq[:200]
	}
	had := map[string]bool{}
	for _, l := range ad.Ledger {
		if l.WorkspaceID == workspaceID && l.BotSlug == botSlug && l.Kind == "seen" {
			had[l.Key] = true
		}
	}
	fresh, seen := []string{}, []string{}
	for _, k := range uniq {
		if had[k] {
			seen = append(seen, k)
		} else {
			fresh = append(fresh, k)
		}
	}
	v := strings.TrimSpace(note)
	if len([]rune(v)) > 200 {
		v = string([]rune(v)[:200])
	}
	for _, k := range fresh {
		ad.Ledger = append(ad.Ledger, AgentLedgerRowW{WorkspaceID: workspaceID, BotSlug: botSlug, Kind: "seen", AgentLedgerRow: AgentLedgerRow{Key: k, Value: v, UpdatedAt: time.Now()}, CreatedAt: time.Now()})
	}
	return fresh, seen, nil
}

func (m *Memory) ListAgentRecipes(_ context.Context, workspaceID string) ([]AgentRecipeRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []AgentRecipeRow{}
	for _, r := range m.ad().Recipes {
		if r.WorkspaceID == workspaceID {
			out = append(out, r.AgentRecipeRow)
		}
	}
	return out, nil
}

func (m *Memory) ListAgentAiTools(_ context.Context, workspaceID string) ([]AgentAiToolRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []AgentAiToolRow{}
	for _, r := range m.ad().AiTools {
		if r.WorkspaceID == workspaceID {
			out = append(out, r.AgentAiToolRow)
		}
	}
	return out, nil
}

func (m *Memory) CreateAgentAiTool(_ context.Context, draft AgentAiToolDraft) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.ad().AiTools {
		if r.WorkspaceID == draft.WorkspaceID && r.Name == draft.Name {
			return "", fmt.Errorf("这个工作区已经有一个叫「%s」的自写工具了", draft.Name)
		}
	}
	id := nextAgentID("aitool")
	m.ad().AiTools = append(m.ad().AiTools, AgentAiToolRowW{WorkspaceID: draft.WorkspaceID, AgentAiToolRow: AgentAiToolRow{ID: id, Name: draft.Name, Label: draft.Label, Status: "draft", Uses: draft.Uses}})
	return id, nil
}
