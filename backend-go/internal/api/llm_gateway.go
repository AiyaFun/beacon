package api

// LLM 网关接线：把 store 里的租户渠道（解密后仅内存流转）+ env 兜底组装成
// llm.Resolver，配 Gateway（配额内存计数 + 记账注入点）供 SSE 路由使用。
// 无任何可用渠道时 ready=false，路由维持 501 not_migrated，绝不假流。
// 记账与配额：LlmCallLog 记账落库（store.LlmLogStore）与账本播种已接；
// 跨进程共享计数（Redis）未迁，进程内计数器在多实例下会重复播种，见文档。
// 未迁标注：平台渠道运营配置、ChatGPT Responses 渠道、failure→Mock 降级。

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/llm"
	"iyunci.cn/beacon/internal/secrets"
	"iyunci.cn/beacon/internal/store"
)

// 进程内共享配额计数（单机形态；多实例须换共享实现，已标注）。
var sharedQuotaCounter = llm.NewMemoryCounter()

type gatewayUpstream struct {
	gw     *llm.Gateway
	res    *llm.Resolver
	tenant string
}

func (u *gatewayUpstream) Stream(ctx context.Context, req llm.Request) (<-chan string, error) {
	return u.gw.Stream(ctx, u.tenant, u.res, req, "")
}
func (u *gatewayUpstream) Complete(ctx context.Context, req llm.Request) (string, error) {
	r, err := u.gw.Complete(ctx, u.tenant, u.res, req, "")
	if err != nil {
		return "", err
	}
	return r.Text, nil
}

// llmGatewayFor 组装当前会话租户的上游；ready=false 表示无可用渠道（维持 501）。
func (a *App) llmGatewayFor(ctx context.Context, s *store.Session) (llm.Upstream, bool) {
	if llmUpstreamOverride != nil {
		return llmUpstreamOverride, true
	}
	gw, res, ok := a.gatewayParts(ctx, s)
	if !ok {
		return nil, false
	}
	return &gatewayUpstream{gw: gw, res: res, tenant: s.TenantID}, true
}

// gatewayParts 组装 Resolver+Gateway（渠道解密只在内存流转）；无可用渠道 ready=false。
func (a *App) gatewayParts(ctx context.Context, s *store.Session) (*llm.Gateway, *llm.Resolver, bool) {
	ss, ok := a.Store.(interface {
		ProvidersForLLM(context.Context, string) ([]store.KeysProvider, error)
	})
	if !ok || s == nil {
		return nil, nil, false
	}
	rows, err := ss.ProvidersForLLM(ctx, s.TenantID)
	if err != nil {
		return nil, nil, false
	}
	providers := make([]llm.ProviderRow, 0, len(rows))
	for _, r := range rows {
		key := ""
		if r.APIKeyEnc != "" {
			if plain, derr := secrets.Decrypt(r.APIKeyEnc, a.Cfg.MasterKey, a.Cfg.IsProd()); derr == nil {
				key = plain
			}
		}
		routing := parseRoutingJSON(r.Routing)
		providers = append(providers, llm.ProviderRow{
			ID: r.ID, TenantID: r.TenantID, Label: r.Label, Vendor: r.Vendor, BaseURL: r.BaseURL,
			Model: r.Model, Region: r.Region, Status: r.Status, IsDefault: r.IsDefault,
			Routing: routing, APIKey: key,
		})
	}
	var platformRow *llm.ProviderRow
	if a.Platform != nil && a.Platform.AppSecret() != "" {
		baseURL := strings.TrimRight(a.Platform.Issuer(), "/") + "/v1/ai"
		headers := map[string]string{
			"X-App-Id":     a.Platform.AppID(),
			"X-App-Secret": a.Platform.AppSecret(),
		}
		if s != nil && s.PlatformUID != "" {
			headers["X-Uid"] = s.PlatformUID
		}
		platformRow = &llm.ProviderRow{
			ID:      llm.PlatformProviderID,
			Label:   "云磁平台 AI 网关",
			Vendor:  "platform",
			BaseURL: baseURL,
			Model:   "chat-fast",
			Headers: headers,
		}
	}
	res := &llm.Resolver{
		Providers: providers,
		Platform:  platformRow,
		Env:       llm.EnvFromOS(),
		OverseasAllowed: func(p llm.ProviderRow) bool {
			// 对位 overseasOk：整机/私有化形态整体放行；SaaS 仅 enterprise。
			return a.Cfg.Edition != "saas" || s.Plan == "enterprise"
		},
	}
	// 无渠道快速判定：默认选路都选不出 → 未就绪（显式 providerId 的报错在调用时如实回）。
	if _, _, rerr := res.Resolve("chat", "", ""); rerr != nil {
		return nil, nil, false
	}
	quotaOn := false
	switch strings.ToLower(strings.TrimSpace(os.Getenv("BEACON_QUOTA_ENABLED"))) {
	case "1", "true":
		quotaOn = true
	default:
		quotaOn = a.Cfg.Edition == "saas"
	}
	gw := &llm.Gateway{Quota: &llm.QuotaGate{
		Enabled: quotaOn,
		Counter: sharedQuotaCounter,
		PlanOf:  func(string) string { return s.Plan },
	}}
	// 记账落库 + 配额账本播种：store 实现 LlmLogStore 时接上（PG/内存同契约）。
	if ls, ok := a.Store.(store.LlmLogStore); ok {
		gw.Record = func(c context.Context, rec llm.UsageRecord) {
			row := store.LlmCallRow{
				TenantID: &rec.TenantID, Fn: rec.Fn, Provider: rec.Provider, Model: rec.Model,
				Mocked: rec.Mocked, Degraded: rec.Degraded,
				PromptTokens: rec.PromptTokens, CompletionTokens: rec.CompletionTokens,
				CostUsd: rec.CostUsd, Source: rec.Source, CreatedAt: rec.At,
			}
			if row.Source == "" {
				row.Source = "unknown"
			}
			if rec.RunID != "" {
				row.RunID = &rec.RunID
			}
			if rec.ByJob != "" {
				row.ByJob = &rec.ByJob
			}
			_ = ls.RecordLlmCall(c, row)
		}
		gw.Quota.LedgerCount = func(tenantID, source string, since time.Time) (int, error) {
			return ls.CountLlmCalls(context.Background(), tenantID, source, since)
		}
	}
	return gw, res, true
}

func parseRoutingJSON(s string) map[string]string {
	out := map[string]string{}
	s = strings.TrimSpace(s)
	if s == "" || s == "{}" {
		return out
	}
	var m map[string]string
	if err := json.Unmarshal([]byte(s), &m); err == nil && m != nil {
		return m
	}
	return out
}
