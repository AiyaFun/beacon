'use client';

import { useEffect, useState, useTransition } from 'react';
import { useRouter } from 'next/navigation';
import { actSetBrowserRead } from './actions';
import { useI18n } from '@/lib/i18n';

// 「让插件替我打开指定网址并读取正文」的开关。
//
// 【为什么它单独一个开关、而且默认关】AI 能力清单里那些开关缺省全开，因为它们做的事
// 都在用户已经理解的范围内（查选题、建草稿）。这一个不一样：它是唯一一件
// **读哪一页由服务端决定**的动作，会让用户已登录的浏览器去打开一个他没点过的网址。
// 这种事不能靠默认值替他决定——用户得知道自己开了什么。
//
// 【为什么把清单摊开写在这里】只说「会读网页」而不说读哪些，用户没法判断要不要开。
// 清单直接从服务端那份常量渲染（与插件端硬编码的那份由测试逐条对账），
// 不在这里手写第二遍——手写的那份迟早与代码对不上，而对不上的方向通常是「写少了」。

// Go 迁移双路：配 NEXT_PUBLIC_BEACON_GO_API 优先走 Go REST，失败/未配/未迁回退原 Server Action。
  async function goApp(path: string, body: unknown): Promise<any> {
    const base = process.env.NEXT_PUBLIC_BEACON_GO_API;
    if (!base) return null;
    try {
      const res = await fetch(`${base.replace(/\/+$/, '')}/api/app/${path}`, {
        method: 'POST', credentials: 'include', headers: { 'content-type': 'application/json' },
        body: JSON.stringify(body ?? {}),
      });
      if (res.status === 501) return null;
      return await res.json();
    } catch { return null; }
  }

export function BrowserReadSwitch({
  enabled,
  allowlist,
  readOnly,
}: {
  enabled: boolean;
  allowlist: string[];
  readOnly: boolean;
}) {
  const { lang } = useI18n();
  const isEn = lang === 'en';
  const router = useRouter();
  const [pending, start] = useTransition();
  const [local, setLocal] = useState(enabled);
  const [err, setErr] = useState('');

  useEffect(() => {
    setLocal(enabled);
  }, [enabled]);

  function toggle(next: boolean) {
    setLocal(next); // 乐观：等一次往返再翻会让人以为没点上
    setErr('');
    start(async () => {
      try {
        const gr = await goApp('extension/browser-read', { enabled: next });
        if (gr && !gr.ok) throw new Error(gr.error ?? '没改成');
        if (!gr) await actSetBrowserRead(next);
      } catch (e) {
        // 权限不够 / 演示租户只读：把开关翻回去，并如实说原因。
        // 不翻回去的话，界面上显示「已开启」而库里还是关的——用户会以为开了却一直不生效
        setLocal(!next);
        setErr((e as Error).message.slice(0, 120) || (isEn ? 'Failed to update' : '没改成'));
        return;
      }
      router.refresh();
    });
  }

  return (
    <div className="card">
      <div className="row-between wrap" style={{ gap: 10, alignItems: 'flex-start' }}>
        <div style={{ minWidth: 0 }}>
          <div style={{ fontWeight: 650 }}>
            {isEn ? 'Allow extension to open web pages and read content' : '让插件替我打开网页并读正文'}
            <span className="badge badge-gray" style={{ marginLeft: 8 }}>{isEn ? 'Off by default' : '默认关闭'}</span>
          </div>
          <p className="small muted" style={{ margin: '6px 0 0', lineHeight: 1.75 }}>
            {isEn ? (
              <>
                When enabled, if you ask AI to inspect a link that the server cannot fetch (e.g. requires login or full client-side JS rendering), it will open the page in your browser as a <b>background tab</b>, extract the content, and close it immediately. <b>Read-only</b>: no clicks, form filling, submissions, or cookie access.
              </>
            ) : (
              <>
                开启后，你让 AI 看一条链接、而服务端又抓不到那个平台的内容时（要登录、或整页靠 JS 渲染），
                它会在你的浏览器里用<b>后台标签页</b>打开这一页、把正文读回来、读完立即关闭。
                <b>只读不动</b>：不点击、不填写、不提交、不读 Cookie。
              </>
            )}
          </p>
        </div>
        <label className="row" style={{ gap: 6, flexShrink: 0, cursor: readOnly ? 'not-allowed' : 'pointer' }}>
          <input
            type="checkbox"
            checked={local}
            disabled={readOnly || pending}
            onChange={(e) => toggle(e.target.checked)}
          />
          <span className="small">{local ? (isEn ? 'Enabled' : '已开启') : (isEn ? 'Disabled' : '未开启')}</span>
        </label>
      </div>

      <details style={{ marginTop: 10 }}>
        <summary className="small" style={{ cursor: 'pointer' }}>
          {isEn
            ? `Can only open these ${allowlist.length} sites (allowlist hardcoded in extension, all others rejected)`
            : `只能打开这 ${allowlist.length} 个站点（清单写死在插件里，别的一律拒绝）`}
        </summary>
        <div className="small muted" style={{ marginTop: 8, lineHeight: 1.9 }}>
          {allowlist.join('　·　')}
          <p style={{ margin: '8px 0 0' }}>
            {isEn ? (
              <>
                This allowlist is <strong>hardcoded in the extension and verified by the extension itself</strong>, not dictated by the server — even if the server requests an external URL, the extension will refuse it. Redirects are re-validated against final destinations; any non-allowlisted target is discarded without reading or sending back data.
              </>
            ) : (
              <>
                这份清单<strong>硬编码在插件里、由插件自己校验</strong>，不是由服务端说了算——
                即使服务端下发清单以外的网址，插件也会拒绝。页面跳转之后还会按最终网址再验一次
                （这些站点里有短链和跳转页），落到清单以外就放弃、不读取、不回传。
              </>
            )}
          </p>
        </div>
      </details>

      {err && <div className="small" style={{ marginTop: 8, color: 'var(--red)' }}>{err}</div>}
    </div>
  );
}
