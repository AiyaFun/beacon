package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestHMAC(t *testing.T) {
	mac := hmac.New(sha256.New, []byte("s"))
	mac.Write([]byte("body"))
	sig := hex.EncodeToString(mac.Sum(nil))
	if err := VerifyHMACSHA256Hex("s", []byte("body"), sig); err != nil {
		t.Fatal(err)
	}
	if err := VerifyHMACSHA256Hex("s", []byte("body"), "00"); err != ErrSignatureInvalid {
		t.Fatal(err)
	}
	if err := VerifyHMACSHA256Hex("", []byte("body"), sig); err != ErrSignatureNotConfigured {
		t.Fatal(err)
	}
}
func TestHashToken(t *testing.T) {
	if HashTokenSHA256("bcn_x") == HashTokenSHA256("bcn_y") {
		t.Fatal("hash 碰撞不应发生")
	}
}
