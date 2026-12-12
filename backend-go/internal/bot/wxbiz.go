package bot

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// ── 企业微信 WXBizMsgCrypt（lib/bot/wecom.ts 移植，wecom 与 wechat_kf 共用）──

// WecomSignature sha1(sort(token,timestamp,nonce,encrypt).join(""))
func WecomSignature(token, timestamp, nonce, encrypt string) string {
	arr := []string{token, timestamp, nonce, encrypt}
	sort.Strings(arr)
	sum := sha1.Sum([]byte(strings.Join(arr, "")))
	return fmt.Sprintf("%x", sum)
}

func wecomAESKey(encodingAESKey string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(encodingAESKey + "=")
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("EncodingAESKey 解码后应为 32 字节，得 %d", len(key))
	}
	return key, nil
}

// WecomDecrypt AES-256-CBC（key 前 16B 为 IV），手动去 PKCS7，取 [20,20+len) 消息段。
func WecomDecrypt(encodingAESKey, encrypt string) (string, error) {
	key, err := wecomAESKey(encodingAESKey)
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(encrypt)
	if err != nil {
		return "", err
	}
	if len(raw) == 0 || len(raw)%aes.BlockSize != 0 {
		return "", errors.New("密文长度不合法")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	out := make([]byte, len(raw))
	cipher.NewCBCDecrypter(block, key[:16]).CryptBlocks(out, raw)
	pad := int(out[len(out)-1])
	if pad < 1 || pad > 32 || pad > len(out) {
		return "", errors.New("padding 不合法")
	}
	out = out[:len(out)-pad]
	if len(out) < 20 {
		return "", errors.New("明文过短")
	}
	msgLen := int(binary.BigEndian.Uint32(out[16:20]))
	if 20+msgLen > len(out) {
		return "", errors.New("消息长度越界")
	}
	return string(out[20 : 20+msgLen]), nil
}

// WecomEncrypt 把明文按 WXBizMsgCrypt 格式加密（16B 随机前缀 + 4B 长度 + msg + receiveID + PKCS7）。
// 供回调被动回复与契约测试往返使用；random 由调用方注入便于测试。
func WecomEncrypt(encodingAESKey, msg, receiveID string, random16 []byte) (string, error) {
	key, err := wecomAESKey(encodingAESKey)
	if err != nil {
		return "", err
	}
	if len(random16) != 16 {
		return "", errors.New("random16 须 16 字节")
	}
	var buf bytes.Buffer
	buf.Write(random16)
	var lb [4]byte
	binary.BigEndian.PutUint32(lb[:], uint32(len(msg)))
	buf.Write(lb[:])
	buf.WriteString(msg)
	buf.WriteString(receiveID)
	plain := buf.Bytes()
	pad := 32 - len(plain)%32
	for i := 0; i < pad; i++ {
		plain = append(plain, byte(pad))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	out := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, key[:16]).CryptBlocks(out, plain)
	return base64.StdEncoding.EncodeToString(out), nil
}

var xmlTagRes sync.Map // map[string]*regexp.Regexp

func WecomExtractXML(xml, tag string) string {
	var re *regexp.Regexp
	if v, ok := xmlTagRes.Load(tag); ok {
		re = v.(*regexp.Regexp)
	} else {
		re = regexp.MustCompile(`<` + regexp.QuoteMeta(tag) + `><!\[CDATA\[([\s\S]*?)\]\]></` + regexp.QuoteMeta(tag) + `>|<` + regexp.QuoteMeta(tag) + `>([\s\S]*?)</` + regexp.QuoteMeta(tag) + `>`)
		actual, _ := xmlTagRes.LoadOrStore(tag, re)
		re = actual.(*regexp.Regexp)
	}
	m := re.FindStringSubmatch(xml)
	if m == nil {
		return ""
	}
	if m[1] != "" {
		return m[1]
	}
	return m[2]
}

// ── 钉钉入站验签（lib/bot/dingtalk.ts dingtalkVerifySign）──

// DingtalkVerifySign sign = base64(HMAC-SHA256(key=appSecret, msg=timestamp+"\n"+appSecret))
func DingtalkVerifySign(timestamp, appSecret, sign string) bool {
	mac := hmac.New(sha256.New, []byte(appSecret))
	mac.Write([]byte(timestamp + "\n" + appSecret))
	expected := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	return subtle.ConstantTimeCompare([]byte(expected), []byte(sign)) == 1
}

var dingtalkAtRe = regexp.MustCompile(`^@[^\s@]+\s+`)

// StripDingtalkAtPrefix 剥掉「@机器人名 」前缀（可能多层）。
func StripDingtalkAtPrefix(raw string) string {
	t := strings.TrimSpace(raw)
	for dingtalkAtRe.MatchString(t) {
		t = strings.TrimSpace(dingtalkAtRe.ReplaceAllString(t, ""))
	}
	return t
}
