// Package jose：JWS / JWT 的最小实现（只用标准库）。
//
// 平台用到的算法只有 ES256（自己的 token、APNs、Apple、华为 IAP）、RS256（Google 服务账号、验 Apple / Google 登录）、
// PS256（华为推送服务账号）。实现按 RFC 7515 / 7518：ES256 签名是 r‖s 各 32 字节（不是 DER）。
package jose

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"iyunci.cn/account/pkg/jsonx"
)

var b64 = base64.RawURLEncoding

// B64 base64url 无填充编码。
func B64(b []byte) string { return b64.EncodeToString(b) }

// UnB64 解 base64url（容忍带填充的输入）。
func UnB64(s string) ([]byte, error) { return b64.DecodeString(strings.TrimRight(s, "=")) }

// Sign 生成紧凑序列化的 JWS：header、payload 保持调用方给的键顺序。
func Sign(header, payload *jsonx.Object, key crypto.Signer) (string, error) {
	hb, err := jsonx.Marshal(header)
	if err != nil {
		return "", err
	}
	pb, err := jsonx.Marshal(payload)
	if err != nil {
		return "", err
	}
	input := B64(hb) + "." + B64(pb)
	sig, err := SignRaw(header.S("alg"), []byte(input), key)
	if err != nil {
		return "", err
	}
	return input + "." + B64(sig), nil
}

// SignRaw 按 JWS 算法对 input 签名。
func SignRaw(alg string, input []byte, key crypto.Signer) ([]byte, error) {
	h := sha256.Sum256(input)
	switch alg {
	case "ES256":
		k, ok := key.(*ecdsa.PrivateKey)
		if !ok {
			return nil, errors.New("ES256 需要 EC 私钥")
		}
		r, s, err := ecdsa.Sign(rand.Reader, k, h[:])
		if err != nil {
			return nil, err
		}
		return rawSig(r, s, (k.Curve.Params().BitSize+7)/8), nil
	case "RS256":
		k, ok := key.(*rsa.PrivateKey)
		if !ok {
			return nil, errors.New("RS256 需要 RSA 私钥")
		}
		return rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, h[:])
	case "PS256":
		k, ok := key.(*rsa.PrivateKey)
		if !ok {
			return nil, errors.New("PS256 需要 RSA 私钥")
		}
		return rsa.SignPSS(rand.Reader, k, crypto.SHA256, h[:], &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash})
	}
	return nil, fmt.Errorf("不支持的算法 %s", alg)
}

func rawSig(r, s *big.Int, size int) []byte {
	out := make([]byte, 2*size)
	r.FillBytes(out[:size])
	s.FillBytes(out[size:])
	return out
}

// VerifyRaw 验 JWS 签名（ES256 要 r‖s 格式）。
func VerifyRaw(alg string, input, sig []byte, pub crypto.PublicKey) bool {
	h := sha256.Sum256(input)
	switch alg {
	case "ES256":
		k, ok := pub.(*ecdsa.PublicKey)
		if !ok || len(sig) != 64 || k.Curve != elliptic.P256() {
			return false
		}
		r := new(big.Int).SetBytes(sig[:32])
		s := new(big.Int).SetBytes(sig[32:])
		return ecdsa.Verify(k, h[:], r, s)
	case "RS256":
		k, ok := pub.(*rsa.PublicKey)
		return ok && rsa.VerifyPKCS1v15(k, crypto.SHA256, h[:], sig) == nil
	case "PS256":
		k, ok := pub.(*rsa.PublicKey)
		return ok && rsa.VerifyPSS(k, crypto.SHA256, h[:], sig, nil) == nil
	}
	return false
}

// Parsed 是拆开的 JWS。
type Parsed struct {
	Header       *jsonx.Object
	Payload      *jsonx.Object
	PayloadBytes []byte
	SigningInput string
	Signature    []byte
}

// Parse 拆紧凑序列化（不验签）。payload 不是 JSON 对象时 Payload 为 nil。
func Parse(token string) (*Parsed, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.New("不是 JWS")
	}
	hb, err := UnB64(parts[0])
	if err != nil {
		return nil, errors.New("JWS header 不是 base64url")
	}
	header, err := jsonx.ParseObject(hb)
	if err != nil {
		return nil, errors.New("JWS header 不是 JSON")
	}
	pb, err := UnB64(parts[1])
	if err != nil {
		return nil, errors.New("JWS payload 不是 base64url")
	}
	sig, err := UnB64(parts[2])
	if err != nil {
		return nil, errors.New("JWS 签名不是 base64url")
	}
	p := &Parsed{Header: header, PayloadBytes: pb, SigningInput: parts[0] + "." + parts[1], Signature: sig}
	if o, err := jsonx.ParseObject(pb); err == nil {
		p.Payload = o
	}
	return p, nil
}

// ───── 密钥 ─────

// ParsePrivateKeyPEM 认 PKCS#8（BEGIN PRIVATE KEY）、PKCS#1（BEGIN RSA PRIVATE KEY）、SEC1（BEGIN EC PRIVATE KEY）。
func ParsePrivateKeyPEM(pemText string) (crypto.Signer, error) {
	block, _ := pem.Decode([]byte(strings.TrimSpace(pemText)))
	if block == nil {
		return nil, errors.New("不是 PEM 私钥")
	}
	if k, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		s, ok := k.(crypto.Signer)
		if !ok {
			return nil, errors.New("不支持的私钥类型")
		}
		return s, nil
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	if k, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	return nil, errors.New("私钥格式不认识（要 PKCS#8 / PKCS#1 / SEC1 PEM）")
}

// ParsePublicKeyPEM 认 SPKI（BEGIN PUBLIC KEY）、PKCS#1 RSA 公钥、证书（取证书里的公钥）。
func ParsePublicKeyPEM(pemText string) (crypto.PublicKey, error) {
	block, _ := pem.Decode([]byte(strings.TrimSpace(pemText)))
	if block == nil {
		return nil, errors.New("不是 PEM 公钥")
	}
	switch block.Type {
	case "CERTIFICATE":
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, err
		}
		return c.PublicKey, nil
	case "RSA PUBLIC KEY":
		return x509.ParsePKCS1PublicKey(block.Bytes)
	}
	return x509.ParsePKIXPublicKey(block.Bytes)
}

// PublicKeyPEM 公钥 → SPKI PEM（和 Node 的 key.export({type:'spki', format:'pem'}) 同样的格式）。
func PublicKeyPEM(pub crypto.PublicKey) (string, error) {
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})), nil
}

// JWK 公钥 / 私钥的 JSON 表示（只用到 EC 和 RSA）。
type JWK struct {
	Kty string `json:"kty"`
	Crv string `json:"crv,omitempty"`
	X   string `json:"x,omitempty"`
	Y   string `json:"y,omitempty"`
	D   string `json:"d,omitempty"`
	N   string `json:"n,omitempty"`
	E   string `json:"e,omitempty"`
	Kid string `json:"kid,omitempty"`
	Alg string `json:"alg,omitempty"`
	Use string `json:"use,omitempty"`
}

// ECPrivateKey 从 JWK 还原 P-256 私钥（并核对 d 和 x/y 是同一把）。
func (j JWK) ECPrivateKey() (*ecdsa.PrivateKey, error) {
	pub, err := j.ECPublicKey()
	if err != nil {
		return nil, err
	}
	d, err := UnB64(j.D)
	if err != nil || len(d) == 0 || len(d) > 32 {
		return nil, errors.New("JWK 缺 d 或长度不对")
	}
	raw := make([]byte, 32)
	copy(raw[32-len(d):], d)
	k, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
	if err != nil {
		return nil, fmt.Errorf("JWK 的 d 不对：%w", err)
	}
	if !k.PublicKey.Equal(pub) {
		return nil, errors.New("JWK 的 d 和 x/y 不匹配")
	}
	return k, nil
}

// ECPublicKey 从 JWK 还原 P-256 公钥（点必须在曲线上）。
func (j JWK) ECPublicKey() (*ecdsa.PublicKey, error) {
	if j.Kty != "EC" || j.Crv != "P-256" {
		return nil, errors.New("不是 P-256 JWK")
	}
	x, err1 := UnB64(j.X)
	y, err2 := UnB64(j.Y)
	if err1 != nil || err2 != nil || len(x) == 0 || len(y) == 0 || len(x) > 32 || len(y) > 32 {
		return nil, errors.New("JWK 的 x/y 不对")
	}
	pt := make([]byte, 65)
	pt[0] = 4
	copy(pt[33-len(x):33], x)
	copy(pt[65-len(y):], y)
	return ecdsa.ParseUncompressedPublicKey(elliptic.P256(), pt)
}

// RSAPublicKey 从 JWK 还原 RSA 公钥。
func (j JWK) RSAPublicKey() (*rsa.PublicKey, error) {
	if j.Kty != "RSA" {
		return nil, errors.New("不是 RSA JWK")
	}
	n, err1 := UnB64(j.N)
	e, err2 := UnB64(j.E)
	if err1 != nil || err2 != nil || len(n) == 0 || len(e) == 0 || len(e) > 4 {
		return nil, errors.New("RSA JWK 的 n/e 不对")
	}
	ev := 0
	for _, b := range e {
		ev = ev<<8 | int(b)
	}
	return &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: ev}, nil
}

// PublicKey 按 kty 还原公钥。
func (j JWK) PublicKey() (crypto.PublicKey, error) {
	switch j.Kty {
	case "EC":
		return j.ECPublicKey()
	case "RSA":
		return j.RSAPublicKey()
	}
	return nil, fmt.Errorf("不支持的 kty %s", j.Kty)
}

// ECPublicJWK P-256 公钥 → JWK 的 x / y。
func ECPublicJWK(pub *ecdsa.PublicKey) (x, y string) {
	pt := UncompressedPoint(pub)
	return B64(pt[1:33]), B64(pt[33:])
}

// UncompressedPoint P-256 公钥的未压缩点 0x04‖X‖Y（App Attest 的 key_id 是它的 SHA-256）。
func UncompressedPoint(pub *ecdsa.PublicKey) []byte {
	b, err := pub.Bytes()
	if err != nil {
		return nil
	}
	return b
}
