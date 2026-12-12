package api

// 本文件由 TS 常量原样提取（lib/browser/local-collect.ts 与 lib/browser/local.ts），与 TS 逐字一致；勿手改，TS 改版时重新提取。

const ChromeShim = `(() => {
  const g = globalThis;
  g.chrome = g.chrome || {};
  const c = g.chrome;
  c.runtime = c.runtime || {};
  c.runtime.onMessage = c.runtime.onMessage || { addListener() {} };
  c.runtime.sendMessage = c.runtime.sendMessage || (() => Promise.resolve(null));
  c.runtime.lastError = c.runtime.lastError || undefined;
  c.storage = c.storage || {};
  c.storage.sync = c.storage.sync || { get: () => Promise.resolve({}) };
  c.storage.local = c.storage.local || { get: () => Promise.resolve({}) };
  // common.js 顶层订阅规则包变更（__beaconRuleSelectorsSync 的缓存刷新），垫片得有这个监听口
  c.storage.onChanged = c.storage.onChanged || { addListener() {} };
})();`

const CollectFn = `async ({ deep }) => {
  const parse = globalThis.__beaconParse;
  if (typeof parse !== 'function') return { error: 'parser_missing' };
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  let payload = null;
  for (let i = 0; i < 15; i += 1) {
    try { payload = parse(); } catch (e) { return { error: 'parse_threw: ' + (e && e.message) }; }
    if (payload && payload.handle && payload.posts && payload.posts.length > 0) break;
    await sleep(600);
  }
  // 解析器自己报的错（如 parser_stale：站点改版把锚点拆了）要原样透出，
  // 否则会被下面那句当成「没认出主页」，用户看到的原因与事实不符。
  if (payload && payload.error) return { error: payload.error };
  if (!payload || !payload.handle) return { error: 'no_handle' };
  if (deep && payload.posts && payload.posts.length > 0 && typeof globalThis.__beaconCollectDeep === 'function') {
    const deeper = await globalThis.__beaconCollectDeep(parse);
    if (deeper && deeper.posts && deeper.posts.length >= payload.posts.length) payload = deeper;
  }
  return { payload };
}`

const ReadTextFn = `() => ({
  title: document.title,
  finalUrl: location.href,
  text: ((document.body && document.body.innerText) || '').slice(0, 60000),
})`

const PageReadFn = `() => {
  const seen = new Set();
  const links = [];
  for (const a of document.querySelectorAll('a[href]')) {
    let href = '';
    try { href = new URL(a.getAttribute('href'), location.href).href; } catch { continue; }
    if (!/^https?:/.test(href) || seen.has(href)) continue;
    seen.add(href);
    const text = ((a.innerText || a.textContent || '')).replace(/\\s+/g, ' ').trim().slice(0, 120);
    links.push({ href: href.slice(0, 500), text });
    if (links.length >= 400) break;
  }
  return {
    title: document.title,
    finalUrl: location.href,
    text: ((document.body && document.body.innerText) || '').slice(0, 60000),
    links,
  };
}`

const BackendProbeFn = `() => (typeof globalThis.__beaconBackendProbe === 'function'
  ? globalThis.__beaconBackendProbe(location.href)
  : { known: false, platform: null, login: false, onDataPage: false, routes: [], noRoutes: null })`

const BackendCollectFn = `async () => {
  const parse = globalThis.__beaconParse;
  if (typeof parse !== 'function') return { error: 'parser_missing' };
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  for (let i = 0; i < 12; i += 1) {
    await sleep(1200);
    let payload = null;
    try { payload = parse(); } catch (e) { return { error: 'parse_threw: ' + (e && e.message) }; }
    if (payload && ((payload.posts && payload.posts.length > 0) || payload.dailyStats || payload.audience)) return { payload };
  }
  return { error: 'no_rows' };
}`

const RecipeReadyFn = `(sel) => { if (!sel) return true; try { return !!document.querySelector(sel); } catch { return true; } }`

const LoginWallFn = `() => {
  const url = location.href.toLowerCase();
  if (/\\/(login|signin|sign-in|auth|passport)(\\/|\\?|$)/.test(url)) return { walled: true, kind: 'login', why: '地址是登录页' };
  if (document.querySelector('input[type=password]')) return { walled: true, kind: 'login', why: '页面上有密码输入框' };
  const t = (document.body && document.body.innerText || '').slice(0, 2000);
  if (/(请先登录|登录后查看|需要登录|登录以继续|please log ?in|sign in to continue)/i.test(t)) {
    return { walled: true, kind: 'login', why: '页面提示需要登录' };
  }
  // 【第四条信号：验证码与风控页】
  // 【为什么必须和登录墙归成一类】它们是同一种事：**页面是好的、配方是好的，只是这一次没让我们看**。
  // 不认出来的话，这一页会被当成「一个字段都没取到 = 站点改版了」拿去重学——
  // 而学习器看到的是一张验证码页，于是学出一堆「请输入验证码」的规则存进配方，
  // 之后每次都稳定抓到那句话，且一切看起来正常（有规则、有值、不报错）。
  // 这个项目已经撞过一次真的：公众号对机房 IP 返验证码页。
  if (/\\/(captcha|verify|challenge|robot|seccode)(\\/|\\?|$)/.test(url)) {
    return { walled: true, kind: 'captcha', why: '地址是验证码/风控页' };
  }
  if (/(请完成安全验证|安全验证|滑动验证|拖动滑块|人机验证|请输入验证码|访问过于频繁|操作频繁|请稍后再试|unusual traffic|verify you are (a )?human|are you a robot|rate limit|too many requests)/i.test(t)) {
    return { walled: true, kind: 'captcha', why: '页面要求人机验证或提示访问过于频繁' };
  }
  return { walled: false, kind: '', why: '' };
}`

const LoggedOutFn = `() => {
  const q = (sel) => document.querySelector(sel);
  const t = (document.body && document.body.innerText || '').slice(0, 4000);
  const link = q('a[href*="/login"]') || q('a[href*="/signin"]') || q('a[href*="/sign_in"]')
    || q('a[href*="/i/flow/login"]') || q('a[href*="/accounts/login"]');
  // 【弹层式登录墙，2026-09-04 真机补】小红书的登录墙既不是密码框、也不是 /login 地址、
  // 也没有登录链接——它是盖在内容上的弹层，按钮不是 <a>。只认链接的话整类站点都漏掉，
  // 于是走到「采到 0 条」那条路，报出「这个号可能还没发过内容」——与事实完全不符。
  // 下面这些短语只在「劝你登录/注册」的界面上出现，日常页面不会有。
  const modal = /(扫码登录|扫码注册|手机号登录|验证码登录|新用户注册|立即登录|登录后查看|登录查看更多|登录小红书|登录后可查看|请登录|去登录|注册／登录|登录／注册)/.test(t);
  let btn = false;
  for (const b of document.querySelectorAll('button,[role="button"]')) {
    const s = (b.textContent || '').trim();
    if (s.length <= 12 && /^(登录|注册|立即登录|去登录|Log ?in|Sign ?in|Sign ?up)$/i.test(s)) { btn = true; break; }
  }
  if (modal) return { loggedOut: true, why: '页面弹出了登录/注册界面，内容看不到' };
  if (!link && !btn) return { loggedOut: false, why: '' };
  // 只有链接/按钮时再要一个文字信号——避免页脚一个登录链接就误判
  const asks = /(登录|登入|注册|sign ?in|sign ?up|log ?in|create account)/i.test(t);
  return asks ? { loggedOut: true, why: '页面上只有登录/注册入口，看不到内容' } : { loggedOut: false, why: '' };
}`
