// Package embed 文本嵌入通道（轮21）：对位 TS lib/vector/embed.ts。
// 未配 BEACON_EMBED_* 时为特征哈希近似（mocked，2-gram 分桶）——调用方按 TS 口径在
// mocked 时不启用语义能力（聚类走词形、召回走置信、补算跳过），配了才走远端向量。
// 支持 openai（{model,input}→data[].embedding）与 minimax（{model,texts,type:db}→vectors[]，
// 失败回 HTTP 200 看 base_resp）两种报文；维度存储契约 1024，异维走 ProjectTo 确定性降维。
package embed

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf16"
)

// Dim 向量存储契约维度（pgvector 列 vector(1024)，与 TS EMBED_DIM 一致）。
const Dim = 1024

// Embedder 嵌入实现。Mocked=true 表示本地哈希近似（无语义能力，调用方须如实降级）。
type Embedder interface {
	Name() string
	Mocked() bool
	Model() string
	Embed(ctx context.Context, texts []string) ([][]float64, error)
}

// FromEnv 按 BEACON_EMBED_BASE_URL/API_KEY/MODEL/FORMAT 选实现（只读 env，绝不回显 key）。
func FromEnv() Embedder {
	base := strings.TrimSpace(os.Getenv("BEACON_EMBED_BASE_URL"))
	key := strings.TrimSpace(os.Getenv("BEACON_EMBED_API_KEY"))
	if base == "" || key == "" {
		return HashEmbedder{}
	}
	model := os.Getenv("BEACON_EMBED_MODEL")
	if model == "" {
		model = "bge-m3"
	}
	format := strings.ToLower(strings.TrimSpace(os.Getenv("BEACON_EMBED_FORMAT")))
	if format != "minimax" && format != "openai" {
		if strings.Contains(strings.ToLower(base), "minimax") {
			format = "minimax"
		} else {
			format = "openai"
		}
	}
	return &RemoteEmbedder{BaseURL: strings.TrimRight(base, "/"), APIKey: key, ModelID: model, Format: format}
}

// Configured 是否配了远端嵌入（调用方决定是否启用语义能力的总闸）。
func Configured() bool { return !FromEnv().Mocked() }

// HashEmbedder 特征哈希近似（对位 TS HashingEmbedder/featureHash）。
type HashEmbedder struct{}

func (HashEmbedder) Name() string  { return "hash-embed" }
func (HashEmbedder) Mocked() bool  { return true }
func (HashEmbedder) Model() string { return "" }

func (HashEmbedder) Embed(_ context.Context, texts []string) ([][]float64, error) {
	out := make([][]float64, len(texts))
	for i, t := range texts {
		out[i] = FeatureHash(t)
	}
	return out, nil
}

// RemoteEmbedder 远端 embeddings 端点（openai / minimax 两报文）。
type RemoteEmbedder struct {
	BaseURL string
	APIKey  string
	ModelID string
	Format  string // openai | minimax
	HTTP    *http.Client
}

func (r *RemoteEmbedder) Name() string {
	if r.Format == "minimax" {
		return "remote-embed(minimax)"
	}
	return "remote-embed"
}
func (r *RemoteEmbedder) Mocked() bool  { return false }
func (r *RemoteEmbedder) Model() string { return r.ModelID }

func (r *RemoteEmbedder) Embed(ctx context.Context, texts []string) ([][]float64, error) {
	var body map[string]any
	if r.Format == "minimax" {
		body = map[string]any{"model": r.ModelID, "texts": texts, "type": "db"}
	} else {
		body = map[string]any{"model": r.ModelID, "input": texts}
	}
	raw, _ := json.Marshal(body)
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodPost, strings.TrimRight(r.BaseURL, "/")+"/embeddings", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+r.APIKey)
	hc := r.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("embed 失败 %d", resp.StatusCode)
	}
	var vecs [][]float64
	if r.Format == "minimax" {
		var out struct {
			Vectors  [][]float64 `json:"vectors"`
			BaseResp struct {
				StatusCode int    `json:"status_code"`
				StatusMsg  string `json:"status_msg"`
			} `json:"base_resp"`
		}
		if err := json.Unmarshal(data, &out); err != nil {
			return nil, fmt.Errorf("embed 响应解析失败")
		}
		if out.BaseResp.StatusCode != 0 {
			return nil, fmt.Errorf("embed 失败 %d：%s", out.BaseResp.StatusCode, out.BaseResp.StatusMsg)
		}
		vecs = out.Vectors
	} else {
		var out struct {
			Data []struct {
				Embedding []float64 `json:"embedding"`
			} `json:"data"`
		}
		if err := json.Unmarshal(data, &out); err != nil {
			return nil, fmt.Errorf("embed 响应解析失败")
		}
		for _, d := range out.Data {
			vecs = append(vecs, d.Embedding)
		}
	}
	if len(vecs) != len(texts) {
		return nil, fmt.Errorf("embed 返回条数不符：要 %d 得 %d", len(texts), len(vecs))
	}
	for i := range vecs {
		vecs[i] = ProjectTo(vecs[i], Dim)
	}
	return vecs, nil
}

// Cosine 余弦相似（维度不等或零向量回 0）。
func Cosine(a, b []float64) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += a[i] * b[i]
		na += a[i] * a[i]
		nb += b[i] * b[i]
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

// ProjectTo 确定性降维到 dim（对位 TS projectTo：下标散列带符号累加 + L2 归一）。
func ProjectTo(v []float64, dim int) []float64 {
	if dim <= 0 {
		dim = Dim
	}
	out := make([]float64, dim)
	if len(v) == 0 {
		return out
	}
	if len(v) == dim {
		copy(out, v)
	} else {
		for i, x := range v {
			h := uint32(2166136261) ^ uint32(i)
			h *= 16777619
			h ^= h >> 13
			sh := int32(h)
			idx := int(sh)
			if idx < 0 {
				idx = -idx
			}
			sign := 1.0
			if sh&1 != 0 {
				sign = -1
			}
			out[idx%dim] += sign * x
		}
	}
	norm := 0.0
	for _, x := range out {
		norm += x * x
	}
	norm = math.Sqrt(norm)
	if norm == 0 {
		norm = 1
	}
	for i := range out {
		out[i] /= norm
	}
	return out
}

// FeatureHash 特征哈希向量（对位 TS featureHash：单字 + 2-gram、FNV 散列、带符号、归一）。
func FeatureHash(text string) []float64 {
	v := make([]float64, Dim)
	clean := strings.Join(strings.Fields(strings.ToLower(text)), "")
	runes := []rune(clean)
	grams := make([]string, 0, len(runes)*2)
	for _, r := range runes {
		grams = append(grams, string(r))
	}
	for i := 0; i+1 < len(runes); i++ {
		grams = append(grams, string(runes[i:i+2]))
	}
	for _, g := range grams {
		var h uint32 = 2166136261
		for _, u := range utf16.Encode([]rune(g)) {
			h ^= uint32(u)
			h *= 16777619
		}
		sh := int32(h)
		idx := int(sh)
		if idx < 0 {
			idx = -idx
		}
		if sh&1 == 0 {
			v[idx%Dim]++
		} else {
			v[idx%Dim]--
		}
	}
	norm := 0.0
	for _, x := range v {
		norm += x * x
	}
	norm = math.Sqrt(norm)
	if norm == 0 {
		norm = 1
	}
	for i := range v {
		v[i] /= norm
	}
	return v
}
