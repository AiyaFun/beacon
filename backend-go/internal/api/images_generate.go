package api

// images 自由出图（轮15 组2）：对位 app/(app)/images/actions.ts actRunFreeImages。
// 一行一张（≤3 张、单句 ≤300 字）、红线闸（block 词）、无渠道 501 如实不假生成；
// 额度口径未迁：响应 quota 恒 null、不假报数字（overview 同口径）。
// 落库 kind=illustration、不挂草稿（工作区素材，删草稿不带走，同 TS）。

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
	"iyunci.cn/beacon/internal/studio"
)

const maxFreeImages = 3 // MAX_COVER_IMAGES / MAX_ILLUSTRATIONS

func (a *App) imagesGenerate(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	if !demoGuard(w, s) {
		return
	}
	ss, ok := a.Store.(store.StudioStore)
	if !ok {
		notMigrated(w, "studio store")
		return
	}
	var body struct {
		Scenes   []string `json:"scenes"`
		StyleKey string   `json:"styleKey"`
		SpecKey  string   `json:"specKey"`
		Extra    string   `json:"extra"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	scenes := []string{}
	for _, t := range body.Scenes {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if rr := []rune(t); len(rr) > 300 {
			t = string(rr[:300])
		}
		scenes = append(scenes, t)
		if len(scenes) >= maxFreeImages {
			break
		}
	}
	if len(scenes) == 0 {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "先写至少一句画面描述（一行一张）。"})
		return
	}
	// 红线闸：画面描述 + 补充要求过 block 词（与合规检测同词库口径）
	if cs, ok := a.Store.(store.ComplianceStore); ok {
		if words, err := cs.ComplianceWordsForCheck(r.Context(), s.TenantID, ""); err == nil {
			userText := strings.Join(append(append([]string{}, scenes...), body.Extra), "\n")
			for _, h := range scanWords(userText, words) {
				if h.Action == "block" {
					httpx.JSON(w, 400, map[string]any{"ok": false, "error": "画面描述命中红线词「" + h.Word + "」，请修改后再试"})
					return
				}
			}
		}
	}
	engine, imgSource, ready := a.imageEngineSource(w, r, s)
	if !ready {
		return // 已回 501：未配置生图渠道，如实不假生成
	}
	// 出图日额度（轮23-4a）：配了渠道才有 quota；启用配额时先占先判，超限如实拒绝（TS assertImageDailyCap 文案）。
	quota := a.imageQuotaStatus(r.Context(), s.TenantID, imgSource)
	if quota != nil && a.imageQuotaEnabled() && quota.Remaining <= 0 {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": imageQuotaExceededMsg(quota.Cap, imgSource)})
		return
	}
	spec := studio.CoverSpecFor(body.SpecKey)
	styleName, styleHint := "", ""
	for _, st := range coverStyles {
		if st.Key == body.StyleKey {
			styleName, styleHint = st.Name, st.Hint
		}
	}
	images := []any{}
	for _, scene := range scenes {
		prompt := scene
		if styleName != "" {
			prompt += "。风格：" + styleName + "（" + styleHint + "）"
		}
		if strings.TrimSpace(body.Extra) != "" {
			prompt += "。补充要求：" + strings.TrimSpace(body.Extra)
		}
		img, model, err := engine.Generate(r.Context(), prompt, spec)
		if err != nil {
			httpx.JSON(w, 502, map[string]any{"ok": false, "error": "出图失败：" + truncRunes(err.Error(), 200)})
			return
		}
		// 记账 fn=image（额度 used 的账本来源，同 TS imageDailySeed 口径）
		if ls, ok := a.Store.(store.LlmLogStore); ok {
			_ = ls.RecordLlmCall(r.Context(), store.LlmCallRow{TenantID: &s.TenantID, Fn: "image", Model: model, Mocked: false, Source: imgSource, CreatedAt: time.Now()})
		}
		tagged, mime, aigcEmb := a.tagImageAIGC(s.TenantID, "image", img)
		meta, _ := json.Marshal(map[string]any{"scene": scene, "model": model, "source": "free", "aigcEmbedded": aigcEmb})
		id, merr := ss.MediaCreate(r.Context(), store.MediaCreateRec{
			WorkspaceID: s.WorkspaceID, AccountID: &s.AccountID, Kind: "illustration", Mime: mime,
			Data: tagged, Size: len(tagged), Meta: string(meta),
		})
		if merr != nil {
			httpx.JSON(w, 500, map[string]any{"ok": false, "error": "internal error"})
			return
		}
		images = append(images, map[string]any{
			"id": id, "url": "/api/media/" + id, "scene": scene, "model": model,
			"image": "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(tagged),
			// AIGC 隐式标识（轮23-4b）：PNG/JPEG 已字节级嵌入并可回读；webp/未知格式如实 false
			"aigcEmbedded": aigcEmb,
		})
	}
	// quota：渠道就绪时回 {used,cap,remaining,plan}（生成后重读含本次）；无渠道在上方已 501，不假报数字。
	quotaOut := a.imageQuotaStatus(r.Context(), s.TenantID, imgSource)
	var quotaVal any
	if quotaOut != nil {
		quotaVal = quotaOut
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "images": images, "quota": quotaVal})
}
