package api

// images/library/material 三页（轮10）。
// images：生图闸门与 studio 同口径（imageConfiguredFor），无渠道如实回未配置、不假生成；
// 生成动作（actRunFreeImages）与封面链路走既有 studio 端点，本页只做自由出图入口标注——
// 实际出图 POST 仍经服务端渠道闸门，SPA 不接生成按钮防误触真渠道。
// library：剪藏只读（护栏：仅供分析、勿直接复用文字，与 TS 同标注）。
// material：素材全字段 + 会话写面（增/改/删，校验同 actions.ts）。

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"

	"iyunci.cn/beacon/internal/httpx"
	"iyunci.cn/beacon/internal/store"
)

func (a *App) mediaPagesStore(w http.ResponseWriter) (store.MediaPagesStore, bool) {
	ss, ok := a.Store.(store.MediaPagesStore)
	if !ok {
		notMigrated(w, "media pages store")
		return nil, false
	}
	return ss, true
}

// imageSourceFor 与 imageConfiguredFor 同源：env 平台配置→platform，租户 doubao 路由→byok。
func (a *App) imageSourceFor(ctx context.Context, tenantID string) (bool, string) {
	if os.Getenv("BEACON_IMAGE_LLM_MODEL") != "" && (os.Getenv("BEACON_IMAGE_LLM_API_KEY") != "" || os.Getenv("BEACON_DEFAULT_LLM_API_KEY") != "") {
		return true, "platform"
	}
	ss, ok := a.Store.(interface {
		ProvidersForLLM(context.Context, string) ([]store.KeysProvider, error)
	})
	if !ok {
		return false, ""
	}
	rows, err := ss.ProvidersForLLM(ctx, tenantID)
	if err != nil {
		return false, ""
	}
	for _, p := range rows {
		if parseRouting(p.Routing)["image"] == p.ID && p.Vendor == "doubao" {
			return true, "byok"
		}
	}
	return false, ""
}

var coverStyles = []struct{ Key, Name, Hint string }{
	{"warm-knowledge", "温柔知识卡", "暖色柔和渐变、圆角卡片、条理清楚——科普 / 攻略 / 教程 / 育儿"},
	{"minimal-ins", "极简 ins 风", "大面积留白、莫兰迪低饱和、干净治愈——生活 / 好物 / 家居 / 穿搭"},
	{"magazine", "杂志封面", "大字标题、编排考究、时尚刊物感——观点 / 盘点 / 深度 / 个人品牌"},
	{"big-text-bg", "背景大字", "超大字铺满背景、人物在前景压住字——人像出镜、口播、观点输出"},
	{"workplace-clean", "职场干净大字", "白 / 奶黄大字 + 红色虚线或下划线装饰、办公场景——职场 / 效率 / 求职"},
	{"tech-exec", "科技高管风", "深色高级质感、金属光泽、冷静专业——科技 / AI / 金融 / 商业"},
	{"dark-glow", "深色发光", "深底 + 黄色 / 霓虹发光大字，夜晚氛围——干货 / 揭秘 / 数码 / 游戏"},
	{"neon-contrast", "霓虹撞色", "荧光粉绿撞色、Y2K 潮流——潮流 / 娱乐 / 音乐 / 年轻向"},
	{"vibrant-trend", "高饱和潮流", "高饱和撞色大色块、几何涂鸦——穿搭 / 娱乐 / 运动 / 活动预告"},
	{"note-handwrite", "便签手写风", "手写体、便利贴 / 胶带贴纸、亲切随手记——清单 / 心得 / 避坑 / 日常"},
	{"split-tags", "分屏标签", "上图下色块、标签式排版、黄蓝配色——测评 / 对比 / 教程步骤"},
	{"cozy-home", "温馨居家", "暖黄渐变字、椭圆高亮圈、家的场景——家居 / 收纳 / 美食 / 生活方式"},
	{"store-banner", "探店横幅", "门店 / 场景照 + 横向色带标题、地址小字——探店 / 旅行 / 本地生活"},
	{"checklist", "清单编号", "编号清单式排版、大标题 + 3-5 条要点——盘点 / 合集 / 方法论"},
	{"collage-retro", "复古拼贴", "撕纸边、胶带、复古滤镜、拼贴排版——摄影 / 旅行 / 情绪 / 电影"},
	{"sticker-energy", "贴纸能量", "人物抠图贴纸化、闪电星星装饰、粗描边——表情丰富的人像、搞笑、活动"},
}

var coverSpecs = []struct{ Key, Label, Hint string }{
	{"xhs-3-4", "小红书 3:4", "小红书笔记竖版封面"},
	{"shipinhao-6-7", "视频号 6:7", "微信视频号竖版封面"},
	{"douyin-9-16", "抖音 9:16", "抖音 / TikTok 竖版视频封面"},
	{"bilibili-16-10", "B站 16:10", "B站横版视频封面"},
	{"wechat-235-1", "公众号 2.35:1", "公众号头条横版封面"},
	{"wide-16-9", "横版 16:9", "YouTube / X 等横版封面"},
	{"landscape-4-3", "通用横版 4:3", "横版封面"},
	{"square-1-1", "正方形 1:1", "正方形封面"},
}

func mediaView(r store.MediaRec) map[string]any {
	scene := ""
	var meta map[string]any
	if json.Unmarshal([]byte(r.Meta), &meta) == nil && meta != nil {
		if sv, ok := meta["scene"].(string); ok {
			scene = sv
		}
	}
	label := ""
	if r.Label != nil {
		label = *r.Label
	}
	return map[string]any{
		"id": r.ID, "url": "/api/media/" + r.ID, "kind": r.Kind, "label": label, "pinned": r.Pinned,
		"draftId": r.DraftID, "scene": scene, "createdAt": r.CreatedAt,
	}
}

func (a *App) imagesOverview(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	ms, ok := a.mediaPagesStore(w)
	if !ok {
		return
	}
	ctx := r.Context()
	configured, source := a.imageSourceFor(ctx, s.TenantID)
	var library []any
	if ss, ok := a.Store.(store.StudioStore); ok {
		if rows, err := ss.MediaListLibrary(ctx, s.WorkspaceID, s.AccountID); err == nil {
			for _, row := range rows {
				library = append(library, mediaView(row))
			}
		}
	}
	gallery := []any{}
	pinned := 0
	if rows, err := ms.ImagesGenerated(ctx, s.WorkspaceID, 24); err == nil {
		for _, row := range rows {
			if row.Pinned {
				pinned++
			}
			gallery = append(gallery, mediaView(row))
		}
	}
	styles := []any{}
	for _, st := range coverStyles {
		styles = append(styles, map[string]any{"key": st.Key, "label": st.Name, "hint": st.Hint})
	}
	specs := []any{}
	for _, sp := range coverSpecs {
		specs = append(specs, map[string]any{"key": sp.Key, "label": sp.Label, "hint": sp.Hint})
	}
	if library == nil {
		library = []any{}
	}
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "configured": configured, "source": source, "library": library, "gallery": gallery,
		"pinnedCount": pinned, "styles": styles, "specs": specs, "retentionDays": 90,
		"quota": nil, "canWrite": canRole(s.Role, "content.create"),
		"unmigrated": []string{"出图额度 cap/remaining（quota 口径未迁，不假报数字）", "AIGC 标识嵌入（与 Go 封面链路同口径未迁，响应 aigcEmbedded 如实 false）"},
	})
}

func (a *App) imagesPin(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	ss, ok := a.Store.(store.StudioStore)
	if !ok {
		notMigrated(w, "studio store")
		return
	}
	var body struct {
		ID     string `json:"id"`
		Pinned bool   `json:"pinned"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	done, _ := ss.MediaPin(r.Context(), s.WorkspaceID, body.ID, body.Pinned)
	if !done {
		httpx.JSON(w, 404, map[string]any{"ok": false, "error": "图片不存在"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) imagesDelete(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "content.create") {
		return
	}
	ss, ok := a.Store.(store.StudioStore)
	if !ok {
		notMigrated(w, "studio store")
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	done, _ := ss.MediaDelete(r.Context(), s.WorkspaceID, body.ID)
	if !done {
		httpx.JSON(w, 404, map[string]any{"ok": false, "error": "图片不存在"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) libraryOverview(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	ms, ok := a.mediaPagesStore(w)
	if !ok {
		return
	}
	ctx := r.Context()
	clips, _ := ms.LibraryClips(ctx, s.WorkspaceID, s.AccountID)
	items := []any{}
	for _, c := range clips {
		var points any = []any{}
		var pv []string
		if json.Unmarshal([]byte(c.Points), &pv) == nil && pv != nil {
			points = pv
		}
		excerpt := ""
		chars := 0
		if c.Content != nil {
			chars = len([]rune(*c.Content))
			rn := []rune(*c.Content)
			if len(rn) > 300 {
				rn = rn[:300]
			}
			excerpt = string(rn)
		}
		items = append(items, map[string]any{
			"id": c.ID, "title": c.Title, "url": c.URL, "author": c.Author, "platform": c.Platform,
			"note": c.Note, "summary": c.Summary, "points": points, "analysis": c.Analysis,
			"excerpt": excerpt, "chars": chars, "state": c.State, "createdAt": c.CreatedAt,
		})
	}
	ark, _ := ms.ArkChannelCount(ctx, s.TenantID)
	httpx.JSON(w, 200, map[string]any{
		"ok": true, "items": items, "hasArkChannel": ark > 0,
		"guardrail":    "剪藏存的是他人作品正文：仅供分析，勿直接复用文字；不进入生成语料池。",
		"unmigrated":   []string{"竞对拆解 rival 模式与读者提问结合未迁"},
		"migratedNote": "视频拆解已迁（轮18）：POST /api/video/analyze 直链/上传走方舟 BYOK（无渠道如实闸门）、插件 /api/ingest/analyze 封面/文案档、报告代码渲染落资讯库（source=clip、通道标签）；cover 档视觉渠道走 BEACON_VISION_LLM_* env；ChatGPT 订阅看图已组装（轮20-3：令牌信封解密/刷新、Codex Responses input_image、byok 记账，假服务器合成验证，未碰真实订阅令牌；信封读不出如实报重新登录）；方舟大文件 file_id 通道未迁（>50MB 仍提示压缩/直链，轮19-3 写前置）",
	})
}

var materialTypes = map[string]bool{"experience": true, "case": true, "opinion": true, "catchphrase": true, "sample": true}

var materialTypeLabels = map[string]string{
	"experience": "经历", "case": "案例", "opinion": "观点", "catchphrase": "口头禅", "sample": "文风样本",
}

func cleanTags(tags []string) []string {
	out := []string{}
	for _, t := range tags {
		t = strings.TrimSpace(t)
		if len([]rune(t)) > 20 {
			t = string([]rune(t)[:20])
		}
		if t != "" {
			out = append(out, t)
		}
		if len(out) >= 5 {
			break
		}
	}
	return out
}

func (a *App) materialOverview(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	ms, ok := a.mediaPagesStore(w)
	if !ok {
		return
	}
	rows, _ := ms.MaterialsFull(r.Context(), s.AccountID)
	items := []any{}
	counts := map[string]int{}
	for _, mt := range rows {
		counts[mt.Type]++
		var tags any = []any{}
		var tv []string
		if json.Unmarshal([]byte(mt.Tags), &tv) == nil && tv != nil {
			tags = tv
		}
		items = append(items, map[string]any{"id": mt.ID, "type": mt.Type, "typeLabel": materialTypeLabels[mt.Type], "content": mt.Content, "tags": tags, "createdAt": mt.CreatedAt})
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "items": items, "counts": counts, "canEdit": canRole(s.Role, "persona.edit")})
}

func (a *App) materialCreate(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "persona.edit") {
		return
	}
	ms, ok := a.mediaPagesStore(w)
	if !ok {
		return
	}
	var body struct {
		Type    string   `json:"type"`
		Content string   `json:"content"`
		Tags    []string `json:"tags"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	clean := strings.TrimSpace(body.Content)
	if len([]rune(clean)) > 2000 {
		clean = string([]rune(clean)[:2000])
	}
	if len([]rune(clean)) < 4 {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "内容至少 4 个字"})
		return
	}
	if !materialTypes[body.Type] {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "类型无效"})
		return
	}
	if n, _ := ms.MaterialCount(r.Context(), s.AccountID); n >= 100 {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "素材上限 100 条，请删除旧素材后再添加"})
		return
	}
	tagsJSON, _ := json.Marshal(cleanTags(body.Tags))
	id, err := ms.MaterialCreate(r.Context(), s.AccountID, body.Type, clean, string(tagsJSON))
	if err != nil {
		httpx.JSON(w, 500, map[string]any{"ok": false, "error": "添加失败"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true, "id": id})
}

func (a *App) materialUpdate(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "persona.edit") {
		return
	}
	ms, ok := a.mediaPagesStore(w)
	if !ok {
		return
	}
	var body struct {
		ID      string   `json:"id"`
		Content string   `json:"content"`
		Tags    []string `json:"tags"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	clean := strings.TrimSpace(body.Content)
	if len([]rune(clean)) > 2000 {
		clean = string([]rune(clean)[:2000])
	}
	if len([]rune(clean)) < 4 {
		httpx.JSON(w, 400, map[string]any{"ok": false, "error": "内容至少 4 个字"})
		return
	}
	tagsJSON, _ := json.Marshal(cleanTags(body.Tags))
	done, _ := ms.MaterialUpdate(r.Context(), s.AccountID, body.ID, clean, string(tagsJSON))
	if !done {
		httpx.JSON(w, 404, map[string]any{"ok": false, "error": "素材不存在"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}

func (a *App) materialDelete(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	s, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if !a.requireAction(w, s, "persona.edit") {
		return
	}
	ms, ok := a.mediaPagesStore(w)
	if !ok {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	done, _ := ms.MaterialDelete(r.Context(), s.AccountID, body.ID)
	if !done {
		httpx.JSON(w, 404, map[string]any{"ok": false, "error": "素材不存在"})
		return
	}
	httpx.JSON(w, 200, map[string]any{"ok": true})
}
