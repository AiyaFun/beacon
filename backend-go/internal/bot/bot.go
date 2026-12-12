// Package bot: 四平台 webhook 的验签/解密/握手层。handleInbound（对话路由）未迁，验签通过后明确 501 而非假装已处理。
package bot

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
)

type Integration struct {
	ID, WorkspaceID, Provider                string
	Enabled                                  bool
	VerificationToken, EncryptKey, AppSecret string
	// AllowCommands 群里允许哪些操作（SanitizeAllowCommands 后的键；空=未配置=全开）。
	AllowCommands []string
	// AgentTemplateID 渠道默认智能体（会话未选时用）。
	AgentTemplateID string
	// SecretsUnreadable: 库里有 secretsEnc 但解密失败/主密钥不可用，验签层必须 fail-closed 而非跳过校验。
	SecretsUnreadable bool
}
type Store interface {
	LookupIntegration(key, provider string) (*Integration, error)
}

// FeishuVerify 与 TS feishuVerifySignature 逐字节一致: sha256(timestamp+nonce+encryptKey+rawBody) hex 定长比较。
func FeishuVerify(timestamp, nonce, encryptKey string, rawBody []byte, signature string) bool {
	h := sha256.Sum256([]byte(timestamp + nonce + encryptKey + string(rawBody)))
	digest := hex.EncodeToString(h[:])
	return subtle.ConstantTimeCompare([]byte(digest), []byte(signature)) == 1
}

// FeishuDecrypt AES-256-CBC, key=sha256(encryptKey), IV=前16B（与 TS 一致）。
func FeishuDecrypt(encryptKey, encryptB64 string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(encryptB64)
	if err != nil {
		return nil, err
	}
	if len(raw) < 32 || (len(raw)-16)%aes.BlockSize != 0 {
		return nil, errors.New("invalid cipher length")
	}
	key := sha256.Sum256([]byte(encryptKey))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	iv := raw[:16]
	ct := append([]byte{}, raw[16:]...)
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(ct, ct)
	// 去 PKCS#7 padding
	if len(ct) == 0 {
		return ct, nil
	}
	pad := int(ct[len(ct)-1])
	if pad == 0 || pad > aes.BlockSize || pad > len(ct) {
		return nil, errors.New("invalid padding")
	}
	for i := len(ct) - pad; i < len(ct); i++ {
		if int(ct[i]) != pad {
			return nil, errors.New("invalid padding")
		}
	}
	return ct[:len(ct)-pad], nil
}
