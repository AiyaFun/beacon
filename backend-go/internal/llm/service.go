package llm

// Gateway 是网关编排层：对位 TS llmComplete / llmCompleteStream 的可迁骨架。
// 流程：resolve → assert 配额 → 调上游 → recordUsage；失败 release 配额。
// 与 TS 的刻意差异（闸门，如实标注）：TS 在真实调用失败/JSON 不合法时降级
// Mock 并 degraded=true——Mock 示例内容冒充真实回复在 Go 侧不做，失败如实
// 返回错误由调用方处置；记账经 Recorder 注入（PG LlmCallLog 写入待 store 迁）。

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// UsageRecord 对位 LlmCallLog 一行（fn/provider/model/mocked/tokens/source/degraded）。
type UsageRecord struct {
	TenantID, Fn, Provider, Model, Source string
	Mocked, Degraded                      bool
	PromptTokens, CompletionTokens        int
	CostUsd                               float64
	RunID                                 string // 属于哪次 AI 执行（空=非执行器）
	ByJob                                 string // 定时任务代跑的 JobName（空=用户当场发起）
	At                                    time.Time
}

// Recorder 记账注入点；nil = 不记账（仅限测试）。
type Recorder func(ctx context.Context, rec UsageRecord)

// Gateway 汇齐编排依赖（每次调用现组装 Resolver，渠道行由调用方按租户读出）。
type Gateway struct {
	Quota  *QuotaGate
	Record Recorder
}

func (g *Gateway) record(ctx context.Context, rec UsageRecord) {
	if g.Record == nil {
		return
	}
	if rec.At.IsZero() {
		rec.At = time.Now()
	}
	g.Record(ctx, rec)
}

// Complete 整段完成：选路→配额→调用→记账；JSON 不合法重试一次（与 TS 一致），
// 仍不合法如实报错（TS 此处降级 Mock，Go 标闸门不假装）。
func (g *Gateway) Complete(ctx context.Context, tenantID string, res *Resolver, req Request, preferFn string) (Result, error) {
	client, source, err := res.Resolve(req.Fn, preferFn, req.ProviderID)
	if err != nil {
		return Result{}, err
	}
	if g.Quota != nil {
		if err := g.Quota.Assert(tenantID, source); err != nil {
			return Result{}, err
		}
	}
	out, err := client.CompleteFull(ctx, req)
	if err == nil && req.JSON && !json.Valid([]byte(strings.TrimSpace(out.Text))) {
		out, err = client.CompleteFull(ctx, req) // JSON 不合法重试一次（与 TS 一致）
		if err == nil && !json.Valid([]byte(strings.TrimSpace(out.Text))) {
			err = errors.New("llm: invalid JSON after retry")
		}
	}
	if err != nil {
		if g.Quota != nil {
			g.Quota.Release(tenantID, source)
		}
		return Result{}, err
	}
	out.Source = source
	g.record(ctx, UsageRecord{TenantID: tenantID, Fn: req.Fn, Provider: out.Provider, Model: out.Model,
		Source: source, PromptTokens: out.Usage.PromptTokens, CompletionTokens: out.Usage.CompletionTokens,
		RunID: req.RunID, ByJob: req.ByJob})
	return out, nil
}

// Stream 流式：选路→配额→转发增量；结束恰好记账一次（断线时已产出照常记，
// completionTokens≈len/3 估算，与 TS 一致）；出错 release 配额不记账。
func (g *Gateway) Stream(ctx context.Context, tenantID string, res *Resolver, req Request, preferFn string) (<-chan string, error) {
	client, source, err := res.Resolve(req.Fn, preferFn, req.ProviderID)
	if err != nil {
		return nil, err
	}
	if g.Quota != nil {
		if err := g.Quota.Assert(tenantID, source); err != nil {
			return nil, err
		}
	}
	raw, err := client.Stream(ctx, req)
	if err != nil {
		if g.Quota != nil {
			g.Quota.Release(tenantID, source)
		}
		return nil, err
	}
	out := make(chan string)
	go func() {
		defer close(out)
		var full strings.Builder
		for delta := range raw {
			full.WriteString(delta)
			select {
			case <-ctx.Done():
			case out <- delta:
			}
		}
		// 上游 channel 关闭 = 正常结束或客户端断线；用 WithoutCancel 保底落账防止断流逃避计费。
		recCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		g.record(recCtx, UsageRecord{TenantID: tenantID, Fn: req.Fn, Provider: client.Name, Model: client.Model,
			Source: source, CompletionTokens: len([]rune(full.String())) / 3,
			RunID: req.RunID, ByJob: req.ByJob})
	}()
	return out, nil
}
