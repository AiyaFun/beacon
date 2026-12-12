package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
)

var ErrSignatureNotConfigured = errors.New("signature verification not configured")
var ErrSignatureInvalid = errors.New("signature invalid")

func TimingSafeEqual(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// VerifyHMACSHA256Hex 通用 webhook 签名（飞书/钉钉等 HMAC 形态的结构化实现）。
func VerifyHMACSHA256Hex(secret string, body []byte, signatureHex string) error {
	if secret == "" {
		return ErrSignatureNotConfigured
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	expected := hex.EncodeToString(mac.Sum(nil))
	if !TimingSafeEqual(strings.ToLower(signatureHex), expected) {
		return ErrSignatureInvalid
	}
	return nil
}

// VerifyWeChatPayHeaders 只做结构校验：真实 RSA 验签需平台证书，缺配置时 fail-closed 返回 ErrSignatureNotConfigured，绝不假装通过。
func VerifyWeChatPayHeaders(h http.Header, configured bool) error {
	if !configured {
		return ErrSignatureNotConfigured
	}
	for _, k := range []string{"Wechatpay-Timestamp", "Wechatpay-Nonce", "Wechatpay-Signature", "Wechatpay-Serial"} {
		if h.Get(k) == "" {
			return ErrSignatureInvalid
		}
	}
	return errors.New("wechat pay RSA verifier not yet migrated") // 二期接 crypto/rsa + 平台证书后替换
}
func HashTokenSHA256(token string) string {
	s := sha256.Sum256([]byte(token))
	return hex.EncodeToString(s[:])
}
