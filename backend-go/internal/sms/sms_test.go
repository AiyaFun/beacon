package sms

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVolcFakeAndConfigGate(t *testing.T) {
	if _, missing := FromEnv(); len(missing) == 0 {
		t.Fatal("无配置时应报缺配置名")
	}
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"ResponseMetadata":{"RequestId":"x"}}`))
	}))
	defer srv.Close()
	c := &Config{Vendor: "volc", AK: "ak-test", SK: "sk-test", Account: "acc", Sign: "sign", Template: "tpl", Region: "cn-north-1", ParamName: "code", Endpoint: srv.URL}
	if err := c.SendCode(context.Background(), "13800000000", "123456"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(auth, "HMAC-SHA256 Credential=ak-test/") {
		t.Fatalf("签名头形状: %s", auth)
	}
}
