package api

// 一键体检逐条明细（轮6，对位 TS lib/settings/connectivity.ts checkTenantConnections）：
// 分组 rows（model/image/publish/bot/ingest/vector）+ state(ok/warn/fail/idle) + detail + fix。
// 硬口径同 TS：不发测试消息、不真出图、不改配置；只换 token 与读本地状态。
// 纯 Webhook 机器人如实 warn「测不了」，不假装绿灯。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/bot"
	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/secrets"
	"iyunci.cn/beacon/internal/store"
)

type checkRow struct {
	Group  string `json:"group"`
	Name   string `json:"name"`
	State  string `json:"state"`
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
}

var nonChatModelRe = regexp.MustCompile(`(?i)seedream|seededit|seedance|image|vision-?gen|即梦|-i2v|-t2v`)

func parseRouting(s string) map[string]string {
	out := map[string]string{}
	if s != "" {
		_ = json.Unmarshal([]byte(s), &out)
	}
	return out
}

// checkBotTokenOverride 供测试注入假 provider（生产 nil → 真换 token，平台侧无痕）。
var checkBotTokenOverride func(ctx context.Context, provider, id, secret string) (bool, string)

func (a *App) exchangeBotToken(ctx context.Context, provider, id, secret string) (bool, string) {
	if checkBotTokenOverride != nil {
		return checkBotTokenOverride(ctx, provider, id, secret)
	}
	switch provider {
	case "feishu":
		tok, e := bot.NewFeishuClient("", nil).TenantAccessToken(ctx, id, secret)
		return tok != "", e
	case "dingtalk":
		tok, e := bot.NewDingtalkClient("", "", nil).AccessToken(ctx, id, secret)
		return tok != "", e
	case "wecom":
		tok, e := bot.NewWecomClient("", nil).AccessToken(ctx, id, secret)
		return tok != "", e
	}
	return false, "不支持的机器人类型"
}

func (a *App) settingsCheckAll(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "byok.manage") {
		return
	}
	ss, ok := a.settingsStore(w)
	if !ok {
		return
	}
	ctx := r.Context()
	providers, _ := ss.ProvidersForLLM(ctx, s.TenantID)
	rows := []checkRow{}

	// ── 模型渠道：逐条真 ping（极少量 token，与 TS 同口径）──
	results := []map[string]any{}
	passed := 0
	if len(providers) == 0 {
		rows = append(rows, checkRow{Group: "model", Name: "模型渠道", State: "idle",
			Detail: "没有配置自己的 Key，AI 功能走平台默认渠道或示例内容", Fix: "在下方「模型渠道」添加一条，用你自己的模型账号"})
	}
	for _, row := range providers {
		pass, detail, ms := a.pingProvider(ctx, row)
		if pass {
			passed++
		}
		results = append(results, map[string]any{"providerId": row.ID, "label": row.Label, "ok": pass, "latencyMs": ms, "detail": detail})
		routing := parseRouting(row.Routing)
		nonChat := routing["image"] == row.ID || routing["video"] == row.ID || nonChatModelRe.MatchString(row.Model)
		st := "fail"
		if pass {
			st = "ok"
			if nonChat {
				st = "warn"
			}
		}
		cr := checkRow{Group: "model", Name: "模型渠道 · " + row.Label, State: st, Detail: detail}
		if !pass {
			cr.Fix = "检查 Key 是否有效、模型名是否拼对、账号是否欠费"
		}
		rows = append(rows, cr)
	}

	// ── 生图：只看配没配得上，不真出图 ──
	misrouted, imgOK, imgSrc := "", false, ""
	for _, p := range providers {
		if parseRouting(p.Routing)["image"] == p.ID {
			if p.Vendor != "doubao" {
				misrouted = p.Label
			} else {
				imgOK, imgSrc = true, "byok"
			}
		}
	}
	if os.Getenv("BEACON_IMAGE_LLM_MODEL") != "" && (os.Getenv("BEACON_IMAGE_LLM_API_KEY") != "" || os.Getenv("BEACON_DEFAULT_LLM_API_KEY") != "") {
		imgOK, imgSrc = true, "platform"
	}
	switch {
	case misrouted != "":
		rows = append(rows, checkRow{Group: "image", Name: "生图渠道", State: "fail",
			Detail: "平台把「封面生图」指到了「" + misrouted + "」，但生图只能走火山方舟（即梦）", Fix: "让平台管理员把「封面生图」改指到一条火山方舟渠道"})
	case imgOK:
		src := "用平台渠道，走平台额度"
		if imgSrc == "byok" {
			src = "用你自己的方舟 Key"
		}
		rows = append(rows, checkRow{Group: "image", Name: "生图渠道", State: "warn", Detail: "已就绪（" + src + "）· 检测不真出图，避免产生费用"})
	default:
		rows = append(rows, checkRow{Group: "image", Name: "生图渠道", State: "idle",
			Detail: "没有可用的生图渠道，封面与配图无法生成", Fix: "加一条「火山引擎 豆包」渠道即可（同一把方舟 Key 文本/生图通用）"})
	}

	// ── 公众号发布凭证：换一次 access_token（平台侧无痕）──
	rs, _ := a.Store.(store.SettingsReadStore)
	cred, _ := ss.PublishCredGet(ctx, s.AccountID, "wechat")
	if cred == nil {
		rows = append(rows, checkRow{Group: "publish", Name: "公众号发布通道", State: "idle", Detail: "未配置，公众号只能手动发布"})
	} else if okTok, detail := a.wxTokenCheck(ctx, cred); okTok {
		rows = append(rows, checkRow{Group: "publish", Name: "公众号发布通道", State: "ok", Detail: "凭证有效，可直发草稿箱"})
	} else {
		rows = append(rows, checkRow{Group: "publish", Name: "公众号发布通道", State: "fail", Detail: detail,
			Fix: "多半是服务器 IP 不在公众号后台的白名单里，或 AppSecret 重置过"})
	}

	// ── 机器人：只换 token，不发消息 ──
	if rs != nil {
		bots, _ := rs.BotsListByWorkspace(ctx, s.WorkspaceID)
		if len(bots) == 0 {
			rows = append(rows, checkRow{Group: "bot", Name: "机器人", State: "idle", Detail: "未配置"})
		}
		for _, b := range bots {
			rows = append(rows, a.checkBotRow(ctx, b))
		}
		// ── 采集令牌：本地判定 ──
		toks, _ := rs.IngestTokensList(ctx, s.WorkspaceID)
		active := 0
		for _, tk := range toks {
			if !tk.Revoked {
				active++
			}
		}
		cr := checkRow{Group: "ingest", Name: "插件采集令牌", State: "idle", Detail: "还没签发令牌，插件无法回传数据", Fix: "在下方「插件采集令牌」签发一枚，填进插件设置"}
		if active > 0 {
			cr = checkRow{Group: "ingest", Name: "插件采集令牌", State: "ok", Detail: itoa(active) + " 枚生效中"}
		}
		rows = append(rows, cr)
	}

	// ── 语义向量：读实况 ──
	if os.Getenv("BEACON_EMBED_API_KEY") == "" {
		rows = append(rows, checkRow{Group: "vector", Name: "语义向量", State: "warn",
			Detail: "未配嵌入模型，记忆召回与话题聚类按字面相似度近似", Fix: "配置嵌入模型后召回质量会明显变好（服务端 env）"})
	} else {
		rows = append(rows, checkRow{Group: "vector", Name: "语义向量", State: "ok", Detail: "真实嵌入模型：" + os.Getenv("BEACON_EMBED_MODEL")})
	}

	httpx.JSON(w, 200, map[string]any{
		"ok": true, "total": len(providers), "passed": passed, "results": results,
		"report": map[string]any{"rows": rows, "ranAt": time.Now().UTC().Format(time.RFC3339)},
	})
}

// wxTokenCheck 与单独「测试发布凭证」同口径：解密 TokenEnc 里的 secret 真换 token。
func (a *App) wxTokenCheck(ctx context.Context, cred *store.PublishCred) (bool, string) {
	if cred.TokenEnc == nil || *cred.TokenEnc == "" {
		return false, "还没配置微信凭证"
	}
	secret, err := secrets.Decrypt(*cred.TokenEnc, a.Cfg.MasterKey, a.Cfg.IsProd())
	if err != nil || secret == "" {
		return false, "凭证无法解密（BEACON_MASTER_KEY）"
	}
	base := wechatTokenBaseOverride
	if base == "" {
		base = "https://api.weixin.qq.com"
	}
	req, err := http.NewRequestWithContext(ctx, "GET", base+"/cgi-bin/token?grant_type=client_credential&appid="+url.QueryEscape(cred.AppID)+"&secret="+url.QueryEscape(secret), nil)
	if err != nil {
		return false, "微信换 token 失败：请求构造失败"
	}
	cli := &http.Client{Timeout: 15 * time.Second}
	resp, err := cli.Do(req)
	if err != nil {
		return false, "微信换 token 失败：网络错误"
	}
	defer resp.Body.Close()
	var v struct {
		AccessToken string `json:"access_token"`
		ErrCode     int    `json:"errcode"`
		ErrMsg      string `json:"errmsg"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&v)
	if v.AccessToken == "" {
		return false, "微信换 token 失败：" + itoa(v.ErrCode) + " " + v.ErrMsg
	}
	return true, ""
}

func (a *App) checkBotRow(ctx context.Context, b store.BotRec) checkRow {
	name := "机器人 · " + b.Label
	if !b.Enabled {
		return checkRow{Group: "bot", Name: name, State: "idle", Detail: "已停用"}
	}
	secs := a.readBotSecretsMap(b.SecretsEnc)
	get := func(k string) string { v, _ := secs[k].(string); return v }
	inbound := ""
	if b.InboundKey != nil {
		inbound = *b.InboundKey
	}
	switch b.Provider {
	case "feishu", "dingtalk":
		appID := firstNonEmpty(get("appId"), inbound)
		if appID != "" && get("appSecret") != "" {
			if okTok, e := a.exchangeBotToken(ctx, b.Provider, appID, get("appSecret")); okTok {
				return checkRow{Group: "bot", Name: name, State: "ok", Detail: "自建应用凭据有效"}
			} else {
				return checkRow{Group: "bot", Name: name, State: "fail", Detail: firstNonEmpty(e, "换取 token 失败"), Fix: "核对 App ID / App Secret"}
			}
		}
	case "wecom":
		if get("corpId") != "" && get("appSecret") != "" {
			if okTok, e := a.exchangeBotToken(ctx, "wecom", get("corpId"), get("appSecret")); okTok {
				return checkRow{Group: "bot", Name: name, State: "ok", Detail: "自建应用凭据有效"}
			} else {
				return checkRow{Group: "bot", Name: name, State: "fail", Detail: firstNonEmpty(e, "换取 token 失败"), Fix: "核对 CorpID / Secret"}
			}
		}
	case "wecom_aibot":
		if get("botId") == "" && get("aibotId") == "" || (get("secret") == "" && get("aibotSecret") == "") {
			return checkRow{Group: "bot", Name: name, State: "fail", Detail: "缺 BotID 或 Secret", Fix: "到企微管理后台「智能机器人 → API 模式 → 长连接」复制"}
		}
		// 长连接跑在 worker 进程，API 进程看不到实时状态：如实说明（同 TS 跨进程口径）。
		return checkRow{Group: "bot", Name: name, State: "idle", Detail: "连接在 worker 进程里；这里看不到实时状态，看渠道卡上的「最近收到」与错误"}
	}
	if b.WebhookURL != nil && strings.TrimSpace(*b.WebhookURL) != "" {
		return checkRow{Group: "bot", Name: name, State: "warn", Detail: "Webhook 模式无法静默检测（验证它只能真发一条消息）", Fix: "用这一条上的「测试发送」按钮，会往群里发一条测试消息"}
	}
	return checkRow{Group: "bot", Name: name, State: "fail", Detail: "既没有 Webhook 地址，也没有自建应用凭据"}
}
