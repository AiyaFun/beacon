'use client';

import { useMemo, useState, useTransition } from 'react';
import { useRouter } from 'next/navigation';
import { Overlay, DialogCard } from '@/components/Overlay';
import { AIGC_LABEL } from '@/lib/compliance/aigc';
import { parsePublishUrl } from '@/lib/publish/parse-url';
import { platformName } from '@/lib/constants';
import { actRegisterPublish } from './actions';
import { useI18n } from '@/lib/i18n';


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

export function PublishForm({ draftId }: { draftId: string }) {
  const { lang } = useI18n();
  const router = useRouter();
  const [pending, start] = useTransition();
  const [open, setOpen] = useState(false);
  const [url, setUrl] = useState('');
  const [aigcConfirmed, setAigcConfirmed] = useState(false);
  const [msg, setMsg] = useState('');
  const [closedMsg, setClosedMsg] = useState('');

  function submit() {
    start(async () => {
      setMsg('');
      const r = (await goApp('studio/register-publish', { draftId, url: url.trim() || undefined, aigcConfirmed })) ?? (await actRegisterPublish(draftId, { url: url.trim() || undefined, aigcConfirmed }));
      if (!r.ok) {
        setMsg(r.error ?? (lang === 'en' ? 'Failed to log publish' : '登记失败'));
        return;
      }
      setOpen(false);
      setClosedMsg(r.warning ? (lang === 'en' ? `Logged, but ${r.warning}` : `已登记，但${r.warning}`) : (lang === 'en' ? 'Publish logged' : '已登记发布'));
      setUrl('');
      setAigcConfirmed(false);
      setMsg('');
      router.refresh();
    });
  }

  const parseResult = useMemo(() => url.trim() ? parsePublishUrl(url.trim()) : null, [url]);

  if (!open) {
    return (
      <span className="row" style={{ gap: 8, alignItems: 'center' }}>
        <button className="btn btn-sm" onClick={() => { setOpen(true); setClosedMsg(''); }}>
          {lang === 'en' ? 'Log Publish' : '登记发布'}
        </button>
        {closedMsg && (
          <span className="small" style={{ color: closedMsg.includes('不可用') || closedMsg.includes('不一致') ? 'var(--amber)' : 'var(--green)' }}>
            {closedMsg}
          </span>
        )}
      </span>
    );
  }

  const formTitle = lang === 'en' ? 'Log Publish' : '登记发布';

  return (
    <Overlay label={formTitle} onClose={() => setOpen(false)} closable={!pending}>
      <DialogCard
        size="sm"
        title={formTitle}
        subtitle={lang === 'en' ? 'Link published post URL to automatically track 7-day analytics' : '关联已发布作品链接，系统将自动追踪回流表现数据'}
        onClose={() => setOpen(false)}
        closeDisabled={pending}
        closeLabel={lang === 'en' ? 'Close' : '关闭'}
        footer={
          <>
            <button type="button" className="btn btn-sm" onClick={() => setOpen(false)} disabled={pending}>
              {lang === 'en' ? 'Cancel' : '取消'}
            </button>
            <button
              type="button"
              className="btn btn-sm btn-primary"
              onClick={submit}
              disabled={pending || !aigcConfirmed}
            >
              {pending ? (lang === 'en' ? 'Logging…' : '登记中…') : (lang === 'en' ? 'Confirm Log' : '确认登记')}
            </button>
          </>
        }
      >
        <div>
          <label className="field-label">
            {lang === 'en' ? 'Post URL (Optional)' : '发布链接（可选）'}
          </label>
          <input
            className="input"
            placeholder={lang === 'en' ? 'Paste published post link for automatic data tracking' : '粘贴发布后的作品链接，用于自动回流数据'}
            value={url}
            onChange={(e) => setUrl(e.target.value)}
          />
          {url.trim() && parseResult && (
            <div className="small" style={{ marginTop: 6 }}>
              {parseResult.ok ? (
                <span style={{ color: 'var(--green)' }}>
                  {lang === 'en' ? `Identified as ${platformName(parseResult.platform)} post, analytics will be tracked automatically` : `识别为 ${platformName(parseResult.platform)} 作品，可自动回流数据`}
                </span>
              ) : (
                <span style={{ color: 'var(--amber)' }}>{parseResult.message}</span>
              )}
            </div>
          )}
        </div>

        <label className="small" style={{ display: 'flex', alignItems: 'flex-start', gap: 8, cursor: 'pointer', lineHeight: 1.6 }}>
          <input
            type="checkbox"
            checked={aigcConfirmed}
            onChange={(e) => setAigcConfirmed(e.target.checked)}
            style={{ marginTop: 3 }}
          />
          <span>
            {lang === 'en'
              ? `I confirm that platform AI disclosures have been completed, and acknowledge this content is labeled with "${AIGC_LABEL}".`
              : `我确认已在发布平台完成 AI 使用声明，并知悉本内容将标注「${AIGC_LABEL}」（依据《人工智能生成合成内容标识办法》）`}
          </span>
        </label>

        {msg && <div className="small" style={{ color: 'var(--red)' }}>{msg}</div>}
      </DialogCard>
    </Overlay>
  );
}
