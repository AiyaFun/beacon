'use client';

import { useEffect, useRef, useState } from 'react';
import { useRouter } from 'next/navigation';

import { useI18n } from '@/lib/i18n';

// 「对标账号」卡片里的一键采集按钮（支持服务端直采与插件通道双模式）。
export function BatchCollectButton({ count }: { count: number }) {
  const { lang, dict } = useI18n();
  const [extPresent, setExtPresent] = useState(false);
  const [progress, setProgress] = useState<{ done: number; total: number; current?: string | null } | null>(null);
  const [serverLoading, setServerLoading] = useState(false);
  const [doneMsg, setDoneMsg] = useState('');
  const router = useRouter();
  const doneTimer = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    function onMsg(e: MessageEvent) {
      if (e.source !== window || !e.data || typeof e.data !== 'object') return;
      const d = e.data as {
        __beacon?: string;
        data?: { done: number; total: number; current?: string; collected?: number; busy?: boolean; notes?: string[] };
      };
      if (d.__beacon === 'ext-present') setExtPresent(true);
      else if (d.__beacon === 'batch-progress' && d.data && !d.data.busy) {
        setDoneMsg('');
        setProgress({ done: d.data.done, total: d.data.total, current: d.data.current });
      } else if (d.__beacon === 'batch-done' && d.data) {
        setProgress(null);
        const notes = Array.isArray(d.data.notes) ? d.data.notes.filter(Boolean) : [];
        const msg = lang === 'en'
          ? `Collected ${d.data.collected}/${d.data.total} rivals${notes.length ? ` | ${notes.join('; ')}` : ''}`
          : `已采集 ${d.data.collected}/${d.data.total} 个竞对${notes.length ? `｜${notes.join('；')}` : ''}`;
        setDoneMsg(msg);
        router.refresh();
        if (doneTimer.current) clearTimeout(doneTimer.current);
        doneTimer.current = setTimeout(() => setDoneMsg(''), notes.length ? 20000 : 6000);
      }
    }
    window.addEventListener('message', onMsg);
    window.postMessage({ __beacon: 'ping' }, '*');
    return () => {
      window.removeEventListener('message', onMsg);
      if (doneTimer.current) clearTimeout(doneTimer.current);
    };
  }, [router, lang]);

  function run() {
    setDoneMsg('');
    setProgress({ done: 0, total: count });
    window.postMessage({ __beacon: 'batch-collect' }, '*');
  }

  async function runServerCrawl() {
    setServerLoading(true);
    setDoneMsg('');
    try {
      const res = await fetch('/api/app/competitors/crawl', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({}),
      });
      const data = await res.json();
      if (data.ok) {
        setDoneMsg(data.message || (lang === 'en' ? 'Server crawl complete' : '服务端采集完成，已更新最新作品'));
        router.refresh();
      } else {
        setDoneMsg(data.error || (lang === 'en' ? 'Crawl failed' : '采集失败'));
      }
    } catch {
      setDoneMsg(lang === 'en' ? 'Network error' : '网络请求失败');
    } finally {
      setServerLoading(false);
      if (doneTimer.current) clearTimeout(doneTimer.current);
      doneTimer.current = setTimeout(() => setDoneMsg(''), 8000);
    }
  }

  return (
    <span className="row" style={{ gap: 8, alignItems: 'center' }}>
      {progress ? (
        <span className="small muted">
          {lang === 'en' ? 'Collecting ' : '采集中 '}
          {progress.done}/{progress.total}
          {progress.current ? ` · ${progress.current}` : ''}…
        </span>
      ) : serverLoading ? (
        <span className="small muted">
          {lang === 'en' ? 'Server crawling…' : '服务端采集中…'}
        </span>
      ) : doneMsg ? (
        <span className="small" style={{ color: 'var(--green)' }}>{doneMsg}</span>
      ) : null}
      {extPresent ? (
        <button className="btn btn-sm btn-primary" onClick={run} disabled={!!progress || count === 0}>
          {lang === 'en' ? '⚡ One-Click Collect (Extension)' : '⚡ 一键采集 (插件)'}
        </button>
      ) : (
        <button className="btn btn-sm btn-primary" onClick={runServerCrawl} disabled={serverLoading || count === 0}>
          {lang === 'en' ? '⚡ One-Click Collect' : '⚡ 一键采集'}
        </button>
      )}
      {!extPresent && (
        <a href="/extension" className="small muted" style={{ fontSize: 12 }} title={lang === 'en' ? 'Optional browser extension for local cookies' : '可选：安装采集助手插件后可携带本地登录态'}>
          {lang === 'en' ? 'Optional extension →' : '插件设置 →'}
        </a>
      )}
    </span>
  );
}
