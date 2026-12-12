package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"iyunci.cn/beacon/internal/config"
	"iyunci.cn/beacon/internal/platform"
	"iyunci.cn/beacon/internal/store"
)

func TestPlatformEventsWebhook(t *testing.T) {
	st := store.NewMemory()
	secret := "test_webhook_secret_abcdef1234567890"

	app := &App{
		Cfg:   config.Config{},
		Store: st,
		Platform: platform.New(platform.Config{
			AppID:         "beacon",
			WebhookSecret: secret,
		}, nil),
	}

	h := app.Router()

	// 1. 无签名请求 -> 401
	rec := httptest.NewRecorder()
	req, _ := http.NewRequest("POST", "/api/app/platform-events", bytes.NewReader([]byte(`{"event":"webhook.test"}`)))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	// 2. 正常连通性测试 webhook.test -> 200
	payload := []byte(`{"id":101,"event":"webhook.test","data":{"uid":"00000000-0000-0000-0000-000000000000","note":"verify-app"}}`)
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(payload)
	sig := hex.EncodeToString(mac.Sum(nil))

	rec = httptest.NewRecorder()
	req, _ = http.NewRequest("POST", "/api/app/platform-events", bytes.NewReader(payload))
	req.Header.Set("X-Account-Timestamp", ts)
	req.Header.Set("X-Account-Signature", sig)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for webhook.test, got %d: %s", rec.Code, rec.Body.String())
	}
	var res map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	if res["ok"] != true {
		t.Fatalf("expected ok: true, got %v", res)
	}

	// 3. account.deleted -> 删账号
	testUID := "usr_delete_123"
	phone := "13800138000"
	_, err := st.CreateMemberWithAccountID(req.Context(), "default", "测试用户", &phone, &testUID, "owner")
	if err != nil {
		t.Fatalf("create member error: %v", err)
	}
	if m, _ := st.FindMemberByAccountID(req.Context(), testUID); m == nil {
		t.Fatalf("member should exist before delete")
	}

	delPayload := []byte(`{"id":102,"event":"account.deleted","data":{"uid":"usr_delete_123"}}`)
	mac = hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(delPayload)
	sig = hex.EncodeToString(mac.Sum(nil))

	rec = httptest.NewRecorder()
	req, _ = http.NewRequest("POST", "/api/app/platform-events", bytes.NewReader(delPayload))
	req.Header.Set("X-Account-Timestamp", ts)
	req.Header.Set("X-Account-Signature", sig)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for account.deleted, got %d", rec.Code)
	}
	if m, _ := st.FindMemberByAccountID(req.Context(), testUID); m != nil {
		t.Fatalf("member should be deleted after account.deleted event")
	}
}

func TestPlatformWechatCallbackBridge(t *testing.T) {
	app := &App{
		Platform: platform.New(platform.Config{
			Issuer: "https://id.iyunci.cn",
			AppID:  "beacon",
		}, nil),
	}
	h := app.Router()

	rec := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/v1/oauth/wechat/callback?code=wx_test_code&state=wx_test_state", nil)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusFound {
		t.Fatalf("expected 302 redirect, got %d", rec.Code)
	}
	loc := rec.Header().Get("Location")
	expected := "https://id.iyunci.cn/v1/oauth/wechat/callback?code=wx_test_code&state=wx_test_state"
	if loc != expected {
		t.Fatalf("expected Location %s, got %s", expected, loc)
	}
}

func TestResolveMemberByWechatOpenID(t *testing.T) {
	st := store.NewMemory()
	wxOpenID := "o8_mock_wechat_openid_123"
	mID := "mem_legacy_wechat"
	tID := "t_legacy_wechat"
	name := "老微信创作者"

	st.Members = append(st.Members, store.MemberRecord{
		ID:           mID,
		TenantID:     tID,
		Name:         name,
		WechatOpenID: &wxOpenID,
	})

	found, err := st.FindMemberByWechatOpenID(context.Background(), wxOpenID)
	if err != nil || found == nil {
		t.Fatalf("expected to find member by wechatOpenId")
	}
	if found.ID != mID {
		t.Fatalf("expected %s, got %s", mID, found.ID)
	}

	accountUID := "00000000-0000-0000-0000-000000000001"
	_ = st.SetMemberAccountID(context.Background(), mID, accountUID)

	linked, err := st.FindMemberByAccountID(context.Background(), accountUID)
	if err != nil || linked == nil {
		t.Fatalf("expected to find member by accountID after linking")
	}
	if linked.ID != mID {
		t.Fatalf("expected linked ID %s, got %s", mID, linked.ID)
	}
}

func TestPlatformEntitlementEvents(t *testing.T) {
	secret := "test_platform_webhook_secret_999"
	st := store.NewMemory()
	app := &App{
		Store: st,
		Platform: platform.New(platform.Config{
			Issuer:        "https://id.iyunci.cn",
			AppID:         "beacon",
			WebhookSecret: secret,
		}, nil),
	}
	h := app.Router()

	ctx := context.Background()
	testUID := "usr_entitlement_test"
	tenantID := "t_entitlement_1"
	phone := "13900139000"
	_, err := st.CreateMemberWithAccountID(ctx, tenantID, "权益用户", &phone, &testUID, "owner")
	if err != nil {
		t.Fatalf("create member error: %v", err)
	}

	// 1. entitlement.granted
	grantPayload := []byte(`{
		"id": 201,
		"event": "entitlement.granted",
		"data": {
			"uid": "usr_entitlement_test",
			"app_id": "beacon",
			"product_id": "personal_monthly",
			"entitlement_key": "personal",
			"kind": "period",
			"status": "active",
			"expires_at": "2026-11-20T16:00:00.123456Z"
		}
	}`)
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(grantPayload)
	sig := hex.EncodeToString(mac.Sum(nil))

	rec := httptest.NewRecorder()
	req, _ := http.NewRequest("POST", "/api/app/platform-events", bytes.NewReader(grantPayload))
	req.Header.Set("X-Account-Timestamp", ts)
	req.Header.Set("X-Account-Signature", sig)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for entitlement.granted, got %d", rec.Code)
	}

	plan, exp, err := st.GetTenantPlan(ctx, tenantID)
	if err != nil {
		t.Fatalf("get tenant plan error: %v", err)
	}
	if plan != "personal" {
		t.Fatalf("expected plan personal, got %s", plan)
	}
	if exp == nil {
		t.Fatalf("expected plan expiresAt not nil")
	}

	// 2. entitlement.revoked
	revokePayload := []byte(`{
		"id": 202,
		"event": "entitlement.revoked",
		"data": {
			"uid": "usr_entitlement_test",
			"app_id": "beacon",
			"product_id": "personal_monthly",
			"status": "revoked"
		}
	}`)
	mac = hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(revokePayload)
	sig = hex.EncodeToString(mac.Sum(nil))

	rec = httptest.NewRecorder()
	req, _ = http.NewRequest("POST", "/api/app/platform-events", bytes.NewReader(revokePayload))
	req.Header.Set("X-Account-Timestamp", ts)
	req.Header.Set("X-Account-Signature", sig)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for entitlement.revoked, got %d", rec.Code)
	}

	plan, _, _ = st.GetTenantPlan(ctx, tenantID)
	if plan != "free" {
		t.Fatalf("expected plan free after revoke, got %s", plan)
	}
}
