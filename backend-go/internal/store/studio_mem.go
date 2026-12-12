package store

import (
	"context"
	"sort"
	"time"
)

func (m *Memory) DraftByAccount(_ context.Context, accountID, id string) (*DraftRec, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range m.Drafts {
		if d.ID == id && d.AccountID == accountID {
			c := d
			return &c, nil
		}
	}
	return nil, nil
}
func (m *Memory) DraftByWorkspace(_ context.Context, ws, id string) (*DraftRec, error) {
	// 内存冒烟无账号→工作区映射时以 Drafts 直查（契约测试以 account 归属为主）。
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range m.Drafts {
		if d.ID == id {
			c := d
			return &c, nil
		}
	}
	return nil, nil
}
func (m *Memory) DraftCreate(_ context.Context, rec DraftRec) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rec.ID == "" {
		rec.ID = newCUIDish()
	}
	if rec.Status == "" {
		rec.Status = "editing"
	}
	m.Drafts = append(m.Drafts, rec)
	return rec.ID, nil
}
func (m *Memory) draftIdx(id string) int {
	for i, d := range m.Drafts {
		if d.ID == id {
			return i
		}
	}
	return -1
}
func (m *Memory) DraftTouch(_ context.Context, id string) error { return nil }
func (m *Memory) DraftSetStatus(_ context.Context, id, status string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if i := m.draftIdx(id); i >= 0 {
		m.Drafts[i].Status = status
	}
	return nil
}
func (m *Memory) DraftSetTitle(_ context.Context, id, title string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if i := m.draftIdx(id); i >= 0 {
		m.Drafts[i].Title = title
	}
	return nil
}
func (m *Memory) DraftSetCover(_ context.Context, id string, assetID *string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if i := m.draftIdx(id); i >= 0 {
		m.Drafts[i].CoverAssetID = assetID
	}
	return nil
}
func (m *Memory) DraftClearCoverByAsset(_ context.Context, assetID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, d := range m.Drafts {
		if d.CoverAssetID != nil && *d.CoverAssetID == assetID {
			m.Drafts[i].CoverAssetID = nil
		}
	}
	return nil
}
func (m *Memory) DraftDelete(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if i := m.draftIdx(id); i >= 0 {
		m.Drafts = append(m.Drafts[:i], m.Drafts[i+1:]...)
	}
	delete(m.Versions, id)
	return nil
}
func (m *Memory) AccountPersonaPlatforms(_ context.Context, accountID string) ([]string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.PersonaPlatforms != nil {
		if v, ok := m.PersonaPlatforms[accountID]; ok {
			return v, true, nil
		}
	}
	// 内存里有该账号即视为存在
	for _, a := range m.Accounts["ws1"] {
		if a.ID == accountID {
			return nil, true, nil
		}
	}
	for _, d := range m.Drafts {
		if d.AccountID == accountID {
			return nil, true, nil
		}
	}
	return nil, false, nil
}
func (m *Memory) LastVersion(_ context.Context, draftID string) (int, string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	vs := m.Versions[draftID]
	if len(vs) == 0 {
		return 0, "", false, nil
	}
	last := vs[0]
	for _, v := range vs {
		if v.Seq > last.Seq {
			last = v
		}
	}
	return last.Seq, last.Content, true, nil
}
func (m *Memory) VersionGet(_ context.Context, draftID string, seq int) (*VersionRec, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, v := range m.Versions[draftID] {
		if v.Seq == seq {
			c := v
			return &c, nil
		}
	}
	return nil, nil
}
func (m *Memory) VersionCreate(_ context.Context, draftID string, seq int, author, content, diff string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Versions == nil {
		m.Versions = map[string][]VersionRec{}
	}
	d := diff
	m.Versions[draftID] = append(m.Versions[draftID], VersionRec{Seq: seq, AuthorType: author, Content: content, Diff: &d})
	return nil
}
func (m *Memory) TopicInfo(_ context.Context, topicID string) (string, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.Topics {
		if t.ID == topicID {
			return t.Angle, t.SourceType, nil
		}
	}
	return "", "", nil
}
func (m *Memory) WorkItemBlocking(_ context.Context, ws, draftID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.BlockingWorkItems[draftID], nil
}
func (m *Memory) PublishDetachDraft(_ context.Context, accountID, draftID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, r := range m.RegRecords {
		if r.DraftID != nil && *r.DraftID == draftID && r.AccountID == accountID {
			m.RegRecords[i].DraftID = nil
		}
	}
	return nil
}
func (m *Memory) SetTopicStateByID(_ context.Context, topicID, state string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, t := range m.Topics {
		if t.ID == topicID {
			m.Topics[i].State = state
		}
	}
	return nil
}
func (m *Memory) RegPrior(_ context.Context, accountID, draftID, platform string) (*RegRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.RegRecords {
		if r.AccountID == accountID && r.DraftID != nil && *r.DraftID == draftID && r.Platform == platform {
			c := r
			return &c, nil
		}
	}
	return nil, nil
}
func (m *Memory) RegOwner(_ context.Context, accountID, itemID string) (*RegRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.RegRecords {
		if r.AccountID == accountID && r.PlatformItemID != nil && *r.PlatformItemID == itemID {
			c := r
			return &c, nil
		}
	}
	return nil, nil
}
func (m *Memory) RegCreate(_ context.Context, rec RegRecord) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rec.ID == "" {
		rec.ID = newCUIDish()
	}
	m.RegRecords = append(m.RegRecords, rec)
	return rec.ID, nil
}
func (m *Memory) RegUpdate(_ context.Context, id string, rec RegRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, r := range m.RegRecords {
		if r.ID == id {
			m.RegRecords[i].TopicID = rec.TopicID
			m.RegRecords[i].DraftID = rec.DraftID
			m.RegRecords[i].Title = rec.Title
			m.RegRecords[i].ContentText = rec.ContentText
			m.RegRecords[i].PlatformItemID = rec.PlatformItemID
			m.RegRecords[i].NeedsBackfill = rec.NeedsBackfill
		}
	}
	return nil
}
func (m *Memory) RegDelete(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, r := range m.RegRecords {
		if r.ID == id {
			m.RegRecords = append(m.RegRecords[:i], m.RegRecords[i+1:]...)
		}
	}
	return nil
}
func (m *Memory) StyleList(_ context.Context, ws string) ([]StylePresetRec, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []StylePresetRec{}
	for _, sp := range m.StylePresets {
		if sp.WorkspaceID == ws {
			out = append(out, sp)
		}
	}
	if len(out) > 20 {
		out = out[len(out)-20:]
	}
	return out, nil
}
func (m *Memory) StyleCount(_ context.Context, ws string) (int, error) {
	l, _ := m.StyleList(nil, ws)
	return len(l), nil
}
func (m *Memory) StyleCreate(_ context.Context, rec StylePresetRec) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rec.ID == "" {
		rec.ID = newCUIDish()
	}
	m.StylePresets = append(m.StylePresets, rec)
	return rec.ID, nil
}
func (m *Memory) StyleDelete(_ context.Context, ws, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, sp := range m.StylePresets {
		if sp.ID == id && sp.WorkspaceID == ws {
			m.StylePresets = append(m.StylePresets[:i], m.StylePresets[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) MediaListLibrary(_ context.Context, ws, accountID string) ([]MediaRec, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []MediaRec{}
	for _, a := range m.MediaAssets {
		if a.WorkspaceID == ws && (a.Kind == "portrait" || a.Kind == "background" || a.Kind == "brand") && (a.AccountID == nil || *a.AccountID == accountID) {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if len(out) > 20 {
		out = out[:20]
	}
	return out, nil
}
func (m *Memory) MediaListDraftCovers(_ context.Context, ws, draftID string) ([]MediaRec, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []MediaRec{}
	for _, a := range m.MediaAssets {
		if a.WorkspaceID == ws && a.DraftID != nil && *a.DraftID == draftID && a.Kind == "cover" {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if len(out) > 12 {
		out = out[:12]
	}
	return out, nil
}
func (m *Memory) MediaCountLibrary(_ context.Context, ws string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, a := range m.MediaAssets {
		if a.WorkspaceID == ws && (a.Kind == "portrait" || a.Kind == "background" || a.Kind == "brand") {
			n++
		}
	}
	return n, nil
}
func (m *Memory) MediaCreate(_ context.Context, rec MediaCreateRec) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := newCUIDish()
	m.MediaAssets = append(m.MediaAssets, MediaRec{ID: id, WorkspaceID: rec.WorkspaceID, Kind: rec.Kind, Mime: rec.Mime, Meta: func() string {
		if rec.Meta != "" {
			return rec.Meta
		}
		return "{}"
	}(), AccountID: rec.AccountID, Label: rec.Label, Size: rec.Size, CreatedAt: time.Now()})
	return id, nil
}
func (m *Memory) MediaDelete(_ context.Context, ws, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, a := range m.MediaAssets {
		if a.ID == id && a.WorkspaceID == ws {
			m.MediaAssets = append(m.MediaAssets[:i], m.MediaAssets[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) MediaOwnedCover(_ context.Context, ws, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.MediaAssets {
		if a.ID == id && a.WorkspaceID == ws && a.Kind == "cover" {
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) MediaPin(_ context.Context, ws, id string, pinned bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, a := range m.MediaAssets {
		if a.ID == id && a.WorkspaceID == ws {
			m.MediaAssets[i].Pinned = pinned
			return true, nil
		}
	}
	return false, nil
}
func (m *Memory) RedlineWords(_ context.Context) ([]RedlineWord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]RedlineWord{}, m.Redlines...), nil
}
