package platform

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func TestVerifyWebhook(t *testing.T) {
	secret := "test_secret_123456789012345678901234567890"
	client := New(Config{
		AppID:         "beacon",
		WebhookSecret: secret,
	}, nil)

	body := []byte(`{"id":1,"event":"webhook.test","data":{"uid":"00000000-0000-0000-0000-000000000000"}}`)
	ts := strconv.FormatInt(time.Now().Unix(), 10)

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(body)
	sig := hex.EncodeToString(mac.Sum(nil))

	req, _ := http.NewRequest("POST", "/api/app/platform-events", nil)
	req.Header.Set("X-Account-Timestamp", ts)
	req.Header.Set("X-Account-Signature", sig)

	if !client.VerifyWebhook(body, req.Header) {
		t.Errorf("expected webhook verification to pass")
	}

	// 伪造签名
	req.Header.Set("X-Account-Signature", "wrong_sig")
	if client.VerifyWebhook(body, req.Header) {
		t.Errorf("expected forged signature to fail")
	}

	// 过期时间戳（> 300s）
	oldTS := fmt.Sprintf("%d", time.Now().Unix()-400)
	mac2 := hmac.New(sha256.New, []byte(secret))
	mac2.Write([]byte(oldTS + "."))
	mac2.Write(body)
	sig2 := hex.EncodeToString(mac2.Sum(nil))
	req.Header.Set("X-Account-Timestamp", oldTS)
	req.Header.Set("X-Account-Signature", sig2)
	if client.VerifyWebhook(body, req.Header) {
		t.Errorf("expected expired timestamp to fail")
	}
}
