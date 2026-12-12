package api

// 出图日额度（轮23-4a）：对位 lib/quota.ts IMAGE_DAILY_CAPS / imageDailyCapFor / getImageQuotaStatus / assertImageDailyCap。
// cap 按 (plan, source)：platform 分档 {free:5,trial:30,personal:30,byok:5,enterprise:200}、byok 付费档 200 / free 档 5；
// used = LlmCallLog fn='image' 非 mock 今日（北京时间日界）计数；无渠道时 quota 仍 null（如实，不假报）。

import (
	"context"
	"os"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/store"
)

var imageDailyCapsPlatform = map[string]int{"free": 5, "trial": 30, "personal": 30, "byok": 5, "enterprise": 200}

const (
	imageByokPaidCap = 200
	imageByokFreeCap = 5
)

func imageDailyCapFor(plan, source string) int {
	if source == "byok" {
		if plan == "free" {
			return imageByokFreeCap
		}
		if _, ok := imageDailyCapsPlatform[plan]; !ok {
			return imageByokFreeCap
		}
		return imageByokPaidCap
	}
	if c, ok := imageDailyCapsPlatform[plan]; ok {
		return c
	}
	return imageDailyCapsPlatform["free"]
}

type imageQuotaStatus struct {
	Used      int    `json:"used"`
	Cap       int    `json:"cap"`
	Remaining int    `json:"remaining"`
	Plan      string `json:"plan"`
}

// imageQuotaEnabled 对位 quotaEnabled 的 Go 既有口径（llm_gateway）：显式开关优先，否则 SaaS 形态启用。
func (a *App) imageQuotaEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("BEACON_QUOTA_ENABLED"))) {
	case "1", "true":
		return true
	case "0", "false":
		return false
	}
	return a.Cfg.Edition == "saas"
}

func (a *App) imageQuotaStatus(ctx context.Context, tenantID, source string) *imageQuotaStatus {
	bs, ok := a.Store.(store.BillingStore)
	if !ok {
		return nil
	}
	plan, exp, err := bs.GetTenantPlan(ctx, tenantID)
	if err != nil {
		return nil
	}
	eff, _ := effectivePlan(plan, exp, time.Now())
	cap := imageDailyCapFor(eff, source)
	used := 0
	if us, ok := a.Store.(store.ImageUsageStore); ok {
		nowBJ := time.Now().In(beijingLoc)
		since := time.Date(nowBJ.Year(), nowBJ.Month(), nowBJ.Day(), 0, 0, 0, 0, beijingLoc)
		if n, err := us.ImageCallsSince(ctx, tenantID, since); err == nil {
			used = n
		}
	}
	rem := cap - used
	if rem < 0 {
		rem = 0
	}
	return &imageQuotaStatus{Used: used, Cap: cap, Remaining: rem, Plan: eff}
}

// imageQuotaExceededMsg 超限文案（TS 原文）。
func imageQuotaExceededMsg(cap int, source string) string {
	if source == "byok" {
		return "今日 AI 出图已达 " + itoaClip(cap) + " 张上限（自带 Key 的防滥用护栏），明日 0 点重置。"
	}
	return "今日 AI 出图额度已用完（" + itoaClip(cap) + " 张/天）。可在「接入与密钥」配置自己的火山方舟 Key 后按自带 Key 额度出图。"
}
