// Package accountverify：各 App 的 Go 后端验平台发来的东西——账号 access token、设备证明凭证（X-App-Check）、webhook 签名。
//
// 和 sdk/node/verify.ts 逐行对应（字段名、判定结果一样），只用标准库 + 本仓库的 pkg/jose。
// 各 App 不要自己拿 pkg/jose 拼，用这里的：
//
//	verify := accountverify.NewAccountTokenVerifier(accountverify.Options{AppID: "yueji"})
//	t, err := verify.Verify(r.Context(), bearerToken) // 出错一律 401；t.UID 是平台的账号 id
//
// 只验签名 / 过期 / 发行方 / aud，不回查账号中心。注销、封禁的即时生效靠：
//  1. access token 只有 2 小时；
//  2. 账号中心通过 webhook 推 account.deleted / app_link.deleted，App 收到后在自己库里把用户标记掉；
//     account.merged { uid, absorbed_uid } 时把 account_id = absorbed_uid 的数据改指向 uid。
package accountverify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"iyunci.cn/account/pkg/jose"
	"iyunci.cn/account/pkg/jsonx"
	"iyunci.cn/account/pkg/jsx"
)

// DefaultIssuer 线上账号中心。
const DefaultIssuer = "https://id.iyunci.cn"

// Options 两种 Verifier 共用（对应 verify.ts 的 { issuer, appId }）。
type Options struct {
	Issuer string       // 账号中心地址，空 = DefaultIssuer；末尾的 / 去掉
	AppID  string       // 本 App 的 app_id：token 的 aud 必须是它
	Client *http.Client // 拉公钥用，空 = http.DefaultClient（每次 5 秒超时）
}

// verifier 是两种 token 共用的部分：公钥缓存 1 小时，kid 对不上时最多 30 秒重拉一次（同 verify.ts 的 createRemoteJWKSet）。
type verifier struct {
	issuer string
	appID  string
	jwks   *jose.RemoteJWKS
	now    func() time.Time // 测试用
}

func newVerifier(o Options) verifier {
	issuer := o.Issuer
	if issuer == "" {
		issuer = DefaultIssuer
	}
	issuer = strings.TrimRight(issuer, "/")
	return verifier{
		issuer: issuer,
		appID:  o.AppID,
		jwks:   &jose.RemoteJWKS{URL: issuer + "/.well-known/jwks.json", CacheMaxAge: time.Hour, Cooldown: 30 * time.Second, Client: o.Client},
	}
}

func (v *verifier) verify(ctx context.Context, token, issuer string) (*jsonx.Object, *jsonx.Object, error) {
	// verify.ts 传空 appId 时 jose 会跳过 aud 校验；这里直接拒，免得配漏了谁的 token 都认
	if v.appID == "" {
		return nil, nil, errors.New("accountverify: 没配 AppID")
	}
	var now time.Time
	if v.now != nil {
		now = v.now()
	}
	return jose.Verify(ctx, token, v.jwks.KeyFunc(), jose.VerifyOptions{
		Algorithms: []string{"ES256"}, Issuers: []string{issuer}, Audiences: []string{v.appID}, ClockTolerance: 30, Now: now,
	})
}

// ───── 账号 access token ─────

// AccountToken 对应 verify.ts 的 AccountToken。
type AccountToken struct {
	UID       string `json:"uid"`
	AppID     string `json:"appId"`
	SessionID string `json:"sessionId"`
	AMR       string `json:"amr"`       // 登录方式（amr 的第一个）
	ExpiresAt int64  `json:"expiresAt"` // 秒
}

// AccountTokenVerifier 对应 createAccountTokenVerifier。并发安全，整个进程建一个。
type AccountTokenVerifier struct{ verifier }

func NewAccountTokenVerifier(o Options) *AccountTokenVerifier {
	return &AccountTokenVerifier{newVerifier(o)}
}

// Verify 验 access token（Authorization: Bearer 后面那段）。
func (v *AccountTokenVerifier) Verify(ctx context.Context, token string) (AccountToken, error) {
	pl, _, err := v.verify(ctx, token, v.issuer)
	if err != nil {
		return AccountToken{}, err
	}
	sub := pl.S("sub")
	sid, sidOK := pl.Str("sid") // typeof sid === 'string'：空串也算有
	exp, expOK := pl.Num("exp")
	if sub == "" || !sidOK || !expOK || exp == 0 {
		return AccountToken{}, errors.New("账号中心 token 缺字段")
	}
	amr := "unknown"
	if a, ok := pl.V("amr").([]any); ok {
		amr = "undefined" // String(payload.amr[0])，空数组是 undefined
		if len(a) > 0 {
			amr = jsonx.String(a[0])
		}
	}
	return AccountToken{UID: sub, AppID: v.appID, SessionID: sid, AMR: amr, ExpiresAt: int64(exp)}, nil
}

// ───── 设备证明凭证（docs/设备证明.md）─────
// 客户端请求头 X-App-Check。App 后端的敏感接口（如游客 AI 体验）用它确认请求来自正版 App。
// 和 access token 同一把钥匙，但签发者是 {issuer}/app-check、typ 是 app-check+jwt，两者不能互相冒充。

// AppCheckToken 对应 verify.ts 的 AppCheckToken。
type AppCheckToken struct {
	AppID string `json:"appId"`
	// Sub 对 App Attest 是这台设备这次安装的钥匙，可以当「可信的安装编号」用（比客户端自报的安装 ID 可靠）
	Sub       string `json:"sub"`
	Provider  string `json:"provider"`
	Level     string `json:"level"` // device（设备证明）| captcha（人机验证）
	JTI       string `json:"jti"`
	ExpiresAt int64  `json:"expiresAt"` // 秒
}

// AppCheckVerifier 对应 createAppCheckVerifier。并发安全，整个进程建一个。
type AppCheckVerifier struct{ verifier }

func NewAppCheckVerifier(o Options) *AppCheckVerifier {
	return &AppCheckVerifier{newVerifier(o)}
}

// Verify 验 X-App-Check 的值（r.Header.Get("X-App-Check")，没有就是空串）。
func (v *AppCheckVerifier) Verify(ctx context.Context, token string) (AppCheckToken, error) {
	if token == "" {
		return AppCheckToken{}, errors.New("缺 X-App-Check")
	}
	pl, header, err := v.verify(ctx, token, v.issuer+"/app-check")
	if err != nil {
		return AppCheckToken{}, err
	}
	if header.S("typ") != "app-check+jwt" {
		return AppCheckToken{}, errors.New("不是 App Check 凭证")
	}
	sub, jti, lvl := pl.S("sub"), pl.S("jti"), pl.S("lvl")
	exp, expOK := pl.Num("exp")
	if sub == "" || jti == "" || !expOK || exp == 0 || (lvl != "device" && lvl != "captcha") {
		return AppCheckToken{}, errors.New("App Check 凭证缺字段")
	}
	prv := "undefined" // String(payload.prv)
	if x, ok := pl.Get("prv"); ok {
		prv = jsonx.String(x)
	}
	return AppCheckToken{AppID: v.appID, Sub: sub, Provider: prv, Level: lvl, JTI: jti, ExpiresAt: int64(exp)}, nil
}

// ───── webhook ─────

// DefaultWebhookMaxSkew 时间戳和本机时间最多差多少（verify.ts 的 maxSkewSec = 300）。
const DefaultWebhookMaxSkew = 300 * time.Second

var webhookNow = time.Now // 测试用

// VerifyWebhook 校验账号中心推来的 webhook：X-Account-Signature = HMAC-SHA256(secret, X-Account-Timestamp + "." + 原始请求体) 的十六进制，
// 时间戳和本机差 300 秒以内。rawBody 要用收到的原始字节（先 io.ReadAll、验过再解析），解析后重新序列化会对不上。
func VerifyWebhook(secret string, rawBody []byte, h http.Header) bool {
	return VerifyWebhookSkew(secret, rawBody, h, DefaultWebhookMaxSkew)
}

// VerifyWebhookSkew 同 VerifyWebhook，自己定时间差。
func VerifyWebhookSkew(secret string, rawBody []byte, h http.Header, maxSkew time.Duration) bool {
	ts := headerValue(h, "X-Account-Timestamp")
	sig := headerValue(h, "X-Account-Signature")
	// verify.ts 不查 secret：空密钥的 HMAC 谁都算得出来，没配密钥就当验不过
	if secret == "" || ts == "" || sig == "" {
		return false
	}
	// Number(ts)：不是数字得 NaN，和 verify.ts 一样不算超时——签名是对着原样的 ts 算的，平台不会签这种，别人也伪造不了
	nowSec := float64(webhookNow().UnixMilli()) / 1000
	if math.Abs(nowSec-jsx.NumberStr(ts)) > maxSkew.Seconds() {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(rawBody)
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(sig))
}

// headerValue 同名头出现多次时按 Node 的做法用 ", " 连起来（Express 的 req.headers 就是这样），这样的签名一定对不上。
func headerValue(h http.Header, k string) string {
	return strings.Join(h.Values(k), ", ")
}
