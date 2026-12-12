package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
)

// EncryptBytes 与 TS lib/crypto.ts encryptBytes 逐字节对齐：布局 iv(12)|tag(16)|密文。
// 用于形象库图片字节落库加密（人像等敏感素材）。
func EncryptBytes(plain []byte, raw string, isProd bool) ([]byte, error) {
	key, err := DeriveKey(raw, isProd)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	iv := make([]byte, 12)
	if _, err := rand.Read(iv); err != nil {
		return nil, err
	}
	out := gcm.Seal(nil, iv, plain, nil)
	tag := out[len(out)-16:]
	data := out[:len(out)-16]
	res := make([]byte, 0, 12+16+len(data))
	res = append(res, iv...)
	res = append(res, tag...)
	res = append(res, data...)
	return res, nil
}

// DecryptBytes 与 TS decryptBytes 对齐；解不开返回 error（调用方 fail-closed）。
func DecryptBytes(enc []byte, raw string, isProd bool) ([]byte, error) {
	if len(enc) <= 28 {
		return nil, errors.New("密文长度不合法")
	}
	key, err := DeriveKey(raw, isProd)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	iv := enc[:12]
	tag := enc[12:28]
	data := enc[28:]
	ct := append(append([]byte{}, data...), tag...)
	return gcm.Open(nil, iv, ct, nil)
}
