'use client';

import { useRef, useState, useTransition } from 'react';
import { useRouter } from 'next/navigation';
import { actAccept, actReject } from './actions';
import { publishAccepted } from './accepted-bus';
import { useI18n } from '@/lib/i18n';
import { useImeGuard } from '@/lib/ime';

// 已推荐选题卡片底部的「采纳 / 拒绝」操作。
// 拒绝展开内联小面板收集原因（快捷理由或自由输入）；原因原文传给
// actReject，回写偏好记忆，让后续推荐更懂用户。
const QUICK_REASONS = ['不感兴趣', '做过了', '不合人设'];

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

export function TopicActions({ topicId, title }: { topicId: string; title: string }) {
  const { lang } = useI18n();
  const ime = useImeGuard(); // 组字中的回车是上屏，不是提交（lib/ime.ts）
  const [pending, start] = useTransition();
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const [rejecting, setRejecting] = useState(false); // 拒因面板展开中
  const [custom, setCustom] = useState(false); // 「其他」自由输入展开中
  const [reason, setReason] = useState('');
  const seq = useRef(0); // 成功提示的自动消失定时器，不能误清后一次的提示
  const router = useRouter();

  // 成功提示自动消失；失败提示常驻到下次操作（用户得看完原因）
  function show(ok: boolean, text: string) {
    const id = ++seq.current;
    setMsg({ ok, text });
    if (ok) {
      setTimeout(() => {
        if (seq.current === id) setMsg(null);
      }, 2500);
    }
  }

  function accept() {
    setMsg(null);
    start(async () => {
      try {
        const r = (await goApp('topics/accept', { topicId })) ?? await actAccept(topicId);
        if (!r.ok) {
          show(
            false,
            lang === 'en'
              ? 'Failed to accept: this topic may have already been handled, refresh and check'
              : '没能采纳：这条选题可能已被处理过，刷新页面再看看',
          );
          return;
        }
        // 后续入口交给页面级的 AcceptedBar：这张卡片马上就要被重渲染卸载了，
        // 「去工坊起这篇稿」放在这里用户点不到（见 accepted-bus.ts）。
        publishAccepted({ id: topicId, title });
        setRejecting(false);
      } catch (e) {
        show(
          false,
          (e as Error).message || (lang === 'en' ? 'Action failed, please try again' : '没成功，请稍后重试'),
        );
      }
    });
  }

  function reject(reasonText: string) {
    setMsg(null);
    start(async () => {
      try {
        const r = (await goApp('topics/reject', { topicId, reason: reasonText })) ?? await actReject(topicId, reasonText);
        if (!r.ok) {
          show(
            false,
            lang === 'en'
              ? 'Failed to reject: this topic may have already been handled, refresh and check'
              : '没能拒绝：这条选题可能已被处理过，刷新页面再看看',
          );
          return;
        }
        show(
          true,
          lang === 'en' ? 'Rejected. Reason recorded in preferences.' : '已拒绝，理由已记入偏好',
        );
        setRejecting(false);
        setCustom(false);
        setReason('');
        router.refresh();
      } catch (e) {
        show(
          false,
          (e as Error).message || (lang === 'en' ? 'Action failed, please try again' : '没成功，请稍后重试'),
        );
      }
    });
  }

  const quickReasons = lang === 'en'
    ? ['Not interested', 'Already covered', 'Off-brand']
    : QUICK_REASONS;

  return (
    <div className="stack" style={{ gap: 8 }}>
      <div className="row" style={{ gap: 8, alignItems: 'center' }}>
        <button className="btn btn-sm btn-primary" onClick={accept} disabled={pending}>
          {lang === 'en' ? 'Accept' : '采纳'}
        </button>
        <button
          className="btn btn-sm btn-ghost"
          onClick={() => { setRejecting((v) => !v); setMsg(null); }}
          disabled={pending}
        >
          {rejecting ? (lang === 'en' ? 'Cancel' : '先不拒了') : (lang === 'en' ? 'Reject' : '拒绝')}
        </button>
        {msg?.ok && <span className="small" style={{ color: 'var(--green)' }}>{msg.text}</span>}
      </div>

      {rejecting && (
        <div style={{ background: 'var(--surface-2)', borderRadius: 'var(--radius-sm)', padding: 10 }}>
          <div className="small muted" style={{ marginBottom: 8 }}>
            {lang === 'en' ? 'What’s off with this topic? Feedback tunes future recommendations.' : '这条哪里不合适？说一声，之后的推荐会更懂你'}
          </div>
          <div className="wrap">
            {quickReasons.map((q) => (
              <button key={q} className="btn btn-sm" onClick={() => reject(q)} disabled={pending}>
                {q}
              </button>
            ))}
            {!custom && (
              <button className="btn btn-sm btn-ghost" onClick={() => setCustom(true)} disabled={pending}>
                {lang === 'en' ? 'Other…' : '其他…'}
              </button>
            )}
          </div>
          {custom && (
            <div className="row" style={{ gap: 8, marginTop: 8 }}>
              <input
                className="input"
                autoFocus
                placeholder={lang === 'en' ? 'Tell us why, e.g. topic is outdated' : '随便说说，比如：话题过时了'}
                value={reason}
                onChange={(e) => setReason(e.target.value)}
                {...ime.composition}
                onKeyDown={(e) => { if (e.key === 'Enter' && !ime.isComposing(e) && !pending) reject(reason); }}
                disabled={pending}
              />
              <button className="btn btn-sm btn-primary" onClick={() => reject(reason)} disabled={pending} style={{ flexShrink: 0 }}>
                {pending ? (lang === 'en' ? 'Submitting…' : '提交中…') : (lang === 'en' ? 'Submit' : '提交')}
              </button>
            </div>
          )}
        </div>
      )}

      {msg && !msg.ok && (
        <div
          className="small"
          style={{
            color: 'var(--red)',
            background: 'var(--red-soft)',
            borderRadius: 'var(--radius-sm)',
            padding: '6px 10px',
            whiteSpace: 'pre-wrap',
            wordBreak: 'break-word',
          }}
        >
          {msg.text}
        </div>
      )}
    </div>
  );
}
