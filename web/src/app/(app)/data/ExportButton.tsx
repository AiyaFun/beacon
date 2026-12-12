'use client';

import { useState, useTransition } from 'react';
import { actExportData } from './actions';

import { useI18n } from '@/lib/i18n';

// CSV 导出：调 server action 拿 base64，浏览器侧解码触发下载。导出=当前筛选所见即所得。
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

export function ExportButton({ range, platform }: { range: string; platform: string }) {
  const { lang } = useI18n();
  const [pending, start] = useTransition();
  const [err, setErr] = useState('');

  function download(scope: 'publish' | 'snapshot') {
    setErr('');
    start(async () => {
      const r = (await goApp('data/export', { scope, range, platform })) ?? await actExportData(scope, { range, platform });
      if (!r.ok || !r.dataBase64) {
        setErr(r.error ?? (lang === 'en' ? 'Export failed' : '导出失败'));
        return;
      }
      const bin = atob(r.dataBase64);
      const bytes = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
      const url = URL.createObjectURL(new Blob([bytes], { type: 'text/csv;charset=utf-8' }));
      const a = document.createElement('a');
      a.href = url;
      a.download = r.filename ?? 'export.csv';
      a.click();
      URL.revokeObjectURL(url);
    });
  }

  return (
    <div className="row" style={{ gap: 6, alignItems: 'center' }}>
      <button className="btn btn-sm btn-ghost" disabled={pending} onClick={() => download('publish')}>
        {pending ? (lang === 'en' ? 'Exporting…' : '导出中…') : (lang === 'en' ? 'Export CSV' : '导出明细')}
      </button>
      <button className="btn btn-sm btn-ghost" disabled={pending} onClick={() => download('snapshot')}>
        {lang === 'en' ? 'Export Daily CSV' : '导出逐日'}
      </button>
      {err && <span className="small" style={{ color: 'var(--red)' }}>{err}</span>}
    </div>
  );
}
