package pay

// 到期/续费提醒的纯函数决策层：对位 TS lib/pay/expiry.ts（不碰 DB、不读时钟）。
// 口径：只对有到期日的非 free 档（含 trial）提醒；过期超 EXPIRED_GRACE_DAYS 不再催；
// 只发当前档（最紧急的未发档），不回头补发已过档。

import (
	"math"
	"time"
)

const ExpiredGraceDays = 7

type ExpiryStage string

const (
	StageExpired ExpiryStage = "expired"
	StageD1      ExpiryStage = "d1"
	StageD3      ExpiryStage = "d3"
	StageD7      ExpiryStage = "d7"
)

var expiryStages = []struct {
	Stage       ExpiryStage
	MaxDaysLeft int
}{
	{StageExpired, 0},
	{StageD1, 1},
	{StageD3, 3},
	{StageD7, 7},
}

type ExpiryNotice struct {
	Stage    ExpiryStage
	DaysLeft int
	IsTrial  bool
	PlanName string
	Title    string
	Body     string
	RefID    string
}

func planDisplayName(plan string) string {
	switch plan {
	case "trial":
		return "试用"
	case "personal":
		return "标准版"
	case "byok":
		return "自带 Key 版"
	}
	return plan // enterprise 等运营手工档：如实用原字符串
}

func DaysLeftOf(expiresAt, now time.Time) int {
	return int(math.Ceil(float64(expiresAt.Sub(now)) / float64(24*time.Hour)))
}

// ExpiryNoticeFor 该租户此刻应发的提醒；nil = 不发。
func ExpiryNoticeFor(plan string, expiresAt *time.Time, now time.Time, sent []ExpiryStage) *ExpiryNotice {
	if plan == "" {
		plan = "free"
	}
	if plan == "free" || expiresAt == nil {
		return nil
	}
	daysLeft := DaysLeftOf(*expiresAt, now)
	if daysLeft < -ExpiredGraceDays {
		return nil
	}
	sentSet := map[ExpiryStage]bool{}
	for _, s := range sent {
		sentSet[s] = true
	}
	var due *struct {
		Stage       ExpiryStage
		MaxDaysLeft int
	}
	for i := range expiryStages {
		if daysLeft <= expiryStages[i].MaxDaysLeft {
			due = &expiryStages[i]
			break
		}
	}
	if due == nil || sentSet[due.Stage] {
		return nil
	}
	isTrial := plan == "trial"
	planName := planDisplayName(plan)
	refID := "plan-expiry:" + expiresAt.UTC().Format("2006-01-02T15:04:05.000Z") + ":" + string(due.Stage)
	if due.Stage == StageExpired {
		title := planName + "已到期，已回落免费版"
		if isTrial {
			title = "试用已到期，已回落免费版"
		}
		return &ExpiryNotice{Stage: due.Stage, DaysLeft: daysLeft, IsTrial: isTrial, PlanName: planName, RefID: refID,
			Title: title,
			Body:  "你的账号、人设记忆、历史作品与数据都完整保留，续费后立即恢复原有额度与自动化任务。"}
	}
	dayWord := "还有 " + itoa(daysLeft) + " 天"
	if daysLeft <= 1 {
		dayWord = "今天"
	}
	title := planName + "还剩 " + itoa(daysLeft) + " 天"
	if daysLeft <= 1 {
		title = planName + "今天到期"
	}
	if isTrial {
		title = "试用还剩 " + itoa(daysLeft) + " 天"
		if daysLeft <= 1 {
			title = "试用今天到期"
		}
		return &ExpiryNotice{Stage: due.Stage, DaysLeft: daysLeft, IsTrial: true, PlanName: planName, RefID: refID,
			Title: title,
			Body:  dayWord + "到期。到期后自动回落免费版（AI 额度大幅下降，自动化任务停跑），数据不会丢。看一眼这些天的产出账本再决定要不要续。"}
	}
	return &ExpiryNotice{Stage: due.Stage, DaysLeft: daysLeft, PlanName: planName, RefID: refID,
		Title: title,
		Body:  dayWord + "到期。手动续费，到期不自动扣款；到期后回落免费版，数据不会丢。"}
}

// SentStagesFrom 从 Notification.refId 列表反解已发档。
func SentStagesFrom(refIDs []string, expiresAt time.Time) []ExpiryStage {
	prefix := "plan-expiry:" + expiresAt.UTC().Format("2006-01-02T15:04:05.000Z") + ":"
	out := []ExpiryStage{}
	for _, r := range refIDs {
		if len(r) <= len(prefix) || r[:len(prefix)] != prefix {
			continue
		}
		stage := ExpiryStage(r[len(prefix):])
		for _, s := range expiryStages {
			if s.Stage == stage {
				out = append(out, stage)
			}
		}
	}
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	if neg {
		return "-" + s
	}
	return s
}
