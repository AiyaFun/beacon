'use client';

import React, { useState, useEffect } from 'react';
import { useSearchParams } from 'next/navigation';
import { useSession } from '@/lib/session';
import { useI18n } from '@/lib/i18n';
import { Card, Fold, Empty } from '@/components/ui';
import { BatchCollectButton } from '@/app/(app)/competitors/BatchCollectButton';
import { ImportWechatArticles } from '@/app/(app)/competitors/ImportWechatArticles';
import { CompetitorConsole, type CompetitorItem } from '@/app/(app)/competitors/CompetitorConsole';
import { CompetitorTopPosts } from '@/app/(app)/competitors/CompetitorTopPosts';
import { CollectionRuns } from '@/components/CollectionRuns';
import { ReaderVoice } from '@/components/ReaderVoice';
import { COMMENT_TEXT_PURGE_DAYS } from '@/lib/comment-collect-rules';
import { platformName } from '@/lib/constants';
import { relTime } from '@/lib/format';
import { api } from '@/lib/api';
import { useRefreshVersion } from '@/lib/compat/next-navigation';

export function CompetitorsView() {
  const { session } = useSession();
  const { lang, dict } = useI18n();
  const isEn = lang === 'en';
  const searchParams = useSearchParams();
  const platformParam = searchParams.get('platform') || '';
  const windowParam = searchParams.get('window') || '7d';
  const refreshVer = useRefreshVersion();

  const [data, setData] = useState<any>(null);

  useEffect(() => {
    let cancelled = false;
    const qs = new URLSearchParams();
    if (platformParam) qs.set('platform', platformParam);
    if (windowParam) qs.set('window', windowParam);
    const url = `/api/app/competitors${qs.toString() ? `?${qs.toString()}` : ''}`;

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
  }, [session?.accountId, platformParam, windowParam, refreshVer]);

  const accounts: CompetitorItem[] = (data?.accounts || []).map((a: any) => ({
    watchId: a.watchId || a.id,
    competitorId: a.competitorId || a.id,
    name: a.name || '',
    handle: a.handle || '',
    platform: a.platform || 'xiaohongshu',
    followers: a.followers ?? null,
    lastCrawledAt: a.lastCrawledAt ? String(a.lastCrawledAt) : null,
    postsCount: Number(a.postsCount ?? 0),
    weekPosts: Number(a.weekPosts ?? 0),
    label: a.label || null,
    avatarUrl: a.avatarUrl || null,
  }));

  const sourceStatus = data?.sourceStatus || {};
  const droppedFilter = data?.droppedFilter || null;
  const platformFilter = data?.platformFilter || null;
  const collectableCount = Number(data?.collectableCount ?? 0);
  const wechatAccounts = data?.wechatAccounts || [];
  const runs = data?.collectionRuns || [];
  const topPosts = (data?.topPosts || []).map((p: any) => ({
    ...p,
    publishedAt: p.publishedAt ? new Date(p.publishedAt) : null,
    crawledAt: p.crawledAt ? new Date(p.crawledAt) : new Date(),
    metrics: typeof p.metrics === 'string' ? p.metrics : JSON.stringify(p.metrics || {}),
    competitor: p.competitor || {
      id: p.competitorId,
      name: p.competitorName || '',
      platform: p.platform || '',
      handle: p.competitorHandle || '',
    },
  }));

  return (
    <div className="page-shell">
      {droppedFilter && (
        <div className="banner warn">
          <span>
            {isEn
              ? `No accounts are being monitored on ${platformName(droppedFilter, lang)} any more — showing all platforms instead.`
              : `「${platformName(droppedFilter, lang)}」上已经没有在监控的账号了，已自动退回「全部平台」。`}
          </span>
        </div>
      )}

      <CompetitorConsole
        accounts={accounts}
        workspaceId={session?.workspaceId || ''}
        sourceStatus={sourceStatus}
        readerVoices={Array.isArray(data?.readerVoices) ? data.readerVoices : []}
        initialPlatform={platformFilter}
      />

      {(collectableCount > 0 || wechatAccounts.length > 0) && (
        <div className="row wrap" style={{ gap: 10, marginTop: 12, alignItems: 'flex-start' }}>
          {collectableCount > 0 && <BatchCollectButton count={collectableCount} />}
          {wechatAccounts.length > 0 && (
            <details className="card" style={{ padding: '10px 14px', flex: '1 1 320px', minWidth: 0 }}>
              <summary className="small" style={{ cursor: 'pointer', fontWeight: 600 }}>
                {isEn ? 'Import Official Account articles' : '导入公众号竞对文章'}
              </summary>
              <div className="small muted" style={{ margin: '10px 0', lineHeight: 1.6 }}>
                {isEn
                  ? 'Official Account competitor articles can only be imported from exported JSON files.'
                  : '公众号没有可采的公开主页，竞对文章只能通过本地导出的 JSON 导入。'}
              </div>
              <ImportWechatArticles accounts={wechatAccounts} />
            </details>
          )}
        </div>
      )}

      <div id="all-posts" style={{ marginTop: 24 }}>
        <div id="growth" />
        <div className="grid grid-2" style={{ marginBottom: 20 }}>
          <Fold
            title={isEn ? 'Competitor Growth' : '竞对增长走势'}
            sub={isEn ? 'Net growth · One snapshot per crawl' : '7天净增 · 每次采集一个时点'}
            defaultOpen={true}
          >
            {Array.isArray(data?.growth) && data.growth.length > 0 ? (
              <div className="stack" style={{ gap: 8 }}>
                {data.growth.slice(0, 8).map((g: any, idx: number) => (
                  <div key={g.competitorId || idx} className="row-between small" style={{ padding: '6px 0', borderBottom: '1px solid var(--border)' }}>
                    <span style={{ fontWeight: 600 }}>{g.name || g.handle || '竞对'}</span>
                    <span className="mono">
                      {g.followers != null ? `${Number(g.followers).toLocaleString()} 粉` : '—'}
                      {typeof g.delta === 'number' && g.delta !== 0 ? (
                        <span style={{ marginLeft: 8, color: g.delta > 0 ? 'var(--green)' : 'var(--red)' }}>
                          {g.delta > 0 ? `+${g.delta.toLocaleString()}` : g.delta.toLocaleString()}
                        </span>
                      ) : null}
                    </span>
                  </div>
                ))}
              </div>
            ) : (
              <Empty
                text={
                  isEn
                    ? 'No competitor growth data yet — growth curves appear after at least two crawls.'
                    : '还没有可用于算增长的竞对数据——增长需要至少两次采集。采两轮（或等定时采集跑过两轮）后，这里就会出现曲线。'
                }
              />
            )}
          </Fold>

          <Fold
            title={isEn ? 'Crawl Logs' : '采集记录台账'}
            sub={isEn ? 'Time coverage per crawl · Past 30 runs' : '每次抓取覆盖的时间段 · 最近 30 次'}
            note={
              runs[0]?.ranAt ? (
                <span className="small muted hide-mobile">
                  {isEn ? `Latest ${relTime(runs[0].ranAt)}` : `最近一次 ${relTime(runs[0].ranAt)}`}
                </span>
              ) : undefined
            }
            defaultOpen={false}
          >
            <CollectionRuns
              rows={runs}
              emptyText={
                isEn
                  ? 'No crawl records yet — click "Crawl Competitors" above or run extension.'
                  : '还没有采集记录——点右上角「采集竞对」，或用插件采一次，这里会记下每批数据覆盖的时间段'
              }
              lang={lang}
            />
          </Fold>
        </div>

        <Card
          title={dict.competitors.topPostsTitle}
          sub={
            isEn
              ? `TOP ${topPosts.length} by engagement · 7d delta`
              : `按互动量取 TOP ${topPosts.length} · 每行带 7天增长`
          }
        >
          <CompetitorTopPosts
            topPosts={topPosts}
            snapsByPostMap={data?.snapsByPostMap || {}}
            postGrowth={data?.postGrowth || {}}
            windowLabel={isEn ? '7d' : '7天'}
          />
        </Card>
      </div>

      <div id="rival-voice" style={{ marginTop: 16 }} />
      <Card
        title={isEn ? '🗣 Competitor Audience Voice' : '🗣 同行读者原声'}
        sub={
          isEn
            ? 'What readers care about in rival comment sections'
            : '竞对作品评论区里读者在关心什么 · 先判断他们的读者是不是你的读者'
        }
      >
        <ReaderVoice
          comments={Array.isArray(data?.readerComments) ? data.readerComments : []}
          topics={Array.isArray(data?.readerTopics) ? data.readerTopics : []}
          kinds={data?.readerKinds || { question: 0, praise: 0, doubt: 0, wish: 0, other: 0 }}
          retentionDays={COMMENT_TEXT_PURGE_DAYS}
          emptyHint={
            isEn
              ? 'No competitor comments collected yet. Enable comment crawling in extension settings.'
              : '还没采到同行评论。在插件设置里打开「评论提问采集（竞对作品）」，然后到同行的作品详情页点侧栏的「读评论提问」。'
          }
        />
      </Card>
    </div>
  );
}

export default CompetitorsView;
