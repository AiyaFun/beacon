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
import { MultiPlatformWorkbench } from '@/app/(app)/publish/MultiPlatformWorkbench';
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
  const [tab, setTab] = useState<'studio' | 'history'>('studio');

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
    <div className="page-shell">
      <HubHeader
        title={dict.tabs.makeTitle}
        hint={
          isEn
            ? 'Schedule multi-platform publishing plans, track delivery status, and link published URLs for analytics'
            : '编排多平台发布计划、跟踪发布状态，并关联作品链接自动回流数据'
        }
        tabs={<MakeTabs active="publish" inline />}
      />

      <div className="row-between wrap" style={{ gap: 10 }}>
        <div className="tabs tabs-sub" style={{ marginBottom: 0, flex: 1 }}>
          <button
            type="button"
            className={`tab${tab === 'studio' ? ' active' : ''}`}
            onClick={() => setTab('studio')}
          >
            {isEn ? '🚀 Multi-Platform Publish' : '🚀 一键多平台发布'}
            {openPlans.length > 0 && <span className="badge badge-brand" style={{ marginLeft: 6 }}>{openPlans.length}</span>}
          </button>
          <button
            type="button"
            className={`tab${tab === 'history' ? ' active' : ''}`}
            onClick={() => setTab('history')}
          >
            {isEn ? '📋 Records & Channel Matrix' : '📋 发布记录与通道说明'}
            {(records.length + recentDone.length) > 0 && (
              <span className="badge badge-gray" style={{ marginLeft: 6 }}>{records.length + recentDone.length}</span>
            )}
          </button>
        </div>
        {missingLink > 0 && (
          <Link href="/data" className="small" style={{ color: 'var(--brand)', fontWeight: 600 }}>
            {isEn ? `💡 ${missingLink} posts need URL for analytics →` : `💡 ${missingLink} 条作品待补链接以回流数据 →`}
          </Link>
        )}
      </div>

      {tab === 'studio' ? (
        <>
          <MultiPlatformWorkbench drafts={drafts} />

          {openPlans.length > 0 && (
            <section className="card" style={{ padding: 16, marginBottom: 16 }}>
              <div className="row-between wrap" style={{ gap: 8, marginBottom: 12 }}>
                <div>
                  <h3 style={{ margin: 0, fontSize: 15 }}>
                    {isEn ? 'Active Publish Plans' : '进行中的发布计划 · 逐条推进'}
                  </h3>
                  <p className="small muted" style={{ margin: '2px 0 0' }}>
                    {isEn
                      ? 'Save to drafts box, paste post URL, or mark published'
                      : '复制含标签全文 / 存草稿箱 / 贴链接标记已发布'}
                  </p>
                </div>
              </div>
              <OpenPlans
                plans={[...openPlans].sort((a, b) =>
                  a.id === pinnedPlanId ? -1 : b.id === pinnedPlanId ? 1 : 0
                )}
              />
            </section>
          )}
        </>
      ) : (
        <>
          <PublishKanban plans={openPlans} drafts={drafts} records={records} />

          <Fold
            title={isEn ? 'Platform Channel Capabilities Matrix' : '平台通道能力矩阵'}
            sub={isEn ? 'Direct API, extension autofill, or manual posting per platform' : '哪些平台能直发、哪些插件代填、哪些只能手动'}
            note={<span className="small muted">{isEn ? 'Reference' : '参考 · 看一次就够'}</span>}
          >
            <div className="table-wrap">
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
                    ? isEn ? 'Active' : '可用'
                    : wxCred.status === 'failed'
                      ? isEn ? 'Last call failed' : '上次调用失败'
                      : isEn ? 'Pending' : '待验证'}
                </span>
                {wxCred.lastError && <span className="muted"> · {wxCred.lastError}</span>}
              </p>
            ) : (
              <p className="small muted" style={{ marginTop: 10 }}>
                {isEn ? (
                  <>
                    WeChat credentials not configured. Go to{' '}
                    <Link href="/settings/keys">Integrations & Keys</Link> to enter AppID / AppSecret.
                  </>
                ) : (
                  <>
                    还没配公众号凭证。去 <Link href="/settings/keys">接入与密钥 · 发布通道</Link> 填 AppID / AppSecret。
                  </>
                )}
              </p>
            )}
          </Fold>

          {recentDone.length > 0 && (
            <Fold
              title={isEn ? 'Completed Plans' : '已完成的计划'}
              sub={isEn ? 'All tasks reached terminal state' : '所有任务都走到终态（已发布 / 跳过 / 失败）'}
              note={<span className="small muted">{isEn ? 'Archive' : '历史归档'}</span>}
              defaultOpen={true}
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
      )}
    </div>
  );
}

export default PublishView;
