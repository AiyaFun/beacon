package auth

import (
	"context"
	"errors"
	"iyunci.cn/beacon/internal/store"
	"net/http"
	"strings"
)

const IngestTokenHeader = "x-beacon-ingest-token"
const IngestKindsHeader = "x-beacon-ingest-kinds"
const IngestTokenInvalid = "采集令牌无效或已停用——到烽火台「接入与密钥 → 插件采集令牌」重新生成一枚，再填进插件设置页。"

var ErrIngestInvalid = errors.New("ingest token invalid")
var ErrAPIInvalid = errors.New("api token invalid")

type Service struct{ Store store.Store }

func (s Service) Ingest(ctx context.Context, r *http.Request) (*store.IngestAuth, error) {
	raw := strings.TrimSpace(r.Header.Get(IngestTokenHeader))
	if raw == "" {
		return nil, ErrIngestInvalid
	}
	a, err := s.Store.ResolveIngestByHashOrPlain(ctx, HashTokenSHA256(raw), raw)
	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, ErrIngestInvalid
	}
	return a, nil
}
func (s Service) Bearer(ctx context.Context, r *http.Request) (*store.APIPrincipal, error) {
	raw := strings.TrimSpace(r.Header.Get("Authorization"))
	raw = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(raw, "Bearer "), "bearer "))
	if !strings.HasPrefix(raw, "bck_") {
		return nil, ErrAPIInvalid
	}
	p, err := s.Store.ResolveAPIToken(ctx, raw)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, ErrAPIInvalid
	}
	if p.Status != "" && p.Status != "active" {
		return nil, ErrAPIInvalid
	}
	return p, nil
}
func ParseKinds(raw string, allowed map[string]bool) []string {
	if raw == "" {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, k := range strings.Split(raw, ",") {
		k = strings.TrimSpace(k)
		if allowed[k] && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}
