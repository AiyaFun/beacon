/**
 * 零 Playwright 的本机 Chrome CDP 直连驱动（借鉴 mdldm-maitian 的 chrome-shim 思路）。
 *
 * 为什么需要它：
 * - 本地发布器原来强制 `npm i -D playwright && npx playwright install chromium`（数百 MB）；
 * - Node 20.17+ / 22+ 原生内置 `WebSocket` 和 `fetch`，直接连本机已安装的 Chrome 调试端口即可完成
 *   建页、导航、执行脚本、填表、插入文本、关页，零第三方依赖；
 * - 内置 `Page.javascriptDialogOpening` 自动放行（「离开此网站？」弹窗不再卡死自动化）；
 * - 校验 `webSocketDebuggerUrl` 严格限定本机回环地址与预期端口，防 SSRF / 调试端口劫持。
 */
import fs from 'node:fs';
import path from 'node:path';
import { spawn } from 'node:child_process';
import { findChrome } from './launch';

const sleep = (ms: number) => new Promise<void>((r) => setTimeout(r, ms));

const LOOPBACK_HOSTS = new Set(['127.0.0.1', 'localhost', '[::1]']);

/**
 * 校验 Chrome `/json/version` 返回的 WebSocket 调试地址。
 * 必须为 ws://127.0.0.1:<port>/devtools/browser/...（禁止外网、禁止凭据、禁止跨端口）。
 */
export function validateWsDebuggerUrl(rawUrl: string, expectedPort: number): URL {
  let u: URL;
  try {
    u = new URL(rawUrl);
  } catch {
    throw new Error('专用 Chrome 返回了无法解析的调试地址');
  }
  if (
    u.protocol !== 'ws:' ||
    !LOOPBACK_HOSTS.has(u.hostname) ||
    Number(u.port) !== expectedPort ||
    u.username ||
    u.password ||
    !u.pathname.startsWith('/devtools/browser/')
  ) {
    throw new Error(`专用 Chrome 返回了无效的本地调试地址：${rawUrl}`);
  }
  return u;
}

export interface CdpPageLike {
  goto(url: string, opts?: { waitUntil?: string; timeout?: number }): Promise<void>;
  waitForTimeout(ms: number): Promise<void>;
  url(): string;
  evaluate<T = any>(fnOrExpr: string, arg?: unknown): Promise<T>;
  fill(selector: string, value: string): Promise<void>;
  click(selector: string): Promise<void>;
  keyboard: {
    insertText(text: string): Promise<void>;
  };
  close(): Promise<void>;
}

export interface CdpBrowserLike {
  newPage(): Promise<CdpPageLike>;
  adoptTargets(re: RegExp): Promise<CdpPageLike[]>;
  close(): Promise<void>;
}

type PendingCall = {
  resolve: (v: any) => void;
  reject: (e: Error) => void;
  timer: ReturnType<typeof setTimeout>;
};

export interface LaunchCdpOptions {
  profileDir: string;
  port?: number;
  chromeBin?: string;
  commandTimeoutMs?: number;
}

/**
 * 启动或复用本机专用 Chrome，并建立 CDP WebSocket 连接。
 */
export async function launchCdpBrowser(opts: LaunchCdpOptions): Promise<CdpBrowserLike> {
  if (typeof globalThis.WebSocket !== 'function') {
    throw new Error('当前 Node 版本不支持原生 WebSocket（需要 Node 22+），请升级 Node 或设 BEACON_PUBLISHER_DRIVER=playwright');
  }
  const port = opts.port ?? 9334;
  const profileDir = path.resolve(opts.profileDir);
  const cmdTimeoutMs = opts.commandTimeoutMs ?? 120_000;

  const fetchVersion = async () => {
    const res = await fetch(`http://127.0.0.1:${port}/json/version`, {
      signal: AbortSignal.timeout(2_000),
      redirect: 'error',
    });
    if (!res.ok) throw new Error(`CDP /json/version HTTP ${res.status}`);
    return (await res.json()) as { webSocketDebuggerUrl?: string; Browser?: string };
  };

  let ver: { webSocketDebuggerUrl?: string; Browser?: string } | null = null;
  try {
    ver = await fetchVersion();
  } catch {
    const bin = opts.chromeBin || findChrome();
    if (!bin) {
      throw new Error('本机未找到 Google Chrome，请先安装 Chrome 或设 BEACON_PUBLISHER_DRIVER=playwright');
    }
    fs.mkdirSync(profileDir, { recursive: true });
    const args = [
      `--user-data-dir=${profileDir}`,
      `--remote-debugging-port=${port}`,
      '--remote-debugging-address=127.0.0.1',
      '--no-first-run',
      '--no-default-browser-check',
      '--disable-backgrounding-occluded-windows',
      '--disable-renderer-backgrounding',
      '--disable-background-timer-throttling',
      '--window-size=1440,900',
    ];
    let spawnErr: Error | null = null;
    const proc = spawn(bin, args, { detached: true, stdio: 'ignore' });
    proc.on('error', (e) => {
      spawnErr = e;
    });
    proc.unref();
    for (let i = 0; i < 30; i++) {
      await sleep(500);
      if (spawnErr) throw new Error(`专用 Chrome 启动失败：${(spawnErr as Error).message}`);
      try {
        ver = await fetchVersion();
        break;
      } catch {
        if (i === 29) throw new Error(`专用 Chrome 未在预期时间内监听端口 ${port}`);
      }
    }
  }

  if (!ver?.webSocketDebuggerUrl) {
    throw new Error('专用 Chrome 未返回 webSocketDebuggerUrl');
  }
  const endpoint = validateWsDebuggerUrl(ver.webSocketDebuggerUrl, port);
  const ws = new WebSocket(endpoint);
  await new Promise<void>((resolve, reject) => {
    ws.onopen = () => resolve();
    ws.onerror = () => reject(new Error(`连不上专用 Chrome 调试端口 ${port}`));
  });

  let seq = 0;
  const pending = new Map<number, PendingCall>();

  const send = (method: string, params: Record<string, unknown> = {}, sessionId?: string): Promise<any> =>
    new Promise((resolve, reject) => {
      const id = ++seq;
      const timer = setTimeout(() => {
        if (pending.has(id)) {
          pending.delete(id);
          reject(new Error(`CDP ${method} 超时`));
        }
      }, cmdTimeoutMs);
      if (typeof timer.unref === 'function') timer.unref();
      pending.set(id, { resolve, reject, timer });
      try {
        ws.send(JSON.stringify({ id, method, params, ...(sessionId ? { sessionId } : {}) }));
      } catch (e) {
        clearTimeout(timer);
        pending.delete(id);
        reject(e as Error);
      }
    });

  ws.onmessage = (ev) => {
    let msg: any;
    try {
      msg = JSON.parse(String(ev.data));
    } catch {
      return;
    }
    if (msg.id && pending.has(msg.id)) {
      const p = pending.get(msg.id)!;
      pending.delete(msg.id);
      clearTimeout(p.timer);
      if (msg.error) p.reject(new Error(msg.error.message || 'CDP error'));
      else p.resolve(msg.result);
      return;
    }
    // 自动放行「离开此网站？」等原生弹窗，防止页面关闭或跳转被卡死
    if (msg.method === 'Page.javascriptDialogOpening' && msg.sessionId) {
      send('Page.handleJavaScriptDialog', { accept: true }, msg.sessionId).catch(() => {});
    }
  };

  ws.onclose = () => {
    for (const p of pending.values()) {
      clearTimeout(p.timer);
      p.reject(new Error('专用 Chrome 调试连接已断开'));
    }
    pending.clear();
  };

  await send('Target.setDiscoverTargets', { discover: true });

  const makePage = async (targetId: string, initialUrl = 'about:blank'): Promise<CdpPageLike> => {
    const attached = await send('Target.attachToTarget', { targetId, flatten: true });
    const sessionId: string = attached.sessionId;
    await send('Page.enable', {}, sessionId).catch(() => {});
    await send('Runtime.enable', {}, sessionId).catch(() => {});
    let lastUrl = initialUrl;

    const evalRaw = async <T = any>(expression: string): Promise<T> => {
      const r = await send(
        'Runtime.evaluate',
        { expression, awaitPromise: true, returnByValue: true },
        sessionId,
      );
      if (r?.exceptionDetails) {
        const desc = r.exceptionDetails.exception?.description || r.exceptionDetails.text || 'evaluate failed';
        throw new Error(desc);
      }
      return r?.result?.value as T;
    };

    const refreshUrl = async () => {
      try {
        const u = await evalRaw<string>('location.href');
        if (typeof u === 'string' && u) lastUrl = u;
      } catch {
        // 导航切换瞬间可能取不到，保留上一次 URL
      }
    };

    return {
      async goto(url: string, gOpts?: { timeout?: number }) {
        const timeout = gOpts?.timeout ?? 45_000;
        await send('Page.navigate', { url }, sessionId);
        const deadline = Date.now() + timeout;
        while (Date.now() < deadline) {
          await sleep(300);
          try {
            const state = await evalRaw<string>('document.readyState');
            await refreshUrl();
            if (state === 'interactive' || state === 'complete') return;
          } catch {
            // 页面上下文切换中
          }
        }
        await refreshUrl();
      },
      async waitForTimeout(ms: number) {
        await sleep(ms);
        await refreshUrl();
      },
      url() {
        return lastUrl;
      },
      async evaluate<T = any>(fnOrExpr: string, arg?: unknown): Promise<T> {
        const expr =
          arg === undefined
            ? `(${fnOrExpr})`
            : `(${fnOrExpr})(${JSON.stringify(arg)})`;
        const val = await evalRaw<T>(expr);
        await refreshUrl();
        return val;
      },
      async fill(selector: string, value: string) {
        await evalRaw(`(() => {
          const el = document.querySelector(${JSON.stringify(selector)});
          if (!el) throw new Error('未找到元素: ' + ${JSON.stringify(selector)});
          el.focus();
          const proto = el instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
          const setter = Object.getOwnPropertyDescriptor(proto, 'value')?.set;
          if (setter) setter.call(el, ${JSON.stringify(value)});
          else el.value = ${JSON.stringify(value)};
          el.dispatchEvent(new Event('input', { bubbles: true }));
          el.dispatchEvent(new Event('change', { bubbles: true }));
        })()`);
      },
      async click(selector: string) {
        const pt = await evalRaw<{ x: number; y: number } | null>(`(() => {
          const el = document.querySelector(${JSON.stringify(selector)});
          if (!el) return null;
          el.scrollIntoView({ block: 'center', inline: 'center' });
          el.focus();
          const r = el.getBoundingClientRect();
          return { x: r.left + r.width / 2, y: r.top + r.height / 2 };
        })()`);
        if (!pt) throw new Error(`未找到可点击元素: ${selector}`);
        await send('Input.dispatchMouseEvent', { type: 'mousePressed', x: pt.x, y: pt.y, button: 'left', clickCount: 1 }, sessionId);
        await send('Input.dispatchMouseEvent', { type: 'mouseReleased', x: pt.x, y: pt.y, button: 'left', clickCount: 1 }, sessionId);
      },
      keyboard: {
        async insertText(text: string) {
          await send('Input.insertText', { text }, sessionId);
        },
      },
      async close() {
        await send('Target.closeTarget', { targetId }).catch(() => {});
      },
    };
  };

  return {
    async newPage() {
      const { targetId } = await send('Target.createTarget', { url: 'about:blank' });
      return makePage(targetId, 'about:blank');
    },
    async adoptTargets(re: RegExp) {
      const { targetInfos } = (await send('Target.getTargets')) as {
        targetInfos: Array<{ targetId: string; type: string; url: string }>;
      };
      const matched = targetInfos.filter((t) => t.type === 'page' && re.test(t.url));
      const pages: CdpPageLike[] = [];
      for (const t of matched) {
        pages.push(await makePage(t.targetId, t.url));
      }
      return pages;
    },
    async close() {
      ws.onclose = null;
      ws.close();
    },
  };
}
