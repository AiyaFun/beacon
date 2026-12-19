package config

import (
	"os"
	"strconv"
	"strings"
)

// Config 只读环境变量名，绝不在日志中输出值。变量名与 TS 版 1:1 对齐。
type Config struct {
	Port                     int
	DatabaseURL              string // DATABASE_URL（Postgres；SQLite 的 file: 一期不支持，会明确报错）
	Edition                  string // BEACON_EDITION: saas|appliance|private，空=saas
	Env                      string // BEACON_ENV
	HealthToken              string // BEACON_HEALTH_TOKEN
	SiteURL                  string // BEACON_SITE_URL / BEACON_PUBLIC_URL
	DownloadsDir             string // BEACON_GO_DOWNLOADS_DIR，默认 ../public/downloads
	WxPayPublicKeyConfigured bool
	WxPayAppID               string
	WxPayMchID               string
	WxPayAPIV3Key            string // 值只在进程内解密用，绝不打日志
	WxPayPublicKeyPEM        string
	WxPayPublicKeyID         string
	AdminTokenConfigured     bool
	AdminToken               string // BEACON_ADMIN_TOKEN 值：仅进程内比对，绝不打日志
	MasterKey                string // BEACON_MASTER_KEY：仅进程内解密用，绝不打日志/回显
	ExtensionDir             string // BEACON_GO_EXTENSION_DIR，默认 ../extension（executor 脚本分发读 extension/content 与 tools）
	PayVendor                string // BEACON_PAY_VENDOR：wxpay|空（dev Mock）
	WxPaySerialNo            string // BEACON_WXPAY_SERIAL_NO
	WxPayPrivateKeyPEM       string // BEACON_WXPAY_PRIVATE_KEY：仅进程内签名用，绝不打日志
	WxPayNotifyURL           string // BEACON_WXPAY_NOTIFY_URL
	WxPayRefundNotifyURL     string // BEACON_WXPAY_REFUND_NOTIFY_URL
	APIPublishEnabled        bool   // BEACON_API_PUBLISH_ENABLED=1 才允许发布直发闸开启（默认关；真发须测试号+批准）
	DailyHotBaseURL          string // BEACON_DAILYHOT_BASE_URL（只进程内请求用）
	SixtyBaseURL             string // BEACON_60S_BASE_URL
	Hot60sDisabled           bool   // BEACON_60S_DISABLED / BEACON_HOT60S=0
	RssHubBaseURL            string // BEACON_RSSHUB_BASE_URL
	TikHubKey                string // BEACON_TIKHUB_KEY：仅进程内请求用，绝不打日志
	NewRankKey               string // BEACON_NEWRANK_KEY：仅进程内请求用
	BlipbirdKey              string // BEACON_BLIPBIRD_KEY：仅进程内请求用
	TwitterAPIKey            string // BEACON_TWITTERAPI_KEY：仅进程内请求用
	YouTubeAPIKey            string // BEACON_YOUTUBE_API_KEY：仅进程内请求用
	CDPURL                   string // BEACON_CDP_URL（publisher/sweep 闸门）
	CsWechat                 string // BEACON_CS_WECHAT
	CsEmail                  string // BEACON_CS_EMAIL
}

func cleanEnv(key string) string {
	return strings.Trim(strings.TrimSpace(os.Getenv(key)), `"'`)
}

func Load() Config {
	port := 3071
	if v := cleanEnv("BEACON_GO_PORT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			port = n
		}
	} else if v := cleanEnv("PORT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			port = n
		}
	}
	edition := strings.ToLower(cleanEnv("BEACON_EDITION"))
	if edition == "" {
		edition = "saas"
	}
	site := cleanEnv("BEACON_SITE_URL")
	if site == "" {
		site = cleanEnv("BEACON_PUBLIC_URL")
	}
	dl := cleanEnv("BEACON_GO_DOWNLOADS_DIR")
	if dl == "" {
		dl = "../public/downloads"
	}
	return Config{APIPublishEnabled: cleanEnv("BEACON_API_PUBLISH_ENABLED") == "1", Port: port, DatabaseURL: cleanEnv("DATABASE_URL"), Edition: edition, Env: cleanEnv("BEACON_ENV"), HealthToken: cleanEnv("BEACON_HEALTH_TOKEN"), SiteURL: site, DownloadsDir: dl,
		WxPayPublicKeyConfigured: cleanEnv("BEACON_WXPAY_PUBLIC_KEY") != "" || cleanEnv("BEACON_WXPAY_PUBLIC_KEY_ID") != "",
		WxPayAppID:               cleanEnv("BEACON_WXPAY_APPID"), WxPayMchID: cleanEnv("BEACON_WXPAY_MCHID"), WxPayAPIV3Key: cleanEnv("BEACON_WXPAY_APIV3_KEY"), WxPayPublicKeyPEM: cleanEnv("BEACON_WXPAY_PUBLIC_KEY"), WxPayPublicKeyID: cleanEnv("BEACON_WXPAY_PUBLIC_KEY_ID"),
		PayVendor: cleanEnv("BEACON_PAY_VENDOR"), WxPaySerialNo: cleanEnv("BEACON_WXPAY_SERIAL_NO"), WxPayPrivateKeyPEM: cleanEnv("BEACON_WXPAY_PRIVATE_KEY"), WxPayNotifyURL: cleanEnv("BEACON_WXPAY_NOTIFY_URL"), WxPayRefundNotifyURL: cleanEnv("BEACON_WXPAY_REFUND_NOTIFY_URL"), CsWechat: cleanEnv("BEACON_CS_WECHAT"), CsEmail: cleanEnv("BEACON_CS_EMAIL"),
		DailyHotBaseURL: os.Getenv("BEACON_DAILYHOT_BASE_URL"), SixtyBaseURL: os.Getenv("BEACON_60S_BASE_URL"), RssHubBaseURL: os.Getenv("BEACON_RSSHUB_BASE_URL"),
		Hot60sDisabled: os.Getenv("BEACON_60S_DISABLED") == "1" || os.Getenv("BEACON_HOT60S") == "0",
		BlipbirdKey:    cleanEnv("BEACON_BLIPBIRD_KEY"),
		TikHubKey:      os.Getenv("BEACON_TIKHUB_KEY"), NewRankKey: os.Getenv("BEACON_NEWRANK_KEY"), TwitterAPIKey: os.Getenv("BEACON_TWITTERAPI_KEY"), YouTubeAPIKey: os.Getenv("BEACON_YOUTUBE_API_KEY"), CDPURL: os.Getenv("BEACON_CDP_URL"),
		AdminTokenConfigured: os.Getenv("BEACON_ADMIN_TOKEN") != "", AdminToken: os.Getenv("BEACON_ADMIN_TOKEN"), MasterKey: os.Getenv("BEACON_MASTER_KEY"), ExtensionDir: func() string {
			if v := os.Getenv("BEACON_GO_EXTENSION_DIR"); v != "" {
				return v
			}
			return "../extension"
		}()}
}
func (c Config) APIEnabled() bool     { return cleanEnv("BEACON_PUBLIC_API_DISABLED") != "1" } // 全形态（含 SaaS）开放对外 MCP/API，写操作恒走 confirm_each 人工确认闸门
func (c Config) PaymentEnabled() bool { return c.Edition == "saas" }                           // edition 矩阵：只有 saas payment=true
// IsProd 与 TS lib/crypto isProd 一致：BEACON_ENV=prod（Go 侧不读 NODE_ENV，该变量由 Next 进程使用；部署给 Go 时以 BEACON_ENV 为准）。
func (c Config) IsProd() bool { return c.Env == "prod" }

// XTimeline 将竞对动态的密钥和源站绑定，旧密钥不能转发给新服务。
func (c Config) XTimeline() (base, key string) {
	if c.BlipbirdKey != "" {
		return "https://api.blipbird.com", c.BlipbirdKey
	}
	return "https://api.twitterapi.io", c.TwitterAPIKey
}
