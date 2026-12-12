package bot

import "fmt"

// ── 私聊发图能力契约（lib/bot/image.ts 的纯判定移植）──
// 红线：只私聊（二维码=凭证，扫码即以本人身份登录，绝不发群）；上限 2MB（企微硬限制取最小口径）；
// 发不了如实降级 unsupported，不假装发出去。真实平台发送（各家 token/上传）不在此处。

const MaxBotImageBytes = 2 * 1024 * 1024

type DMImageCapability struct {
	OK          bool
	Unsupported bool
	Error       string
}

// DMImageCheck 在真正发送前判定这条配置能不能私聊发图（secrets 只传「有没有」，绝不传值）。
func DMImageCheck(provider, userID string, imageBytes int, hasAppSecret bool, inboundKey, agentID string) DMImageCapability {
	if userID == "" {
		return DMImageCapability{Unsupported: true, Error: "不知道该私发给谁（这次采集没有记录发起人的企业应用身份）"}
	}
	if imageBytes > MaxBotImageBytes {
		return DMImageCapability{Error: fmt.Sprintf("图片 %dKB，超过 %dKB 上限", imageBytes/1024, MaxBotImageBytes/1024)}
	}
	switch provider {
	case "feishu":
		if inboundKey == "" || !hasAppSecret {
			return DMImageCapability{Unsupported: true, Error: "飞书要配成自建应用（App ID + App Secret）才能私聊发图"}
		}
	case "wecom":
		if inboundKey == "" || !hasAppSecret || agentID == "" {
			return DMImageCapability{Unsupported: true, Error: "企业微信要配成自建应用（CorpID + Secret + AgentID）才能私聊发图"}
		}
	case "dingtalk":
		if inboundKey == "" || !hasAppSecret || agentID == "" {
			return DMImageCapability{Unsupported: true, Error: "钉钉要配成自建应用（AppKey + AppSecret + AgentId）才能私聊发图"}
		}
	case "telegram":
		// 靠 webhook URL 里的 bot token，由发送层判定
	default:
		return DMImageCapability{Unsupported: true, Error: "这个渠道不支持私聊发图"}
	}
	return DMImageCapability{OK: true}
}
