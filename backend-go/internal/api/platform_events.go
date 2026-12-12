package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

// platformEvents 收取云磁统一账号中心推来的 Webhook 事件（HMAC-SHA256 签名校验）
// 事件类型包括：
// - webhook.test: 连通性测试，直接返回 200 {"ok": true}
// - account.deleted / app_link.deleted: 清除该账号在烽火台的数据与会话
// - account.merged: 账号合并，将 absorbed_uid 合并迁移至 uid
func (a *App) platformEvents(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	if a.Platform == nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "platform not initialized"})
		return
	}

	const maxEventBodyBytes = 1 << 20
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, maxEventBodyBytes+1))
	if err != nil {
		httpx.JSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "read body error"})
		return
	}
	if len(rawBody) > maxEventBodyBytes {
		httpx.JSON(w, http.StatusRequestEntityTooLarge, map[string]any{"ok": false, "error": "body too large"})
		return
	}

	if !a.Platform.VerifyWebhook(rawBody, r.Header) {
		httpx.JSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "bad_signature"})
		return
	}

	var evt struct {
		ID    any    `json:"id"`
		Event string `json:"event"`
		Data  struct {
			UID            string `json:"uid"`
			AbsorbedUID    string `json:"absorbed_uid"`
			Note           string `json:"note"`
			AppID          string `json:"app_id"`
			ProductID      string `json:"product_id"`
			EntitlementKey string `json:"entitlement_key"`
			Kind           string `json:"kind"`
			Status         string `json:"status"`
			ExpiresAt      string `json:"expires_at"`
		} `json:"data"`
	}

	if err := json.Unmarshal(rawBody, &evt); err != nil {
		httpx.JSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "bad_json"})
		return
	}

	switch {
	case evt.Event == "webhook.test":
		// 平台巡检与 ./ac verify-app beacon 连通性自测，直接返回 200
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "note": "webhook.test received"})
		return

	case evt.Event == "entitlement.granted" || evt.Event == "entitlement.renewed":
		if evt.Data.AppID != "" && a.Platform.AppID() != "" && evt.Data.AppID != a.Platform.AppID() {
			httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "note": "app_id mismatch ignored"})
			return
		}
		uid := strings.TrimSpace(evt.Data.UID)
		plan := strings.TrimSpace(evt.Data.EntitlementKey)
		if plan == "" {
			if strings.Contains(evt.Data.ProductID, "byok") {
				plan = "byok"
			} else {
				plan = "personal"
			}
		}
		switch plan {
		case "byok", "personal", "pro", "team", "enterprise", "free":
		default:
			httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "note": "unknown entitlement_key ignored"})
			return
		}
		var exp *time.Time
		if evt.Data.ExpiresAt != "" {
			if t, err := time.Parse(time.RFC3339Nano, evt.Data.ExpiresAt); err == nil {
				exp = &t
			} else if t, err := time.Parse(time.RFC3339, evt.Data.ExpiresAt); err == nil {
				exp = &t
			}
		}
		if uid != "" {
			if ms, ok := a.Store.(store.MemberStore); ok {
				if err := ms.UpdateTenantPlanByAccountID(r.Context(), uid, plan, exp); err != nil {
					if a.Log != nil {
						a.Log.Error("[platform-events] update plan failed", "uid", uid, "plan", plan, "err", err)
					}
					httpx.JSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "store_error"})
					return
				}
			}
			if a.Log != nil {
				a.Log.Info("[platform-events] entitlement granted/renewed", "uid", uid, "plan", plan, "expiresAt", exp)
			}
		}

	case evt.Event == "entitlement.revoked" || evt.Event == "entitlement.expired":
		if evt.Data.AppID != "" && a.Platform.AppID() != "" && evt.Data.AppID != a.Platform.AppID() {
			httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "note": "app_id mismatch ignored"})
			return
		}
		uid := strings.TrimSpace(evt.Data.UID)
		if uid != "" {
			if ms, ok := a.Store.(store.MemberStore); ok {
				if err := ms.UpdateTenantPlanByAccountID(r.Context(), uid, "free", nil); err != nil {
					if a.Log != nil {
						a.Log.Error("[platform-events] revoke plan failed", "uid", uid, "err", err)
					}
					httpx.JSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "store_error"})
					return
				}
			}
			if a.Log != nil {
				a.Log.Info("[platform-events] entitlement revoked/expired", "uid", uid)
			}
		}

	case evt.Event == "account.deleted" || evt.Event == "app_link.deleted":
		uid := strings.TrimSpace(evt.Data.UID)
		if uid != "" {
			if ms, ok := a.Store.(store.MemberStore); ok {
				if err := ms.DeleteMemberByAccountID(r.Context(), uid); err != nil {
					if a.Log != nil {
						a.Log.Error("[platform-events] delete member failed", "event", evt.Event, "uid", uid, "err", err)
					}
					httpx.JSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "store_error"})
					return
				}
			}
			if a.Log != nil {
				a.Log.Info("[platform-events] user deleted", "event", evt.Event, "uid", uid)
			}
		}

	case evt.Event == "account.merged":
		uid := strings.TrimSpace(evt.Data.UID)
		absorbed := strings.TrimSpace(evt.Data.AbsorbedUID)
		if uid != "" && absorbed != "" && uid != absorbed {
			if ms, ok := a.Store.(store.MemberStore); ok {
				if err := ms.MergeMembersByAccountID(r.Context(), absorbed, uid); err != nil {
					if a.Log != nil {
						a.Log.Error("[platform-events] merge member failed", "uid", uid, "absorbed", absorbed, "err", err)
					}
					httpx.JSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "store_error"})
					return
				}
			}
			if a.Log != nil {
				a.Log.Info("[platform-events] user merged", "uid", uid, "absorbed", absorbed)
			}
		}

	default:
		// 其他事件正常签收
		if a.Log != nil {
			a.Log.Info("[platform-events] event ignored", "event", evt.Event)
		}
	}

	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
}
