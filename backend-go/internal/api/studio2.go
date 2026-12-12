package api

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/secrets"
	"iyunci.cn/beacon/internal/store"
)

// ── 封面工位「记住」的一半：形象库 / 本稿封面 / 风格预设 ──

var libraryKinds = map[string]bool{"portrait": true, "background": true, "brand": true}

const maxReferenceBytes = 1024 * 1024
const libraryMaxAssets = 20
const stylePresetMax = 20

func mediaSummary(m store.MediaRec) map[string]any {
	var meta any = map[string]any{}
	var parsed map[string]any
	if json.Unmarshal([]byte(m.Meta), &parsed) == nil && parsed != nil {
		meta = parsed
	}
	var label any
	if m.Label != nil {
		label = *m.Label
	}
	var draftID any
	if m.DraftID != nil {
		draftID = *m.DraftID
	}
	return map[string]any{
		"id": m.ID, "kind": m.Kind, "mime": m.Mime, "size": m.Size, "label": label, "pinned": m.Pinned,
		"draftId": draftID, "createdAt": m.CreatedAt.UTC().Format(time.RFC3339), "meta": meta, "url": "/api/media/" + m.ID,
	}
}

func mediaListOut(rows []store.MediaRec) []any {
	out := []any{}
	for _, m := range rows {
		out = append(out, mediaSummary(m))
	}
	return out
}

var dataURLRe = regexp.MustCompile(`(?i)^data:(image/(?:png|jpe?g|webp));base64,(.+)$`)

func (a *App) studioSaveLibraryAsset(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		DataURL   string `json:"dataUrl"`
		Kind      string `json:"kind"`
		Label     string `json:"label"`
		Consented bool   `json:"consented"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if !libraryKinds[body.Kind] {
		studioFail(w, "不支持的素材类型")
		return
	}
	m := dataURLRe.FindStringSubmatch(body.DataURL)
	if m == nil {
		studioFail(w, "只支持 PNG / JPEG / WebP 图片")
		return
	}
	raw, err := base64.StdEncoding.DecodeString(m[2])
	if err != nil || len(raw) == 0 {
		studioFail(w, "图片是空的")
		return
	}
	if len(raw) > maxReferenceBytes {
		studioFail(w, "单张不能超过 1MB（页面会自动压缩，换张小点的试试）")
		return
	}
	if body.Kind == "portrait" && !body.Consented {
		studioFail(w, "存人像照片前需要确认：照片中的人物是你本人，或你已取得其单独同意")
		return
	}
	ss, ok := a.studioStore(w)
	if !ok {
		return
	}
	used, _ := ss.MediaCountLibrary(r.Context(), s.WorkspaceID)
	if used >= libraryMaxAssets {
		studioFail(w, "形象库最多存 20 张，先删掉几张不用的再存")
		return
	}
	stored, err := secrets.EncryptBytes(raw, a.Cfg.MasterKey, a.Cfg.IsProd())
	if err != nil {
		httpx.JSON(w, 503, map[string]any{"ok": false, "code": "secrets_unavailable", "error": "加密主密钥不可用，素材未保存"})
		return
	}
	var label *string
	if body.Label != "" {
		l := truncRunes(body.Label, 60)
		label = &l
	}
	acc := s.AccountID
	_, err = ss.MediaCreate(r.Context(), store.MediaCreateRec{
		WorkspaceID: s.WorkspaceID, AccountID: &acc, Kind: body.Kind, Mime: strings.ToLower(m[1]), Data: stored,
		Encrypted: true, Size: len(raw), Label: label, Consented: body.Consented, ConsentVersion: legalVersion,
	})
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
		return
	}
	assets, _ := ss.MediaListLibrary(r.Context(), s.WorkspaceID, s.AccountID)
	httpx.JSON(w, 200, map[string]any{"ok": true, "assets": mediaListOut(assets)})
}

func (a *App) studioDeleteAsset(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.studioStore(w)
	if !ok {
		return
	}
	done, _ := ss.MediaDelete(r.Context(), s.WorkspaceID, body.ID)
	if done {
		_ = ss.DraftClearCoverByAsset(r.Context(), body.ID)
	}
	assets, _ := ss.MediaListLibrary(r.Context(), s.WorkspaceID, s.AccountID)
	httpx.JSON(w, 200, map[string]any{"ok": true, "assets": mediaListOut(assets)})
}

func (a *App) studioDraftCovers(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	var body struct {
		DraftID string `json:"draftId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.studioStore(w)
	if !ok {
		return
	}
	draft, _ := ss.DraftByAccount(r.Context(), s.AccountID, body.DraftID)
	if draft == nil {
		studioFail(w, "草稿不存在")
		return
	}
	covers, _ := ss.MediaListDraftCovers(r.Context(), s.WorkspaceID, draft.ID)
	var coverID any
	if draft.CoverAssetID != nil {
		coverID = *draft.CoverAssetID
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "covers": mediaListOut(covers), "coverAssetId": coverID})
}

func (a *App) studioSetDraftCover(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		DraftID string  `json:"draftId"`
		AssetID *string `json:"assetId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.studioStore(w)
	if !ok {
		return
	}
	draft, _ := ss.DraftByAccount(r.Context(), s.AccountID, body.DraftID)
	if draft == nil {
		studioFail(w, "草稿不存在")
		return
	}
	if body.AssetID != nil && *body.AssetID != "" {
		owned, _ := ss.MediaOwnedCover(r.Context(), s.WorkspaceID, *body.AssetID)
		if !owned {
			studioFail(w, "这张封面不存在")
			return
		}
		_, _ = ss.MediaPin(r.Context(), s.WorkspaceID, *body.AssetID, true)
	} else {
		body.AssetID = nil
	}
	_ = ss.DraftSetCover(r.Context(), draft.ID, body.AssetID)
	covers, _ := ss.MediaListDraftCovers(r.Context(), s.WorkspaceID, draft.ID)
	var coverID any
	if body.AssetID != nil {
		coverID = *body.AssetID
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "covers": mediaListOut(covers), "coverAssetId": coverID})
}

func styleOut(r *http.Request, ss store.StudioStore, s *store.Session) []any {
	rows, _ := ss.StyleList(r.Context(), s.WorkspaceID)
	out := []any{}
	for _, p := range rows {
		out = append(out, map[string]any{"id": p.ID, "name": p.Name, "description": p.Description})
	}
	return out
}

func (a *App) studioStyleList(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	ss, ok := a.studioStore(w)
	if !ok {
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "presets": styleOut(r, ss, s)})
}

func (a *App) studioStyleSave(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	n := truncRunes(strings.TrimSpace(body.Name), 20)
	d := truncRunes(strings.TrimSpace(body.Description), 600)
	if n == "" {
		studioFail(w, "给这个风格起个名字")
		return
	}
	if len([]rune(d)) < 8 {
		studioFail(w, "描述写具体一点：配色、背景、文字怎么排、什么氛围")
		return
	}
	ss, ok := a.studioStore(w)
	if !ok {
		return
	}
	used, _ := ss.StyleCount(r.Context(), s.WorkspaceID)
	if used >= stylePresetMax {
		studioFail(w, "最多存 20 档，先删掉几个不用的")
		return
	}
	_, _ = ss.StyleCreate(r.Context(), store.StylePresetRec{WorkspaceID: s.WorkspaceID, Name: n, Description: d})
	httpx.JSON(w, 200, map[string]any{"ok": true, "presets": styleOut(r, ss, s)})
}

func (a *App) studioStyleDelete(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	ss, ok := a.studioStore(w)
	if !ok {
		return
	}
	_, _ = ss.StyleDelete(r.Context(), s.WorkspaceID, body.ID)
	httpx.JSON(w, 200, map[string]any{"ok": true, "presets": styleOut(r, ss, s)})
}
