'use client';

import React, { useState, useEffect } from 'react';
import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import { useSession } from '@/lib/session';
import { useI18n } from '@/lib/i18n';
import { Fold } from '@/components/ui';
import { HubHeader } from '@/components/HubHeader';
import { MakeTabs } from '@/components/MakeTabs';
import { PublishKanban, OpenPlans } from '@/app/(app)/publish/PlanBoard';
import { PUBLISH_CAPS, channelLabel, TASK_STATUS_LABEL, TASK_STATUS_LABEL_EN } from '@/lib/publish/capability';
import { platformName } from '@/lib/constants';
import { fmtDate } from '@/lib/format';
import { parseJson } from '@/lib/json';
import { api } from '@/lib/api';
import { useRefreshVersion } from '@/lib/compat/next-navigation';

export function PublishView() {
  const { session } = useSession();
  const { lang, dict } = useI18n();
  const isEn = lang === 'en';
  const searchParams = useSearchParams();
  const pinnedPlanId = searchParams.get('plan') || '';
  const refreshVer = useRefreshVersion();

  const [data, setData] = useState<any>(null);

  useEffect(() => {
    let cancelled = false;
    const qs = pinnedPlanId ? `?plan=${encodeURIComponent(pinnedPlanId)}` : '';
    api
      .get(`/api/app/publish${qs}`)
      .then((res) => {
        if (!cancelled && res && res.ok !== false) {
          setData(res);
        }
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [session?.accountId, pinnedPlanId, refreshVer]);

  const hasMetrics = (metrics: any) => {
    if (!metrics) return false;
    if (typeof metrics === 'object') return Object.keys(metrics).length > 0;
    return Object.keys(parseJson<Record<string, unknown>>(String(metrics), {})).length > 0;
  };

  const openPlans = (data?.openPlans || []).map((p: any) => ({
    id: p.id,
    draftId: p.draftId,
    status: p.status,
    tasks: p.tasks || [],
    draftTitle: p.draftTitle || '',
    createdAt: p.createdAt ? String(p.createdAt) : new Date().toISOString(),
  }));

  const recentDone = (data?.donePlans || data?.recentDone || []).map((p: any) => ({
    id: p.id,
    draftId: p.draftId,
    status: p.status,
    tasks: p.tasks || [],
    draftTitle: p.draftTitle || '',
    createdAt: p.createdAt ? String(p.createdAt) : new Date().toISOString(),
  }));

  const drafts = (data?.drafts || []).map((d: any) => ({
    id: d.id,
    title: d.title,
    platform: d.platform,
    updatedAt: d.updatedAt ? String(d.updatedAt) : new Date().toISOString(),
  }));

  const records = (data?.records || []).map((r: any) => ({
    id: r.id,
    title: r.title ?? '',
    platform: r.platform,
    publishedAt: r.publishedAt ? String(r.publishedAt) : '',
    syncState: r.needsBackfill
      ? ('missing-url' as const)
      : hasMetrics(r.metrics)
        ? ('synced' as const)
        : ('awaiting' as const),
  }));

  const missingLink = Number(data?.missingLink ?? 0);
  const wxCred = data?.wechatCredential || data?.wxCred || null;

  return (
    <>
      <HubHeader
        title={dict.tabs.makeTitle}
        tabs={<MakeTabs active="publish" inline />}
      />

      <PublishKanban plans={openPlans} drafts={drafts} records={records} />

      <Fold
        title={isEn ? 'Platform Channel Capabilities Matrix' : '平台通道能力矩阵'}
        sub={isEn ? 'Direct API, extension autofill, or manual posting per platform' : '哪些平台能直发、哪些插件代填、哪些只能手动'}
        note={<span className="small muted">{isEn ? 'Reference' : '参考 · 看一次就够'}</span>}
      >
        <div style={{ overflowX: 'auto' }}>
          <table className="table" style={{ minWidth: 620 }}>
            <thead>
              <tr>
                <th>{isEn ? 'Platform' : '平台'}</th>
                <th>{isEn ? 'Channel' : '通道'}</th>
                <th>{isEn ? 'Prerequisites' : '需要你先做什么'}</th>
                <th>{isEn ? 'Why this route' : '为什么是这条'}</th>
              </tr>
            </thead>
            <tbody>
              {Object.entries(PUBLISH_CAPS).map(([p, cap]) => (
                <tr key={p}>
                  <td>
                    <strong>{platformName(p, lang) || p}</strong>
                  </td>
                  <td className="small">
                    <span
                      className={`badge ${
                        cap.channel === 'api'
                          ? 'badge-green'
                          : cap.channel === 'extension'
                            ? 'badge-amber'
                            : 'badge-gray'
                      }`}
                    >
                      {channelLabel(cap.channel, lang)}
                    </span>
                    {cap.channel === 'extension' && cap.calibrated === false && (
                      <div className="small muted" style={{ marginTop: 4 }}>
                        {isEn ? 'Script not calibrated' : '填充脚本未真机校准'}
                      </div>
                    )}
                  </td>
                  <td className="small muted">{cap.requires || '—'}</td>
                  <td className="small muted">{cap.why}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {wxCred ? (
          <p className="small" style={{ marginTop: 10 }}>
            {isEn ? 'WeChat Credential: ' : '公众号凭证：'}
            <span className={`badge ${wxCred.status === 'ok' ? 'badge-green' : 'badge-amber'}`}>
              {wxCred.status === 'ok'
                ? isEn
                  ? 'Active'
                  : '可用'
                : wxCred.status === 'failed'
                  ? isEn
                    ? 'Last call failed'
                    : '上次调用失败'
                  : isEn
                    ? 'Pending'
                    : '待验证'}
            </span>
            {wxCred.lastError && <span className="muted"> · {wxCred.lastError}</span>}
          </p>
        ) : (
          <p className="small muted" style={{ marginTop: 10 }}>
            {isEn ? (
              <>
                WeChat credentials not configured; direct API publishing is unavailable. Go to{' '}
                <Link href="/settings/keys">Integrations & Keys · Publishing Channels</Link> to enter AppID / AppSecret.
              </>
            ) : (
              <>
                还没配公众号凭证，接口直发这条路走不通。去 <Link href="/settings/keys">接入与密钥 · 发布通道</Link>{' '}
                填 AppID / AppSecret。
              </>
            )}
          </p>
        )}
      </Fold>

      {openPlans.length > 0 && (
        <Fold
          title={isEn ? 'Active Plans · Per-task Actions' : '进行中的计划 · 逐条推进'}
          sub={
            isEn
              ? 'Save to drafts box, paste the post URL, mark as published'
              : '存草稿箱 / 贴作品链接 / 标记已发布——每条任务各自推进'
          }
          defaultOpen={true}
        >
          <OpenPlans
            plans={[...openPlans].sort((a, b) =>
              a.id === pinnedPlanId ? -1 : b.id === pinnedPlanId ? 1 : 0
            )}
          />
        </Fold>
      )}

      {missingLink > 0 && (
        <p className="small" style={{ marginTop: 12, color: 'var(--text-2)' }}>
          {isEn
            ? `💡 ${missingLink} records missing post URLs. Add them in `
            : `💡 有 ${missingLink} 条记录尚未关联作品链接。建议前往 `}
          <Link href="/data" style={{ color: 'var(--brand)', fontWeight: 600 }}>
            {isEn ? 'Data Dashboard' : '数据看板'}
          </Link>
          {isEn
            ? ' to enable automatic analytics sync.'
            : ' 补上，发布后的播放、点赞数据才能自动回流。'}
        </p>
      )}

      {recentDone.length > 0 && (
        <Fold
          title={isEn ? 'Completed Plans' : '已完成的计划'}
          sub={
            isEn
              ? 'All tasks reached terminal state (published / skipped / failed)'
              : '所有任务都走到终态（已发布 / 跳过 / 失败）'
          }
          note={<span className="small muted">{isEn ? 'Archive' : '回看才翻'}</span>}
        >
          <div style={{ display: 'grid', gap: 8 }}>
            {recentDone.map((p: any) => (
              <div key={p.id} className="row-between wrap small" style={{ gap: 8 }}>
                <span className="row" style={{ gap: 8, flexWrap: 'wrap' }}>
                  <strong>{p.draftTitle}</strong>
                  {(p.tasks || []).map((t: any) => (
                    <span key={t.id} className="badge badge-gray">
                      {t.platformLabel} ·{' '}
                      {isEn
                        ? (TASK_STATUS_LABEL_EN[t.status] ?? t.status)
                        : (TASK_STATUS_LABEL[t.status] ?? t.status)}
                    </span>
                  ))}
                </span>
                <span className="muted">{fmtDate(p.createdAt)}</span>
              </div>
            ))}
          </div>
        </Fold>
      )}
    </>
  );
}

export default PublishView;
