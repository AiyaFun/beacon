package api

import (
	"context"
	"encoding/json"
	"iyunci.cn/beacon/internal/store"
	"strings"
	"testing"
	"time"
)

var sctx = context.Background()

func postJSON(a *App, h map[string]string, path, body string) (int, string) {
	rec := do(a, "POST", path, h, body)
	return rec.Code, rec.Body.String()
}

func TestSettingsGuards501(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	if code, _ := postJSON(a, nil, "/api/app/settings/automation/set", `{"automation":{}}`); code != 401 {
		t.Fatalf("未登录应 401，得 %d", code)
	}
	if code, b := postJSON(a, h, "/api/app/settings/bots/test", `{"id":"x"}`); code != 501 || !strings.Contains(b, "not_migrated") {
		t.Fatalf("bot test 应 501: %d %s", code, b)
	}
	if code, _ := postJSON(a, h, "/api/app/settings/automation/run-now", `{"jobId":"auto_ingest"}`); code != 501 {
		t.Fatalf("run-now 应 501")
	}
	// chatgpt disconnect 批4已写完：无渠道时 200 如实回无渠道可断开（不再是 501 闸门）。
	if code, b := postJSON(a, h, "/api/app/settings/chatgpt/disconnect", `{}`); code != 200 || !strings.Contains(b, `"ok":true`) {
		t.Fatalf("chatgpt disconnect 应 200: %d %s", code, b)
	}
	// viewer 无 byok.manage
	hv := webSession(mem, "viewer")
	if code, b := postJSON(a, hv, "/api/app/settings/keys/providers/delete", `{"id":"x"}`); code != 403 {
		t.Fatalf("viewer 应 403 + label: %d %s", code, b)
	}
}

func TestSettingsAutomationSanitize(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	code, b := postJSON(a, h, "/api/app/settings/automation/set", `{"patch":{"dailyRecommend":false}}`)
	if code != 200 || !strings.Contains(b, `"ok":true`) {
		t.Fatalf("automation set %s", b)
	}
	cfg, _ := mem.GetAutomation(sctx, "ws1")
	if !strings.Contains(cfg, `"dailyRecommend":false`) || !strings.Contains(cfg, `"autoReview":true`) || !strings.Contains(cfg, `"alerts":false`) {
		t.Fatalf("合并默认值不对: %s", cfg)
	}
}

func TestSettingsPassword(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	if _, b := postJSON(a, h, "/api/app/settings/password/set", `{"next":"short"}`); !strings.Contains(b, "至少 8 位") {
		t.Fatalf("短密码应拒: %s", b)
	}
	if _, b := postJSON(a, h, "/api/app/settings/password/set", `{"next":"new-password-9"}`); !strings.Contains(b, `"ok":true`) {
		t.Fatalf("首次设密码应过: %s", b)
	}
	if _, b := postJSON(a, h, "/api/app/settings/password/set", `{"oldPassword":"wrong-password","next":"another-password-1"}`); !strings.Contains(b, "当前密码不对") {
		t.Fatalf("验旧应拦: %s", b)
	}
	if _, b := postJSON(a, h, "/api/app/settings/password/set", `{"oldPassword":"new-password-9","next":"another-password-1"}`); !strings.Contains(b, `"ok":true`) {
		t.Fatalf("验旧对了应过: %s", b)
	}
	stored, err := hashPasswordGo("some-password-1")
	if err != nil || !verifyPasswordGo("some-password-1", &stored) || verifyPasswordGo("some-password-2", &stored) {
		t.Fatalf("scrypt 自洽失败")
	}
	bad := "scrypt:999999999:8:1:AAAAAAAAAAAAAAAAAAAAAA==:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if verifyPasswordGo("x", &bad) {
		t.Fatalf("DoS 参数应拒")
	}
}

func TestKeysProviders(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	if _, b := postJSON(a, h, "/api/app/settings/keys/providers/add", `{"vendor":"evil","apiKey":"sk-x"}`); !strings.Contains(b, `"ok":false`) {
		t.Fatalf("白名单应拒: %s", b)
	}
	if _, b := postJSON(a, h, "/api/app/settings/keys/providers/add", `{"label":"x","vendor":"openai","apiKey":"sk-x","model":"gpt-4o-mini","baseUrl":"https://api.openai.com/v1evil"}`); !strings.Contains(b, `"ok":false`) {
		t.Fatalf("端点后缀绕过应拒: %s", b)
	}
	if _, b := postJSON(a, h, "/api/app/settings/keys/providers/add", `{"label":"深度","vendor":"deepseek","apiKey":" sk-deep ","model":"deepseek-chat","baseUrl":"https://api.deepseek.com"}`); !strings.Contains(b, `"ok":true`) {
		t.Fatalf("添加应过: %s", b)
	}
	list, _ := mem.ProvidersList(sctx, "t1")
	if len(list) != 1 || !list[0].IsDefault || list[0].APIKeyEnc == "" {
		t.Fatalf("默认/加密不对: %+v", list)
	}
	if _, b := postJSON(a, h, "/api/app/settings/keys/providers/add", `{"label":"o","vendor":"openai","apiKey":"sk-x","model":"gpt-4o-mini","baseUrl":"https://api.openai.com/v1"}`); !strings.Contains(b, "企业版") {
		t.Fatalf("海外闸: %s", b)
	}
	if l2, _ := mem.ProvidersList(sctx, "t1"); len(l2) != 1 {
		t.Fatalf("海外失败应回滚")
	}
	if _, b := postJSON(a, h, "/api/app/settings/keys/providers/set-routing", `{"fn":"chat","providerId":"`+list[0].ID+`"}`); !strings.Contains(b, `"ok":true`) {
		t.Fatalf("routing %s", b)
	}
	if _, b := postJSON(a, h, "/api/app/settings/keys/providers/set-routing", `{"fn":"image","providerId":"`+list[0].ID+`"}`); !strings.Contains(b, "豆包") {
		t.Fatalf("image 只能豆包应拦: %s", b)
	}
}

func TestKeysPublishAndIngest(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	if _, b := postJSON(a, h, "/api/app/settings/keys/publish-credential/save", `{"platform":"weibo","appId":"wb1","appSecret":"s3cr3t"}`); !strings.Contains(b, `"ok":true`) {
		t.Fatalf("微博凭证 %s", b)
	}
	// 微博 test 只核授权状态：无 token 应提示先授权
	if _, b := postJSON(a, h, "/api/app/settings/keys/publish-credential/test", `{"platform":"weibo"}`); !strings.Contains(b, "还没授权") {
		t.Fatalf("微博未授权文案: %s", b)
	}
	tok := "enc-token"
	for i := range mem.PublishCreds {
		if mem.PublishCreds[i].Platform == "weibo" {
			mem.PublishCreds[i].TokenEnc = &tok
		}
	}
	if _, b := postJSON(a, h, "/api/app/settings/keys/publish-credential/test", `{"platform":"weibo"}`); !strings.Contains(b, `"ok":true`) {
		t.Fatalf("微博已授权 test 应过: %s", b)
	}
	if _, b := postJSON(a, h, "/api/app/settings/keys/publish-credential/test", `{"platform":"xiaohongshu"}`); !strings.Contains(b, "还没配置") {
		t.Fatalf("未配置应拒: %s", b)
	}
	_, b1 := postJSON(a, h, "/api/app/settings/ingest/issue", `{"label":"采集盒","uaLabel":"检测"}`)
	var o1 map[string]any
	_ = json.Unmarshal([]byte(b1), &o1)
	tok1, _ := o1["token"].(string)
	if !strings.HasPrefix(tok1, "bcn_") {
		t.Fatalf("token 格式: %s", b1)
	}
	_, b2 := postJSON(a, h, "/api/app/settings/ingest/issue", `{"label":"采集盒","uaLabel":"检测"}`)
	var o2 map[string]any
	_ = json.Unmarshal([]byte(b2), &o2)
	if o2["token"] != tok1 {
		t.Fatalf("同 label 应复用同一枚: %s vs %s", b1, b2)
	}
	if _, b := postJSON(a, h, "/api/app/settings/keys/publish-credential/save", `{"platform":"wechat","appId":"wx123","appSecret":"s3"}`); !strings.Contains(b, "ok") {
		t.Fatalf("wechat save: %s", b)
	}
	// wechat test 批4已接真换 token：测试内存里 secret 无法按生产口径解密时应业务失败而非假成功。
	if code, b := postJSON(a, h, "/api/app/settings/keys/publish-credential/test", `{"platform":"wechat"}`); code != 200 || strings.Contains(b, `"ok":true`) {
		t.Fatalf("wechat test 不应假成功: %d %s", code, b)
	}
	_ = mem
}

func TestBotsSaveSecrets(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	if _, b := postJSON(a, h, "/api/app/settings/bots/save", `{"provider":"feishu","botMode":"webhook","label":"盯话题","webhookUrl":"https://evil.example.com/hook"}`); !strings.Contains(b, `"ok":false`) {
		t.Fatalf("飞书官域应拦: %s", b)
	}
	if _, b := postJSON(a, h, "/api/app/settings/bots/save", `{"provider":"feishu","botMode":"webhook","label":"盯话题","webhookUrl":"https://open.feishu.cn/open-apis/bot/v2/hook/abc","signSecret":"sec","allowCommands":["chat"],"pushEvents":["hot_ready"]}`); !strings.Contains(b, `"ok":true`) {
		t.Fatalf("bot save %s", b)
	}
	if len(mem.BotIntegrations) != 1 {
		t.Fatalf("bots=%v", mem.BotIntegrations)
	}
	bot := mem.BotIntegrations[0]
	if bot.SecretsEnc == "" {
		t.Fatalf("secret 应加密存")
	}
	if strings.Contains(bot.AllowCommands, `"help"`) == false || !strings.Contains(bot.AllowCommands, `"chat"`) {
		t.Fatalf("allowCommands 应补 help: %s", bot.AllowCommands)
	}
	_, b := postJSON(a, h, "/api/app/settings/bots/save", `{"id":"`+bot.ID+`","provider":"feishu","botMode":"webhook","label":"盯话题","webhookUrl":"https://open.feishu.cn/open-apis/bot/v2/hook/abc"}`)
	if !strings.Contains(b, `"ok":true`) {
		t.Fatalf("bot update %s", b)
	}
	dec := a.readBotSecretsMap(mem.BotIntegrations[0].SecretsEnc)
	if dec["signSecret"] != "sec" {
		t.Fatalf("留空应保旧 signSecret: %v", dec)
	}
	if _, b := postJSON(a, h, "/api/app/settings/bots/toggle", `{"id":"`+bot.ID+`","enabled":false}`); !strings.Contains(b, `"ok":true`) {
		t.Fatalf("toggle %s", b)
	}
	if _, b := postJSON(a, h, "/api/app/settings/bots/set-agent", `{"id":"`+bot.ID+`","templateId":"不存在"}`); !strings.Contains(b, `"ok":false`) {
		t.Fatalf("set-agent 应拒不存在模板: %s", b)
	}
	if _, b := postJSON(a, h, "/api/app/settings/bots/delete", `{"id":"`+bot.ID+`"}`); !strings.Contains(b, `"ok":true`) {
		t.Fatalf("delete %s", b)
	}
}

func TestSettingsShellDetectAndAccount(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	if _, b := postJSON(a, h, "/api/app/settings/shell/save", `{"enabled":true,"allow":"/usr/bin/ls","root":"/tmp"}`); !strings.Contains(b, `"ok":false`) {
		t.Fatalf("带路径命令名应拒: %s", b)
	}
	if _, b := postJSON(a, h, "/api/app/settings/shell/save", `{"enabled":true,"allow":"git","root":"/tmp","timeoutSec":"99999"}`); !strings.Contains(b, `"ok":true`) {
		t.Fatalf("shell save %s", b)
	}
	if _, b := postJSON(a, h, "/api/app/settings/shell/detect-cdp", `{}`); !strings.Contains(b, "没找到") {
		t.Fatalf("无浏览器应文案: %s", b)
	}
	_, b := postJSON(a, h, "/api/app/settings/account/oa-bind-code", `{}`)
	var o map[string]any
	_ = json.Unmarshal([]byte(b), &o)
	code6, _ := o["code"].(string)
	if len(code6) != 6 {
		t.Fatalf("OA 码: %s", b)
	}
	mem.Codes = append(mem.Codes, store.MemCode{ID: "code1", Phone: "13800138000", Code: "123456", Purpose: "bind_phone", ExpiresAt: time.Now().Add(10 * time.Minute)})
	if _, b := postJSON(a, h, "/api/app/settings/account/bind-phone", `{"phone":"13800138000","code":"000000"}`); !strings.Contains(b, "验证码不正确") {
		t.Fatalf("码错文案: %s", b)
	}
	if mem.MemberPhones == nil {
		mem.MemberPhones = map[string]string{}
	}
	mem.MemberPhones["m1"] = "13800138000"
	if _, b := postJSON(a, h, "/api/app/settings/account/unbind-phone", `{}`); !strings.Contains(b, "至少要保留一种登录方式") {
		t.Fatalf("保留一种登录方式应拒: %s", b)
	}
}

func TestSettingsBotAibotDedup(t *testing.T) {
	a, mem := testApp(t)
	h := webSession(mem, "owner")
	body := `{"provider":"wecom_aibot","label":"小助手","appId":"wxaibot_BOT123","appSecret":"shh"}`
	if _, b := postJSON(a, h, "/api/app/settings/bots/save", body); !strings.Contains(b, `"ok":true`) {
		t.Fatalf("aibot save %s", b)
	}
	if _, b := postJSON(a, h, "/api/app/settings/bots/save", body); !strings.Contains(b, "只能有一条") {
		t.Fatalf("BotID 重复应拦: %s", b)
	}
}
