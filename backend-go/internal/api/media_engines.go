package api

// 批1 出图/方舟生产组装：优先复用租户豆包 BYOK 渠道（与 TS resolveImageProvider ② 一致），
// 其次 env BEACON_IMAGE_LLM_*（出图）/ 豆包渠道（视频）。无任何渠道时回 501 并写明缺配置名，绝不假出图/假分析。

import (
	"context"
	"net/http"
	"os"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/imgmeta"
	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/secrets"
	"iyunci.cn/beacon/internal/store"
	"iyunci.cn/beacon/internal/studio"
)

type doubaoChan struct{ base, model, key string }

func (a *App) doubaoChannel(ctx context.Context, s *store.Session) (doubaoChan, bool) {
	ss, ok := a.Store.(interface {
		ProvidersForLLM(context.Context, string) ([]store.KeysProvider, error)
	})
	if !ok || s == nil {
		return doubaoChan{}, false
	}
	rows, err := ss.ProvidersForLLM(ctx, s.TenantID)
	if err != nil {
		return doubaoChan{}, false
	}
	var fallback *doubaoChan
	for _, r := range rows {
		if r.Vendor != "doubao" || r.Status == "failed" || r.APIKeyEnc == "" {
			continue
		}
		key, derr := secrets.Decrypt(r.APIKeyEnc, a.Cfg.MasterKey, a.Cfg.IsProd())
		if derr != nil || key == "" {
			continue
		}
		c := doubaoChan{base: r.BaseURL, model: r.Model, key: key}
		if r.IsDefault {
			return c, true
		}
		if fallback == nil {
			fallback = &c
		}
	}
	if fallback != nil {
		return *fallback, true
	}
	return doubaoChan{}, false
}

// tagImageAIGC 出图字节第一站打隐式标识（轮23-4b，对位 cover/run.ts 的 injectImageAigcMetadata）：
// PNG iTXt / JPEG XMP 写入，webp/未知格式如实 embedded=false 不假报。
func (a *App) tagImageAIGC(tenantID, kind string, img []byte) ([]byte, string, bool) {
	mime := imgmeta.Sniff(img)
	tagged, emb := imgmeta.Inject(img, mime, imgmeta.MetadataJSON(tenantID+"-"+kind+"-"+randomHex(8)))
	if mime == "" {
		mime = "image/png" // 既有落库口径缺省（嗅探不出时仍按 png 存，embedded 已如实为 false）
	}
	return tagged, mime, emb
}

type coverEngineAdapter struct{ c *llm.ImageClient }

func (e coverEngineAdapter) Generate(ctx context.Context, prompt string, spec studio.CoverSpec) ([]byte, string, error) {
	return e.c.Generate(ctx, prompt, spec.Size)
}

// imageEngineFor 组装出图引擎；ready=false 时已回 501。
func (a *App) imageEngineFor(w http.ResponseWriter, r *http.Request, s *store.Session) (studio.CoverEngine, bool) {
	e, _, ok := a.imageEngineSource(w, r, s)
	return e, ok
}

// imageEngineSource 同 imageEngineFor 并回来源（platform=平台/env 渠道，byok=租户豆包自带 Key）——出图额度按来源分桶。
func (a *App) imageEngineSource(w http.ResponseWriter, r *http.Request, s *store.Session) (studio.CoverEngine, string, bool) {
	if coverEngineOverride != nil {
		return coverEngineOverride, "platform", true
	}
	// env 显式生图渠道优先（TS ③：仅显式配 MODEL 才假设平台 Key 能生图）。
	if key := os.Getenv("BEACON_IMAGE_LLM_API_KEY"); key != "" {
		base := os.Getenv("BEACON_IMAGE_LLM_BASE_URL")
		if base == "" {
			base = "https://ark.cn-beijing.volces.com/api/v3"
		}
		model := os.Getenv("BEACON_IMAGE_LLM_MODEL")
		if model == "" {
			model = "doubao-seedream-4-0-250828"
		}
		return coverEngineAdapter{&llm.ImageClient{Name: "image-env", Model: model, BaseURL: base, APIKey: key}}, "platform", true
	}
	if ch, ok := a.doubaoChannel(r.Context(), s); ok {
		// 复用豆包渠道的 base+key，模型用默认即梦（TS ②口径）。
		return coverEngineAdapter{&llm.ImageClient{Name: "image-byok", Model: "doubao-seedream-4-0-250828", BaseURL: ch.base, APIKey: ch.key}}, "byok", true
	}
	httpx.JSON(w, 501, map[string]any{"ok": false, "code": "not_migrated",
		"error": "无可用出图渠道：需配置 BEACON_IMAGE_LLM_API_KEY/BEACON_IMAGE_LLM_BASE_URL/BEACON_IMAGE_LLM_MODEL 或租户豆包 BYOK 渠道"})
	return nil, "", false
}

// arkVideoChannel 对位 TS resolveVideoProvider：routing.video 显式指派 → 模型名看着支持视频 → 任一豆包渠道。
// 只走租户 BYOK（视频 token 量大，平台不垫付，口径见 TS llmVideo 文件头）；无渠道 ok=false。
func (a *App) arkVideoChannel(ctx context.Context, s *store.Session) (*llm.ArkVideoClient, bool) {
	ss, ok := a.Store.(interface {
		ProvidersForLLM(context.Context, string) ([]store.KeysProvider, error)
	})
	if !ok || s == nil {
		return nil, false
	}
	rows, err := ss.ProvidersForLLM(ctx, s.TenantID)
	if err != nil {
		return nil, false
	}
	type cand struct {
		base, model, key string
		routing          map[string]string
		id               string
	}
	var cands []cand
	for _, r := range rows {
		if r.Vendor != "doubao" || r.Status == "failed" || r.APIKeyEnc == "" {
			continue
		}
		key, derr := secrets.Decrypt(r.APIKeyEnc, a.Cfg.MasterKey, a.Cfg.IsProd())
		if derr != nil || key == "" {
			continue
		}
		cands = append(cands, cand{base: r.BaseURL, model: r.Model, key: key, routing: parseRoutingJSON(r.Routing), id: r.ID})
	}
	if len(cands) == 0 {
		return nil, false
	}
	pick := cands[0]
	for _, c := range cands {
		if c.routing["video"] == c.id {
			pick = c
			break
		}
	}
	if pick.routing["video"] != pick.id {
		for _, c := range cands {
			if studio.LooksVideoCapable(c.model) {
				pick = c
				break
			}
		}
	}
	return &llm.ArkVideoClient{Name: "ark-byok", Model: pick.model, BaseURL: pick.base, APIKey: pick.key}, true
}
