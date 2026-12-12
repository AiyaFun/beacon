// Package pay 微信支付回调的密码学与授权计算，与 TS lib/pay/sign.ts、plan.ts 逐项对齐。
package pay

import (
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

func VerifySignature(timestamp, nonce, body, signatureB64, publicKeyPEM string) bool {
	if timestamp == "" || nonce == "" || signatureB64 == "" || publicKeyPEM == "" {
		return false
	}
	norm := strings.ReplaceAll(strings.Trim(strings.TrimSpace(publicKeyPEM), `"'`), `\n`, "\n")
	block, _ := pem.Decode([]byte(norm))
	if block == nil {
		return false
	}
	pubAny, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		// 兼容 PKCS#1
		if pk, err2 := x509.ParsePKCS1PublicKey(block.Bytes); err2 == nil {
			pubAny = pk
		} else {
			return false
		}
	}
	pub, ok := pubAny.(*rsa.PublicKey)
	if !ok {
		return false
	}
	sig, err := base64.StdEncoding.DecodeString(signatureB64)
	if err != nil {
		return false
	}
	msg := timestamp + "\n" + nonce + "\n" + body + "\n"
	sum := sha256.Sum256([]byte(msg))
	return rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig) == nil
}

type Resource struct {
	Ciphertext     string `json:"ciphertext"`
	Nonce          string `json:"nonce"`
	AssociatedData string `json:"associated_data"`
}

// DecryptResource AES-256-GCM，authTag=密文末16字节；SetAAD 后 Final 验 tag（Go 的 Open 本就验 tag）。
func DecryptResource(apiV3Key string, r Resource) (json.RawMessage, error) {
	if len([]byte(apiV3Key)) != 32 {
		return nil, fmt.Errorf("APIv3 密钥必须是 32 字节")
	}
	buf, err := base64.StdEncoding.DecodeString(r.Ciphertext)
	if err != nil {
		return nil, err
	}
	if len(buf) <= 16 {
		return nil, errors.New("密文长度不足")
	}
	block, err := aes.NewCipher([]byte(apiV3Key))
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	// Go 的 Seal 把 tag 附在末尾，与微信格式一致，可整体 Open；nonce 原样 utf8。
	plain, err := gcm.Open(nil, []byte(r.Nonce), buf, []byte(r.AssociatedData))
	if err != nil {
		return nil, err
	}
	return plain, nil
}

var pricing = map[string]int64{"personal": 12900, "byok": 6900}

func IsPaidPlan(p string) bool { _, ok := pricing[p]; return ok }

// AddMonths 与 TS addMonths 同口径：加 N 个自然月并对月末钳位（1月31日+1月=2月28/29日）。
func AddMonths(t time.Time, months int) time.Time {
	y, m, d := t.Date()
	first := time.Date(y, m+time.Month(months), 1, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
	ny, nm, _ := first.Date()
	lastDay := time.Date(ny, nm+1, 0, 0, 0, 0, 0, t.Location()).Day()
	if d > lastDay {
		d = lastDay
	}
	return time.Date(ny, nm, d, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
}

type Grant struct {
	NewExpiresAt time.Time
	GrantedDays  int
	BonusDays    int
	Mode         string
}

func ComputeGrant(currentPlan string, currentExpiresAt *time.Time, newPlan string, periodMonths int, now time.Time) Grant {
	days := func(a, b time.Time) int { return int(math.Round(b.Sub(a).Hours() / 24)) }
	if periodMonths == 1188 {
		exp := AddMonths(now, 1188)
		return Grant{exp, days(now, exp), 0, "fresh"}
	}
	active := currentExpiresAt != nil && IsPaidPlan(currentPlan) && currentExpiresAt.After(now)
	if active && currentPlan == newPlan {
		exp := AddMonths(*currentExpiresAt, periodMonths)
		return Grant{exp, days(*currentExpiresAt, exp), 0, "renew"}
	}
	if active && currentPlan != newPlan {
		remainingDays := math.Max(0, currentExpiresAt.Sub(now).Hours()/24)
		residual := remainingDays * (float64(pricing[currentPlan]) / 30)
		bonus := int(math.Floor(residual / (float64(pricing[newPlan]) / 30)))
		exp := AddMonths(now, periodMonths).Add(time.Duration(bonus) * 24 * time.Hour)
		return Grant{exp, days(now, exp), bonus, "upgrade"}
	}
	exp := AddMonths(now, periodMonths)
	return Grant{exp, days(now, exp), 0, "fresh"}
}
