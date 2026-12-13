'use client';

import React, { useState, useEffect } from 'react';
import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import { useSession } from '@/lib/session';
import { useI18n } from '@/lib/i18n';
import { HubHeader } from '@/components/HubHeader';
import { MakeTabs } from '@/components/MakeTabs';
import { DraftList, type DraftRow } from '@/app/(app)/studio/DraftList';
import { NewDraftDialog } from '@/app/(app)/studio/NewDraftDialog';
import { DraftButton } from '@/app/(app)/studio/DraftButton';
import { Rewriter } from '@/app/(app)/studio/Rewriter';
import { AssistPane } from '@/app/(app)/studio/AssistPane';
import { PublishPlanPanel } from '@/app/(app)/studio/PublishPlanPanel';
import type { CoverQuota } from '@/app/(app)/studio/CoverStation';
import { COVER_STYLES } from '@/lib/cover/styles';
import { platformName, platformColor } from '@/lib/constants';
import { relTime } from '@/lib/format';
import { api } from '@/lib/api';
import { useRefreshVersion } from '@/lib/compat/next-navigation';

const STATUS_LABEL: Record<string, { zh: string; en: string; cls: string }> = {
  editing: { zh: '编辑中', en: 'Editing', cls: 'badge-gray' },
  checking: { zh: '合规检测中', en: 'Checking', cls: 'badge-amber' },
  ready: { zh: '待发布', en: 'Ready', cls: 'badge-green' },
  published: { zh: '已发布', en: 'Published', cls: 'badge-brand' },
  abandoned: { zh: '已搁置', en: 'Shelved', cls: 'badge-gray' },
};

function statusOf(status: string, isEn: boolean) {
  const item = STATUS_LABEL[status];
  if (!item) return { text: status, cls: 'badge-gray' };
  return { text: isEn ? item.en : item.zh, cls: item.cls };
}

export function StudioView() {
  const { session } = useSession();
  const { lang, dict } = useI18n();
  const isEn = lang === 'en';
  const searchParams = useSearchParams();
  const refreshVer = useRefreshVersion();

  const draftParam = searchParams.get('draft') || '';
  const topicParam = searchParams.get('topicId') || '';

  const [data, setData] = useState<any>(null);

  useEffect(() => {
    let cancelled = false;
    const qs = new URLSearchParams();
    if (draftParam) qs.set('draft', draftParam);
    if (topicParam) qs.set('topicId', topicParam);
    const url = `/api/app/studio/overview${qs.toString() ? `?${qs.toString()}` : ''}`;

    api
      .get(url)
      .then((res) => {
        if (!cancelled && res && res.ok !== false) {
          setData(res);
        }
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [session?.accountId, draftParam, topicParam, refreshVer]);

  const drafts: any[] = data?.drafts || [];
  const selectedId: string | undefined = data?.selectedId || drafts[0]?.id;
  const selected = drafts.find((d: any) => d.id === selectedId) ?? null;

  const versionsRaw: any[] = data?.versions || [];
  const versionsAsc = [...versionsRaw].sort((a, b) => (a.seq ?? 0) - (b.seq ?? 0));
  const latest = versionsRaw[0] || null;

  const compareVersions = versionsAsc.map((v: any) => ({
    seq: v.seq,
    authorType: v.authorType,
    content: v.content || '',
    timeLabel: v.createdAt ? relTime(v.createdAt) : `#${v.seq}`,
  }));

  const draftRows: DraftRow[] = drafts.map((d: any) => {
    const st = statusOf(d.status || 'editing', isEn);
    const latestVer = d.latest;
    return {
      id: d.id,
      title: d.title,
      status: d.status || 'editing',
      statusText: st.text,
      statusCls: st.cls,
      platformName: platformName(d.platform),
      platformColor: platformColor(d.platform),
      versionCount: d.versionCount ?? 1,
      lastLabel: latestVer?.createdAt ? relTime(latestVer.createdAt) : d.updatedAt ? relTime(d.updatedAt) : '—',
      latestVersion: latestVer
        ? {
            seq: latestVer.seq,
            authorType: latestVer.authorType === 'ai' ? (isEn ? 'AI Draft' : 'AI 初稿') : (isEn ? 'Human Edit' : '人工终稿'),
            timeLabel: latestVer.createdAt ? relTime(latestVer.createdAt) : '',
          }
        : undefined,
    };
  });

  const fromTopic = data?.fromTopic || null;
  const pendingTopic = data?.pendingTopic || null;
  const topicDraft = fromTopic && !pendingTopic;
  const advisor = data?.advisor || { sessions: 0, adopted: 0 };
  const family = data?.family || [];
  const skills = data?.skills || [];
  const materials = data?.materials || [];
  const stylePresets = data?.stylePresets || [];
  const imageConfigured = Boolean(data?.imageConfigured);

  const coverQuota: CoverQuota = {
    configured: imageConfigured,
    remaining: imageConfigured ? 20 : 0,
    cap: imageConfigured ? 20 : 0,
    source: imageConfigured ? 'platform' : null,
  };

  return (
    <div className="page-shell">
      <HubHeader
        title={dict.tabs.makeTitle}
        hint={
          isEn
            ? 'AI drafting · Version history · Multi-platform rewriter · Pre-publish compliance checks'
            : 'AI 起草 · 版本留痕 · 多平台改写 · 发布前合规。AI 初稿和你改后终稿的差异，系统会从中学你的口味。'
        }
        tabs={<MakeTabs active="write" inline />}
        action={
          <span className="row wrap" style={{ gap: 8, justifyContent: 'flex-end', alignItems: 'center' }}>
            <NewDraftDialog defaultPlatform={selected?.platform} />
            {selected?.id && (
              <Link href={`/compliance?draft=${encodeURIComponent(selected.id)}`} className="btn btn-sm">
                {isEn ? 'Compliance' : '查红线'}
              </Link>
            )}
            {selected?.id ? (
              <PublishPlanPanel draftId={selected.id} />
            ) : (
              <Link href="/publish" className="btn btn-sm btn-primary">
                {isEn ? 'Publish' : '去发布'}
              </Link>
            )}
          </span>
        }
      />

      {fromTopic && (
        <div
          className="card"
          style={{
            padding: '10px 16px',
            background: 'color-mix(in srgb, var(--brand-soft) 35%, var(--surface))',
            boxShadow: 'none',
            borderColor: 'color-mix(in srgb, var(--brand) 25%, var(--border))',
          }}
        >
          <div className="row-between wrap" style={{ gap: 12, alignItems: 'center' }}>
            <div className="stack" style={{ gap: 4, minWidth: 0 }}>
              <div className="row wrap" style={{ gap: 8, alignItems: 'center' }}>
                <span className="badge badge-brand">{isEn ? 'From Topic Engine' : '来自选题引擎'}</span>
                <b className="small">{fromTopic.title}</b>
                {topicDraft && (
                  <span className="small muted">
                    {isEn ? 'Draft already started for this topic' : '这条已经起过稿，已为你定位到它'}
                  </span>
                )}
              </div>
              {pendingTopic?.angle && (
                <div className="small muted">
                  {isEn ? 'Angle: ' : '切入角：'}
                  {pendingTopic.angle}
                </div>
              )}
            </div>
            {pendingTopic && <DraftButton draftId={null} topicId={pendingTopic.id} />}
          </div>
        </div>
      )}

      <div className="work-grid">
        {/* 左栏（草稿与版本 258px） */}
        <aside className="surface draft-pane">
          <DraftList
            drafts={draftRows}
            selectedId={selectedId}
            canEdit={true}
            emptyText={
              pendingTopic
                ? isEn
                  ? 'No drafts yet — click "AI Generate Draft" above to start.'
                  : '还没有草稿——点上面那条横幅里的「AI 生成初稿」，就按带过来的这条选题起一版'
                : isEn
                  ? 'No drafts yet — click "New Draft" in the top right to start.'
                  : '还没有草稿——点右上角「新建草稿」，开启你的创作'
            }
            versions={compareVersions}
          />
        </aside>

        {/* 中栏（正文编辑区 1fr） */}
        <Rewriter
          key={selected?.id ?? 'new'}
          draftId={selected?.id}
          initialText={latest?.content ?? ''}
          draftTitle={selected?.title}
          initialPlatform={selected?.platform}
          versionSeq={latest?.seq ?? selected?.versionCount ?? 1}
        />

        {/* 右栏（AI 与成品 318px） */}
        <AssistPane
          draftId={selected?.id}
          platform={selected?.platform}
          draftTitle={selected?.title}
          hasContent={Boolean(latest?.content?.trim())}
          personaText={data?.personaText || ''}
          defaultStyleKey={data?.defaultStyleKey}
          defaultFontKey={data?.defaultFontKey}
          coverQuota={coverQuota}
          coverLibrary={Array.isArray(data?.coverLibrary) ? data.coverLibrary : []}
          draftCovers={Array.isArray(data?.draftCovers) ? data.draftCovers : []}
          coverAssetId={selected?.coverAssetId ?? null}
          stylePresets={stylePresets}
          family={family}
          familyCoverCounts={data?.familyCoverCounts || {}}
          wechatAiHint={Boolean(data?.wechatAiHint)}
          draftSessionCount={advisor.sessions ?? 0}
          draftAdoptedCount={advisor.adopted ?? 0}
          skills={skills}
          materials={materials}
          draftIllustrations={Array.isArray(data?.draftIllustrations) ? data.draftIllustrations : []}
          illustrationStyles={COVER_STYLES.map((st) => ({ key: st.key, name: st.name, hint: st.hint }))}
        />
      </div>
    </div>
  );
}

export default StudioView;
