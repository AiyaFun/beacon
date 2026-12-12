package jose

import (
	"context"
	"crypto"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"iyunci.cn/account/pkg/jsonx"
)

// VerifyOptions：和 jose 的 jwtVerify 选项对应。
type VerifyOptions struct {
	Algorithms     []string // 必填：接受的算法
	Issuers        []string // 非空时 iss 必须是其中之一
	Audiences      []string // 非空时 aud（字符串或数组）至少命中一个
	ClockTolerance int64    // 秒
	Now            time.Time
}

// KeyFunc 按 JWS header 给出候选公钥（多把就逐个试）。
type KeyFunc func(ctx context.Context, header *jsonx.Object) ([]crypto.PublicKey, error)

// ErrInvalid 统一的校验失败（调用方一般只关心成不成功）。
var ErrInvalid = errors.New("jwt 无效")

// Verify 验签并校验 iss / aud / exp / nbf / iat，返回 payload 和 header。
func Verify(ctx context.Context, token string, keys KeyFunc, o VerifyOptions) (*jsonx.Object, *jsonx.Object, error) {
	p, err := Parse(token)
	if err != nil {
		return nil, nil, err
	}
	alg := p.Header.S("alg")
	if !contains(o.Algorithms, alg) {
		return nil, nil, fmt.Errorf("%w：算法 %q 不被接受", ErrInvalid, alg)
	}
	if p.Payload == nil {
		return nil, nil, fmt.Errorf("%w：payload 不是 JSON 对象", ErrInvalid)
	}
	cands, err := keys(ctx, p.Header)
	if err != nil {
		return nil, nil, err
	}
	okSig := false
	for _, k := range cands {
		if VerifyRaw(alg, []byte(p.SigningInput), p.Signature, k) {
			okSig = true
			break
		}
	}
	if !okSig {
		return nil, nil, fmt.Errorf("%w：签名不对", ErrInvalid)
	}
	if err := checkClaims(p.Payload, o); err != nil {
		return nil, nil, err
	}
	return p.Payload, p.Header, nil
}

func checkClaims(pl *jsonx.Object, o VerifyOptions) error {
	now := o.Now
	if now.IsZero() {
		now = time.Now()
	}
	sec := now.Unix()
	if len(o.Issuers) > 0 {
		iss, ok := pl.Str("iss")
		if !ok || !contains(o.Issuers, iss) {
			return fmt.Errorf("%w：iss 不对", ErrInvalid)
		}
	}
	if len(o.Audiences) > 0 {
		hit := false
		switch a := pl.V("aud").(type) {
		case string:
			hit = contains(o.Audiences, a)
		case []any:
			for _, x := range a {
				if s, ok := x.(string); ok && contains(o.Audiences, s) {
					hit = true
				}
			}
		}
		if !hit {
			return fmt.Errorf("%w：aud 不对", ErrInvalid)
		}
	}
	if v, ok := pl.Get("iat"); ok {
		if _, isNum := jsonx.AsNumber(v); !isNum {
			return fmt.Errorf("%w：iat 不是数字", ErrInvalid)
		}
	}
	if v, ok := pl.Get("nbf"); ok {
		n, isNum := jsonx.AsNumber(v)
		if !isNum {
			return fmt.Errorf("%w：nbf 不是数字", ErrInvalid)
		}
		if n > float64(sec+o.ClockTolerance) {
			return fmt.Errorf("%w：还没生效", ErrInvalid)
		}
	}
	if v, ok := pl.Get("exp"); ok {
		n, isNum := jsonx.AsNumber(v)
		if !isNum {
			return fmt.Errorf("%w：exp 不是数字", ErrInvalid)
		}
		if n <= float64(sec-o.ClockTolerance) {
			return fmt.Errorf("%w：已过期", ErrInvalid)
		}
	}
	return nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// ───── JWKS ─────

// MatchJWKs 按 header 从一组 JWK 里挑候选（kid、kty、crv、alg、use 都要对得上）。
func MatchJWKs(keys []JWK, header *jsonx.Object) []crypto.PublicKey {
	alg := header.S("alg")
	kid, hasKid := header.Str("kid")
	var out []crypto.PublicKey
	for _, k := range keys {
		if hasKid && k.Kid != kid {
			continue
		}
		if k.Alg != "" && k.Alg != alg {
			continue
		}
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		switch alg {
		case "ES256":
			if k.Kty != "EC" || k.Crv != "P-256" {
				continue
			}
		case "RS256", "PS256":
			if k.Kty != "RSA" {
				continue
			}
		default:
			continue
		}
		pub, err := k.PublicKey()
		if err == nil {
			out = append(out, pub)
		}
	}
	return out
}

// LocalKeys 固定的一组 JWK。
func LocalKeys(keys []JWK) KeyFunc {
	return func(_ context.Context, h *jsonx.Object) ([]crypto.PublicKey, error) {
		c := MatchJWKs(keys, h)
		if len(c) == 0 {
			return nil, fmt.Errorf("%w：没有匹配的公钥", ErrInvalid)
		}
		return c, nil
	}
}

// RemoteJWKS 远程公钥集（Apple / Google 登录）：缓存 CacheMaxAge；kid 找不到且距上次拉取超过 Cooldown 就重拉一次。
type RemoteJWKS struct {
	URL         string
	CacheMaxAge time.Duration
	Cooldown    time.Duration
	Timeout     time.Duration
	Client      *http.Client

	mu        sync.Mutex
	keys      []JWK
	fetchedAt time.Time
}

func (r *RemoteJWKS) fetch(ctx context.Context) error {
	c := r.Client
	if c == nil {
		c = http.DefaultClient
	}
	to := r.Timeout
	if to == 0 {
		to = 5 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, to)
	defer cancel()
	req, _ := http.NewRequestWithContext(cctx, http.MethodGet, r.URL, nil)
	req.Header.Set("Accept", "application/json")
	res, err := c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode != 200 {
		return fmt.Errorf("JWKS %s 返回 %d", r.URL, res.StatusCode)
	}
	var set struct {
		Keys []JWK `json:"keys"`
	}
	if err := json.Unmarshal(b, &set); err != nil {
		return err
	}
	r.keys, r.fetchedAt = set.Keys, time.Now()
	return nil
}

// KeyFunc 给 Verify 用。
func (r *RemoteJWKS) KeyFunc() KeyFunc {
	return func(ctx context.Context, h *jsonx.Object) ([]crypto.PublicKey, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		maxAge := r.CacheMaxAge
		if maxAge == 0 {
			maxAge = 10 * time.Minute
		}
		cool := r.Cooldown
		if cool == 0 {
			cool = 30 * time.Second
		}
		if r.fetchedAt.IsZero() || time.Since(r.fetchedAt) > maxAge {
			if err := r.fetch(ctx); err != nil {
				return nil, err
			}
		}
		c := MatchJWKs(r.keys, h)
		if len(c) == 0 && time.Since(r.fetchedAt) > cool {
			if err := r.fetch(ctx); err != nil {
				return nil, err
			}
			c = MatchJWKs(r.keys, h)
		}
		if len(c) == 0 {
			return nil, fmt.Errorf("%w：没有匹配的公钥", ErrInvalid)
		}
		return c, nil
	}
}
