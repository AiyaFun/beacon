package api

// SPA 双语机制（轮25）：与 TS lib/i18n 完全同口径——
// cookie 名 beacon_lang（normalizeLang：trim+小写、startsWith en→en、其余→zh、空→zh 默认）；
// 无 cookie 时按 Accept-Language 首项（startsWith en→en）判定，再回默认 zh（getServerLang）；
// 切换写 cookie beacon_lang=<lang>;path=/;max-age=31536000;SameSite=Lax 并镜像 localStorage beacon.lang（context.tsx setLang）；
// 字典缺键回退中文原文（zh 为默认与源语言）。

import (
	"net/http"
	"strings"
)

// normalizeLangGo 对位 TS normalizeLang。
func normalizeLangGo(raw string) string {
	if raw == "" {
		return "zh"
	}
	lower := strings.ToLower(strings.TrimSpace(raw))
	if strings.HasPrefix(lower, "en") {
		return "en"
	}
	return "zh"
}

// resolveLang 对位 getServerLang：cookie 优先 → Accept-Language 首项 → 默认 zh。
func resolveLang(r *http.Request) string {
	if c, err := r.Cookie("beacon_lang"); err == nil && c.Value != "" {
		return normalizeLangGo(c.Value)
	}
	al := r.Header.Get("Accept-Language")
	if al != "" {
		first := strings.TrimSpace(strings.Split(al, ",")[0])
		if strings.HasPrefix(strings.ToLower(first), "en") {
			return "en"
		}
	}
	return "zh"
}

// serveSPA 出 SPA 壳并注入服务端判定语言（消除首帧闪烁，同 TS SSR initialLang）：
// 置 window.__LANG__ 并同步 <html lang>。
func serveSPA(w http.ResponseWriter, r *http.Request, html string) {
	lang := resolveLang(r)
	out := html
	if lang == "en" {
		out = strings.Replace(out, `<html lang="zh-CN">`, `<html lang="en">`, 1)
	}
	inject := `<script>window.__LANG__="` + lang + `";</script>`
	out = strings.Replace(out, "</head>", inject+"</head>", 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(out))
}

// spaI18nSnippet 六域 SPA 共用的客户端语言运行时（逐字注入各单文件页）：
// 语言来源 window.__LANG__（服务端）→ cookie → navigator.language；T() 缺键回中文；
// applyI18n 以 MutationObserver 对文本节点与 placeholder 做 zh→en 精确替换（动态渲染同覆盖），
// setLang 与 TS setLang 同写 cookie + localStorage 后整页重载（回 zh 不残留英文）。
const spaI18nSnippet = `<script>
const LANG=(window.__LANG__||(()=>{const m=document.cookie.match(/(?:^|; )beacon_lang=([^;]*)/);if(m)return decodeURIComponent(m[1]);const n=(navigator.language||'').toLowerCase();return n.startsWith('en')?'en':'zh';})()).toString().trim().toLowerCase().startsWith('en')?'en':'zh';
function setLang(l){document.cookie='beacon_lang='+l+';path=/;max-age=31536000;SameSite=Lax';try{localStorage.setItem('beacon.lang',l)}catch(e){}location.reload();}
const EN_DICT=window.__EN_DICT__||{};
function T(s){return LANG==='en'?(EN_DICT[s]??s):s;}
const EN_KEYS=Object.keys(EN_DICT).sort((a,b)=>b.length-a.length);
function applyI18n(root){if(LANG!=='en'||!root)return;const w=document.createTreeWalker(root,NodeFilter.SHOW_TEXT);const ns=[];while(w.nextNode())ns.push(w.currentNode);for(const n of ns){let t=n.nodeValue||'';for(const k of EN_KEYS){if(k&&t.includes(k))t=t.split(k).join(EN_DICT[k]);}if(t!==n.nodeValue)n.nodeValue=t;}root.querySelectorAll&&root.querySelectorAll('[placeholder]').forEach(el=>{const k=(el.getAttribute('placeholder')||'').trim();if(EN_DICT[k])el.setAttribute('placeholder',EN_DICT[k]);});}
document.addEventListener('DOMContentLoaded',()=>{applyI18n(document.body);new MutationObserver(()=>applyI18n(document.body)).observe(document.body,{childList:true,subtree:true,characterData:true});
const sw=document.createElement('div');sw.style.cssText='position:fixed;right:14px;top:10px;z-index:99;display:flex;gap:4px';
sw.innerHTML='<button class="btn" onclick="setLang(\'zh\')">中文</button><button class="btn" onclick="setLang(\'en\')">EN</button>';
document.body.appendChild(sw);});
</script>`
