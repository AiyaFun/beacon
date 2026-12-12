// Package secrets 与 TS lib/crypto.ts 的 encryptKey/decryptKey 逐字节对齐：
// AES-256-GCM，key=SHA256(BEACON_MASTER_KEY 原文)，密文格式 ivB64.tagB64.dataB64。
// 本包绝不记录密钥或明文；生产态主密钥缺失/占位/过短时返回错误（fail-closed），不回退默认钥。
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
)

const devFallback = "beacon-dev-master-key-change-in-prod-please"

// DeriveKey 复刻 TS masterKey() 的校验口径。isProd 时 raw 为空/默认/占位/不足32字符均报错。
func DeriveKey(raw string, isProd bool) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if isProd {
		if raw == "" {
			return nil, errors.New("BEACON_MASTER_KEY 未配置")
		}
		if raw == devFallback {
			return nil, errors.New("BEACON_MASTER_KEY 仍是开发态默认密钥")
		}
		if len(raw) < 32 {
			return nil, errors.New("BEACON_MASTER_KEY 长度不足 32")
		}
		for _, bad := range []string{"CHANGE_ME", "CHANGEME", "YOUR_", "PLACEHOLDER"} {
			if strings.Contains(strings.ToUpper(raw), bad) {
				return nil, errors.New("BEACON_MASTER_KEY 仍是模板占位值")
			}
		}
	} else if raw == "" {
		raw = devFallback
	}
	h := sha256.Sum256([]byte(raw))
	return h[:], nil
}

// Encrypt 与 TS encryptKey 输出同格式（供测试向量/未来写 secrets 用）。
func Encrypt(plain string, raw string, isProd bool) (string, error) {
	key, err := DeriveKey(raw, isProd)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	iv := make([]byte, 12)
	if _, err := rand.Read(iv); err != nil {
		return "", err
	}
	out := gcm.Seal(nil, iv, []byte(plain), nil)
	// Go Seal 输出 cipher||tag（tag 在尾 16B）；TS 格式把 tag 单列中段。
	tag := out[len(out)-16:]
	data := out[:len(out)-16]
	return base64.StdEncoding.EncodeToString(iv) + "." + base64.StdEncoding.EncodeToString(tag) + "." + base64.StdEncoding.EncodeToString(data), nil
}

// Decrypt 复刻 TS decryptKey：主密钥错误必须外抛（返回 error），密文损坏返回空串+nil 之外的 error 以便调用方 fail-closed。
// TS 版密文损坏时返回 ""；Go 版返回 error，让 bot 验签层能拒绝而非跳过校验。
func Decrypt(enc string, raw string, isProd bool) (string, error) {
	if enc == "" {
		return "", nil
	}
	key, err := DeriveKey(raw, isProd)
	if err != nil {
		return "", err
	}
	parts := strings.Split(enc, ".")
	if len(parts) != 3 {
		return "", errors.New("cipher format")
	}
	iv, err1 := base64.StdEncoding.DecodeString(parts[0])
	tag, err2 := base64.StdEncoding.DecodeString(parts[1])
	data, err3 := base64.StdEncoding.DecodeString(parts[2])
	if err1 != nil || err2 != nil || err3 != nil || len(tag) != 16 {
		return "", errors.New("cipher decode")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	ct := append(append([]byte{}, data...), tag...)
	plain, err := gcm.Open(nil, iv, ct, nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
