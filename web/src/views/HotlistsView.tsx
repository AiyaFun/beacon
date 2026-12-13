'use client';

import React, { useState, useEffect } from 'react';
import Link from 'next/link';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { useSession } from '@/lib/session';
import { Card, Empty } from '@/components/ui';
import { ActionButton } from '@/components/ActionButton';
import { HubHeader } from '@/components/HubHeader';
import { IntelTabs } from '@/components/IntelTabs';
import { HotFitAnalyzer, QuickAnalyzeButton } from '@/app/(public)/hotlists/HotFitAnalyzer';
import { HotlistPlatformTabs, LifecycleBadge, type HotItemView } from '@/app/(public)/hotlists/HotlistPlatformTabs';
import { HOT_SOURCES } from '@/lib/constants';
import { relTime } from '@/lib/format';
import { parseJson } from '@/lib/json';
import { actIngestHot } from '@/app/(app)/actions';
import { useRefreshVersion } from '@/lib/compat/next-navigation';

export default function HotlistsView() {
  const { lang, dict } = useI18n();
  const isEn = lang === 'en';
  const { session } = useSession();
  const refreshVer = useRefreshVersion();

  const [items, setItems] = useState<any[]>([]);
  const [clusters, setClusters] = useState<any[]>([]);
  const [personaSummary, setPersonaSummary] = useState<{
    name: string;
    niche?: string;
    identity?: string;
    tone?: string;
  } | null>(null);

  useEffect(() => {
    let cancelled = false;
    api
      .get('/api/app/public/hot')
      .then((res) => {
        if (cancelled || !res) return;
        if (Array.isArray(res.items)) setItems(res.items);
        if (Array.isArray(res.clusters)) setClusters(res.clusters);
      })
      .catch(() => {});

    if (session) {
      api
        .get('/api/app/persona')
        .then((res) => {
          if (cancelled || !res || !res.card) return;
          setPersonaSummary({
            name: res.account?.name || session.memberName || '我的账号',
            niche: res.card.niche || '',
            identity: res.card.identity || '',
            tone: res.card.tone || '',
          });
        })
        .catch(() => {});
    }
    return () => {
      cancelled = true;
    };
  }, [session?.accountId, refreshVer]);

  const isGuest = !session;

  const bySource = new Map<string, any[]>();
  for (const it of items) {
    if (!bySource.has(it.source)) bySource.set(it.source, []);
    bySource.get(it.source)!.push(it);
  }

  const PER_SOURCE_CAP = 60;
  const totalBySource: Record<string, number> = {};
  const itemsBySource: Record<string, HotItemView[]> = {};
  for (const src of HOT_SOURCES) {
    const list = bySource.get(src.key) ?? [];
    totalBySource[src.key] = list.length;
    itemsBySource[src.key] = list.slice(0, PER_SOURCE_CAP).map((it) => ({
      id: it.id,
      source: it.source,
      title: it.title,
      url: it.url || null,
      rank: it.rank,
      heat: it.heat,
      lifecycle: it.lifecycle || 'rising',
      isMock: Boolean(it.isMock),
    }));
  }

  const lastFetch = items.reduce<string | undefined>((max, it) => {
    const f = it.fetchedAt ? String(it.fetchedAt) : undefined;
    if (!f) return max;
    return !max || f > max ? f : max;
  }, undefined);

  const hotOptions = [...new Set(items.map((i) => i.title))].filter(Boolean).slice(0, 40);

  const quickPills: { title: string; heat?: number; tag?: string }[] = [];
  for (const c of clusters.slice(0, 3)) {
    if (c.title && !quickPills.some((p) => p.title === c.title)) {
      quickPills.push({ title: c.title, heat: c.heat, tag: '跨源共振' });
    }
  }
  for (const it of items) {
    if (it.rank === 1 && it.title && !quickPills.some((p) => p.title === it.title)) {
      quickPills.push({ title: it.title, heat: it.heat, tag: it.source });
    }
    if (quickPills.length >= 6) break;
  }

  return (
    <div className="page-shell">
      <HubHeader
        title={dict.intel.pageTitle}
        hint={isEn ? dict.intel.pageHint : `${HOT_SOURCES.length}${dict.intel.pageHint}`}
        tabs={<IntelTabs active="hot" inline />}
        meta={
          <span className="small muted hide-mobile">
            {dict.intel.freshness}
            {lastFetch ? relTime(lastFetch) : dict.intel.notIngested}
          </span>
        }
        action={
          <div className="row" style={{ gap: 8 }}>
            <Link href="/topics" className="btn btn-sm">
              {isEn ? 'Topic Engine →' : '挑选题引擎 →'}
            </Link>
            {isGuest ? (
              <Link href="/login" className="btn btn-primary btn-sm">
                {dict.intel.loginToFetch}
              </Link>
            ) : (
              <ActionButton action={actIngestHot} primary loadingText={dict.intel.fetching}>
                {dict.intel.reFetch}
              </ActionButton>
            )}
          </div>
        }
      />

      <Card id="hotfit-card-root">
        <HotFitAnalyzer
          options={hotOptions}
          quickPills={quickPills}
          personaSummary={
            personaSummary || (session ? { name: session.memberName || '我的账号' } : null)
          }
        />
      </Card>

      {clusters.length > 0 && (
        <Card title={dict.intel.clusterTitle} sub={dict.intel.clusterSub}>
          <div className="grid grid-3">
            {clusters.map((c) => {
              const sources = Array.isArray(c.sources) ? c.sources : parseJson<string[]>(c.sources, []);
              return (
                <div
                  key={c.id}
                  className="card"
                  style={{
                    padding: 12,
                    boxShadow: 'none',
                    background: 'var(--surface-2)',
                    display: 'flex',
                    flexDirection: 'column',
                    justifyContent: 'space-between',
                    gap: 8,
                  }}
                >
                  <div>
                    <div className="row-between" style={{ alignItems: 'flex-start', gap: 6 }}>
                      <b className="small" style={{ flex: 1 }}>
                        {c.title}
                      </b>
                      <QuickAnalyzeButton topic={c.title} isGuest={isGuest} label={dict.intel.quickAnalyze} />
                    </div>
                    <div className="wrap" style={{ gap: 4, marginTop: 8 }}>
                      {sources.map((src: string) => (
                        <span key={src} className="badge badge-gray">
                          {isEn && dict.intel.sources[src as keyof typeof dict.intel.sources]
                            ? dict.intel.sources[src as keyof typeof dict.intel.sources]
                            : HOT_SOURCES.find((h) => h.key === src)?.name ?? src}
                        </span>
                      ))}
                      <LifecycleBadge stage={c.lifecycle} lang={lang} />
                      <span className="badge badge-brand">
                        {dict.intel.heat} {Math.round(c.heat || 0)}
                      </span>
                    </div>
                  </div>
                </div>
              );
            })}
          </div>
        </Card>
      )}

      {items.length === 0 ? (
        <Empty icon="🔥" text={isGuest ? dict.intel.emptyHot : dict.intel.emptyHotUser} />
      ) : (
        <HotlistPlatformTabs
          sources={HOT_SOURCES}
          itemsBySource={itemsBySource}
          totalBySource={totalBySource}
          isGuest={isGuest}
          lang={lang}
          dict={{
            mockData: dict.intel.mockData,
            mockItem: dict.intel.mockItem,
            notConnected: dict.intel.notConnected,
            notConnectedGuest: dict.intel.notConnectedGuest,
            openOrigin: dict.intel.openOrigin,
            sources: dict.intel.sources,
          }}
        />
      )}
    </div>
  );
}
