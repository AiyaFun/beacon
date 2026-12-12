package secrets

import (
	"strings"
	"testing"
)

// 虚构主密钥（非真实配置），验证与 TS 格式互通的形状：三段 base64、篡改必失败、生产缺钥 fail-closed。
const fakeKey = "test-only-master-key-0123456789abcdef"

func TestRoundTripAndTamper(t *testing.T) {
	enc, err := Encrypt(`{"verificationToken":"vt-test","encryptKey":"ek-test"}`, fakeKey, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(strings.Split(enc, ".")) != 3 {
		t.Fatalf("格式应三段: %s", enc)
	}
	plain, err := Decrypt(enc, fakeKey, false)
	if err != nil || !strings.Contains(plain, "vt-test") {
		t.Fatalf("解密 %q %v", plain, err)
	}
	if _, err := Decrypt(enc, "wrong-master-key-0123456789abcdef00", false); err == nil {
		t.Fatal("错钥应失败")
	}
	parts := strings.Split(enc, ".")
	tampered := parts[0] + "." + parts[1] + "." + parts[2][:len(parts[2])-2] + "AA"
	if _, err := Decrypt(tampered, fakeKey, false); err == nil {
		t.Fatal("篡改应失败")
	}
	if _, err := Decrypt(enc, "", true); err == nil {
		t.Fatal("生产缺主密钥应 fail-closed")
	}
	if got, err := Decrypt("", "", true); err != nil || got != "" {
		t.Fatalf("空密文应空串: %q %v", got, err)
	}
}
