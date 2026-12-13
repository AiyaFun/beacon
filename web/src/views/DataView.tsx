'use client';

import React, { useState, useEffect } from 'react';
import Link from 'next/link';
import { usePathname, useSearchParams } from 'next/navigation';
import { useSession } from '@/lib/session';
import { useI18n } from '@/lib/i18n';
import { HubHeader } from '@/components/HubHeader';
import { EffectTabs } from '@/components/insight/EffectTabs';
import { PageTabs } from '@/components/PageTabs';
import { Card, Stat, Meter, Empty, LinkButton, ConfidenceBadge } from '@/components/ui';
import { Icon } from '@/components/icons';
import { DataFilters } from '@/app/(app)/data/DataFilters';
import { PerformanceChart } from '@/app/(app)/data/PerformanceChart';
import { DataIllumination, type IlluminationSignal } from '@/app/(app)/data/DataIllumination';
import { OffscreenDataHint } from '@/app/(app)/data/OffscreenDataHint';
import { WeeklyReviewCard } from '@/app/(app)/data/WeeklyReviewCard';
import { Backfill } from '@/app/(app)/data/Backfill';
import { ImportPosts } from '@/app/(app)/data/ImportPosts';
import { ExportButton } from '@/app/(app)/data/ExportButton';
import { MetricsUpdater } from '@/app/(app)/data/MetricsUpdater';
import { AttachUrl } from '@/app/(app)/data/AttachUrl';
import { ReviewCell } from '@/app/(app)/data/ReviewCell';
import { PLATFORM_LIST, platformName } from '@/lib/constants';
import { AI_SOURCE_UNKNOWN_NOTE, AI_SOURCE_VERSION, aiSourceOf } from '@/lib/algorithm/ai-source';
import { fmtNum, fmtDate } from '@/lib/format';
import { api } from '@/lib/api';
import { useRefreshVersion } from '@/lib/compat/next-navigation';

export function DataView() {
  const { session } = useSession();
  const { lang, dict } = useI18n();
  const isEn = lang === 'en';
  const pathname = usePathname();
  const searchParams = useSearchParams();
  const refreshVer = useRefreshVersion();

  const viewParam = searchParams.get('view');
  const activeView =
    viewParam === 'genes' || pathname === '/genes'
      ? 'genes'
      : viewParam === 'algorithm' || pathname === '/algorithm'
        ? 'algorithm'
        : 'data';

  const rangeParam = (searchParams.get('range') || '30d') as '7d' | '30d' | 'all';
  const range: '7d' | '30d' | 'all' =
    rangeParam === '7d' || rangeParam === '30d' || rangeParam === 'all' ? rangeParam : '30d';
  const platformFilter = searchParams.get('platform') || 'all';
  const tabParam = searchParams.get('tab') || undefined;

  const [data, setData] = useState<any>(null);
  const [guardrails, setGuardrails] = useState<any>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    const qs = new URLSearchParams();
    qs.set('range', range);
    if (platformFilter && platformFilter !== 'all') qs.set('platform', platformFilter);

    Promise.all([
      api.get(`/api/app/data/overview?${qs.toString()}`).catch(() => null),
      api.get('/api/app/data/guardrails').catch(() => null),
    ])
      .then(([overviewRes, guardRes]) => {
        if (cancelled) return;
        if (overviewRes && overviewRes.ok !== false) setData(overviewRes);
        if (guardRes && guardRes.ok !== false) setGuardrails(guardRes);
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });

    return () => {
      cancelled = true;
    };
  }, [session?.accountId, range, platformFilter, refreshVer]);

  const records: any[] = data?.records || [];
  const stats = data?.stats || {};
  const availablePlatforms: string[] = data?.platforms || [];

  // ── 视图 1：爆款基因 (view=genes) ──
  if (activeView === 'genes') {
    const withViews = records.filter((r) => (r.metrics?.views ?? 0) > 0);
    const baselineViews = Number(stats.baselineViews ?? 0);
    const wins = withViews.filter((r) => (r.metrics?.views ?? 0) >= baselineViews && baselineViews > 0).length;
    const winRate = withViews.length >= 3 ? wins / withViews.length : null;

    return (
      <>
        <HubHeader
          title={dict.tabs.effectTitle}
          hint={
            isEn
              ? 'Dissect published content across source, platform, timing & angle to find your winning formula'
              : '按选题来源 / 平台 / 发布时段 / 切入角四个维度，算出你已发布内容的真实胜率'
          }
          tabs={<EffectTabs active="genes" inline />}
        />

        {withViews.length === 0 ? (
          <Empty
            icon="🧬"
            text={
              isEn
                ? 'No published content with view/play data yet. Publish a few posts and track performance to see your content gene profile here.'
                : '还没有带播放数据的已发布内容。发布几条并回流数据后，这里会长出你自己的基因画像。'
            }
            action={<LinkButton href="/data">{isEn ? 'Record post performance' : '去数据看板登记发布'}</LinkButton>}
          />
        ) : (
          <>
            <div className="grid grid-3" style={{ marginBottom: 16 }}>
              <Stat
                label={isEn ? 'Total Posts Analyzed' : '参与统计'}
                value={withViews.length}
                foot={isEn ? 'Posts with view data' : '有播放数据的作品'}
              />
              <Stat
                label={isEn ? 'Overall Win Rate' : '跑赢基线胜率'}
                value={winRate !== null ? `${Math.round(winRate * 100)}%` : '—'}
                foot={
                  winRate !== null
                    ? `${wins} / ${withViews.length} ${isEn ? 'posts beat baseline' : '条跑赢均播'}`
                    : isEn
                      ? 'Insufficient data (< 3 posts)'
                      : '样本还不够（不足 3 条暂不下结论）'
                }
              />
              <Stat
                label={isEn ? 'Win Rate Baseline' : '胜率口径'}
                value={isEn ? 'Beat Own Average' : '跑赢自己'}
                foot={
                  isEn
                    ? 'Post views ≥ your average on the same platform counts as a win'
                    : '该条播放 ≥ 你在同平台的均播，才算赢'
                }
              />
            </div>

            <Card style={{ marginBottom: 16, background: 'var(--surface-2)', boxShadow: 'none' }}>
              <p className="small" style={{ margin: 0, lineHeight: 1.8 }}>
                {isEn
                  ? 'Every metric on this page can be verified: Win rate = number of posts in this category beating your platform average ÷ total posts in this category. '
                  : '这一页的每个数都可以自己验算：胜率 = 该类里跑赢你同平台均播的条数 ÷ 该类总条数。'}
                <b>
                  {isEn
                    ? 'Categories with under 3 posts only show counts, not win rates'
                    : ' 不足 3 条的类别只报条数、不报胜率'}
                </b>
                {isEn
                  ? ' — winning 1 out of 2 is inconclusive, not a 50% win rate.'
                  : '——2 条里赢 1 条不是 50% 胜率，是没有结论。'}
              </p>
            </Card>
          </>
        )}
      </>
    );
  }

  // ── 视图 2：平台怎么想 / 算法教练 (view=algorithm) ──
  if (activeView === 'algorithm') {
    const algPlatform =
      platformFilter && platformFilter !== 'all' ? platformFilter : 'douyin';
    const aiSource = aiSourceOf(algPlatform);

    return (
      <>
        <HubHeader
          title={dict.tabs.effectTitle}
          hint={
            isEn
              ? 'Platform algorithm signals, credibility tiers & pre-publish checklists'
              : '各大平台的算法信号权重、可信度分级与发布前自查清单'
          }
          tabs={<EffectTabs active="algorithm" inline />}
        />

        <div
          className="row"
          style={{
            gap: 8,
            marginBottom: 14,
            padding: '10px 14px',
            background: 'var(--surface-2)',
            borderRadius: 10,
            alignItems: 'flex-start',
          }}
        >
          <Icon.shield size={16} />
          <span className="small muted">
            {isEn ? (
              <>
                Disclaimer: Platform algorithms are dynamic black boxes. Conclusions are presented by credibility tier (Official / Open Source / Consensus / Rumor) as directional suggestions, not virality guarantees. While drafting, get real-time diagnostics in{' '}
                <Link href="/studio" style={{ color: 'var(--brand)' }}>
                  Studio
                </Link>
                .
              </>
            ) : (
              <>
                免责：平台算法是黑盒且会变，本页结论按可信度分级呈现（官方披露 / 开源代码 / 行业共识 / 坊间传闻），仅为方向性建议，非「上热门」承诺。写稿时可在{' '}
                <Link href="/studio" style={{ color: 'var(--brand)' }}>
                  创作工坊
                </Link>{' '}
                获得逐条实时诊断与一键优化。
              </>
            )}
          </span>
        </div>

        <div className="tabs" style={{ marginBottom: 16 }}>
          {PLATFORM_LIST.map((p) => (
            <Link
              key={p.key}
              href={`/data?view=algorithm&platform=${p.key}`}
              className={`tab${p.key === algPlatform ? ' active' : ''}`}
            >
              {platformName(p.key, lang)}
            </Link>
          ))}
        </div>

        {aiSource && (
          <Card
            title={
              isEn
                ? `${platformName(algPlatform, lang)} · Ingestion by AI Search Engines`
                : `${platformName(algPlatform)} · 会不会被 AI 引擎抠走当答案`
            }
            sub={
              isEn
                ? `Third-party benchmarks · Data as of ${aiSource.asOf} · Read-only reference`
                : `第三方统计口径 · ${aiSource.asOf} 年数据 · 只读参考`
            }
            style={{ marginBottom: 16 }}
          >
            <div className="stack" style={{ gap: 10 }}>
              <div className="row wrap" style={{ gap: 8, alignItems: 'center' }}>
                {aiSource.coverage === 'yes' ? (
                  <>
                    <span className="badge badge-brand">
                      {isEn ? `${aiSource.engine} source` : `${aiSource.engine} 的信源`}
                    </span>
                    <ConfidenceBadge level={aiSource.confidence ?? ''} />
                  </>
                ) : (
                  <span className="badge badge-gray" title={AI_SOURCE_UNKNOWN_NOTE}>
                    {isEn ? 'Unverified' : '未核实'}
                  </span>
                )}
              </div>
              <div className="small" style={{ lineHeight: 1.6 }}>
                {aiSource.note}
              </div>
              {aiSource.caveat && (
                <div className="row" style={{ gap: 6, alignItems: 'flex-start' }}>
                  <Icon.info size={14} />
                  <span className="small">{aiSource.caveat}</span>
                </div>
              )}
              {aiSource.coverage === 'unknown' && (
                <div className="small muted" style={{ lineHeight: 1.6 }}>
                  {AI_SOURCE_UNKNOWN_NOTE}
                </div>
              )}
              <div className="small muted">
                {isEn
                  ? `Source: ${aiSource.source} · Year ${aiSource.asOf} · Table v${AI_SOURCE_VERSION}`
                  : `来源：${aiSource.source} · 口径 ${aiSource.asOf} 年 · 表版本 ${AI_SOURCE_VERSION}`}
              </div>
            </div>
          </Card>
        )}

        <Card
          title={isEn ? 'Pre-publish Checklist' : '发布前 Checklist'}
          sub={
            isEn
              ? `${platformName(algPlatform, lang)} Final Self-Check`
              : `${platformName(algPlatform)} 定稿自查`
          }
        >
          <div className="stack" style={{ gap: 10 }}>
            <div className="row" style={{ gap: 8, alignItems: 'flex-start' }}>
              <Icon.check size={16} />
              <div className="small">
                {isEn
                  ? 'Hook within the first 3 seconds / 2 lines: state the core conflict or direct benefit upfront.'
                  : '黄金前 3 秒 / 前两行钩子：直接亮出核心冲突或结果收益，决定了完播/完读地基。'}
              </div>
            </div>
            <div className="row" style={{ gap: 8, alignItems: 'flex-start' }}>
              <Icon.check size={16} />
              <div className="small">
                {isEn
                  ? 'Save & Share Triggers: include structured takeaways or checklists that readers want to bookmark.'
                  : '收藏与转发触发器：提供可直接照抄的清单、对比表或实操步骤，拉高高权重互动指标。'}
              </div>
            </div>
            <div className="divider" />
            <div className="row" style={{ gap: 8, alignItems: 'flex-start' }}>
              <Icon.check size={16} />
              <div className="small">
                {isEn
                  ? 'Avoid clickbait titles/covers, low-effort duplicate scraping, or coercive engagement tactics (Strictly penalized by platform rules, redline).'
                  : '避免标题党/封面党、搬运消重、诱导互动话术（平台明令处罚，红线级）'}
              </div>
            </div>
          </div>
        </Card>
      </>
    );
  }

  // ── 视图 3：默认数据看板 (view=data) ──
  const totalViews = Number(stats.totalViews ?? 0);
  const totalInteractions = Number(stats.totalInteractions ?? 0);
  const publishCount = Number(stats.publishCount ?? records.length);
  const adoptedPublished = Number(stats.adoptedPublished ?? 0);
  const viewsDeltaPct = stats.viewsDeltaPct ?? null;
  const northStar = stats.northStar ?? '0.0';
  const baselineViews = Number(stats.baselineViews ?? 0);
  const aboveBaselinePct = Number(stats.aboveBaselinePct ?? 0);
  const recAvg = Number(stats.recAvg ?? 0);
  const selfAvg = Number(stats.selfAvg ?? 0);
  const lift = stats.lift ?? null;
  const accounts = Number(stats.activeAccounts ?? 1);
  const totalRecords = Number(stats.totalRecords ?? records.length);

  const avgEngagementRate =
    totalViews > 0 ? (totalInteractions / totalViews) * 100 : null;

  const chartPoints = records.map((r: any) => ({
    date: r.publishedAt ? String(r.publishedAt).slice(0, 10) : '',
    views: Number(r.metrics?.views ?? 0),
    interactions:
      Number(r.metrics?.likes ?? 0) +
      Number(r.metrics?.comments ?? 0) +
      Number(r.metrics?.shares ?? 0) +
      Number(r.metrics?.collects ?? 0),
    title: r.title || '',
    platform: r.platform || '',
  }));

  const topPost = [...records].sort((a, b) => (b.metrics?.views ?? 0) - (a.metrics?.views ?? 0))[0];
  const topPostTitle = topPost?.title || '—';
  const highCollect = [...records].sort((a, b) => (b.metrics?.collects ?? 0) - (a.metrics?.collects ?? 0))[0];
  const highCollectTopic = highCollect?.title || '—';

  const displayRecords = records.slice(0, 8).map((r: any) => {
    const v = Number(r.metrics?.views ?? 0);
    const inter =
      Number(r.metrics?.likes ?? 0) +
      Number(r.metrics?.comments ?? 0) +
      Number(r.metrics?.shares ?? 0) +
      Number(r.metrics?.collects ?? 0);
    const synced = v > 0 || inter > 0;
    return {
      id: r.id,
      title: r.title || (isEn ? 'Untitled post' : '未命名作品'),
      views: v > 0 ? fmtNum(v) : '—',
      rate: v > 0 && inter > 0 ? `${((inter / v) * 100).toFixed(1)}%` : '—',
      synced,
    };
  });

  const maxAvg = Math.max(recAvg, selfAvg, 1);
  const recommendCount = records.filter((r) => r.fromRecommend).length;
  const selfCount = records.length - recommendCount;
  const hasBothSamples = recommendCount > 0 && selfCount > 0;
  const liftPositive = typeof lift === 'number' && lift > 0;

  return (
    <>
      <HubHeader
        title={dict.tabs.effectTitle}
        hint={
          isEn
            ? 'Track posts and growth across channels for the first 7 days'
            : '发布登记 + 多通道数据回流，看清每篇内容前 7 天的真实增长'
        }
        tabs={<EffectTabs active="data" inline />}
        action={<ExportButton range={range} platform={platformFilter} />}
      />

      <div style={{ marginBottom: 16 }}>
        <DataFilters platforms={availablePlatforms} range={range} platform={platformFilter} />
      </div>

      {/* 💡 顶部洞察提示条 */}
      <div className="insight-strip" style={{ marginBottom: 12 }}>
        <div>
          <strong>
            {records.length === 0
              ? isEn
                ? 'No posts match these filters'
                : '当前筛选下暂无作品'
              : isEn
                ? `${records.length} posts recorded`
                : `已收录 ${records.length} 篇作品`}
          </strong>
          <div className="small muted">
            {records.length === 0 && totalRecords > 0
              ? isEn
                ? `${totalRecords} posts are available under this account. Try changing the date range or platform.`
                : `账号下还有 ${totalRecords} 篇作品，可调整时间范围或平台查看。`
              : isEn
                ? avgEngagementRate === null
                  ? 'Sync views to calculate engagement rate.'
                  : `Average engagement rate is ${avgEngagementRate.toFixed(1)}%. Continuous sync refines persona style.`
                : avgEngagementRate === null
                  ? '回流播放数据后可计算互动率。'
                  : `所选作品平均互动率为 ${avgEngagementRate.toFixed(1)}%，持续回填将自动校准创作偏好。`}
          </div>
        </div>
        <Link href="/data?range=all" className="btn btn-sm">
          {isEn ? 'View All Time' : '查看全部时间'}
        </Link>
      </div>

      {/* 📊 核心分析两列网格 */}
      <div className="analytics-grid" style={{ marginBottom: 12 }}>
        <PerformanceChart points={chartPoints} />

        <aside className="surface insights">
          <span className="meta">{isEn ? 'Highlight' : '最值得关注'}</span>
          <div className="big-number">
            {avgEngagementRate === null ? '—' : `${avgEngagementRate.toFixed(1)}%`}
          </div>
          <div className="muted">
            {isEn
              ? 'Average post engagement rate'
              : `${platformFilter !== 'all' ? platformName(platformFilter, lang) : '所选'}作品平均互动率`}
          </div>
          <div className="stat-line">
            <span>{isEn ? 'Top Performer' : '表现最好'}</span>
            <strong>{topPostTitle}</strong>
          </div>
          <div className="stat-line">
            <span>{isEn ? 'High Collects' : '收藏更强'}</span>
            <strong>{highCollectTopic}</strong>
          </div>
          <div className="stat-line">
            <span>{isEn ? 'Next Action' : '下一步'}</span>
            <strong>{isEn ? 'Reuse Structure' : '复用结构'}</strong>
          </div>
          <Link
            href="/data?view=genes"
            className="btn btn-sm btn-primary"
            style={{ textAlign: 'center', textDecoration: 'none' }}
          >
            {isEn ? 'Generate Retrospective' : '生成复盘'}
          </Link>
        </aside>
      </div>

      {/* 📋 作品表现简表 */}
      <div className="surface records" style={{ marginBottom: 16 }}>
        <div className="record-row header">
          <span>{isEn ? 'Post' : '作品'}</span>
          <span className="record-number">{isEn ? 'Views' : '播放'}</span>
          <span className="record-number">{isEn ? 'Engagement Rate' : '互动率'}</span>
          <span>{isEn ? 'Status' : '状态'}</span>
        </div>
        {displayRecords.map((r) => (
          <div key={r.id} className="record-row">
            <strong
              className="record-title"
              style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}
              title={r.title}
            >
              {r.title}
            </strong>
            <span className="record-number" data-label={isEn ? 'Views' : '播放'}>
              {r.views}
            </span>
            <span className="record-number" data-label={isEn ? 'Engagement' : '互动率'}>
              {r.rate}
            </span>
            <span className={`record-status${r.synced ? '' : ' pending'}`}>
              {r.synced ? (isEn ? 'Synced' : '已回流') : isEn ? 'Pending' : '待回流'}
            </span>
          </div>
        ))}
        {displayRecords.length === 0 && (
          <div className="performance-empty">
            {isEn ? 'No posts match these filters.' : '当前筛选下暂无作品。'}
          </div>
        )}
      </div>

      {/* 数据点亮进度 */}
      <DataIllumination
        signals={
          [
            {
              key: 'posts',
              label: isEn ? 'Post Performance' : '作品表现数据',
              lit: totalRecords > 0,
              how: isEn
                ? 'Use extension to sync from post page, or log your first post manually below'
                : '装插件在作品页一键回填，或用下方「手动回填」登记第一条',
            },
            {
              key: 'history',
              label: isEn ? 'Historical Baseline' : '历史作品基线',
              lit: Number(stats.ownPostCount ?? 0) > 0,
              how: isEn
                ? 'Upload CSV via "Import History" below to establish benchmarks'
                : '用下方「导入历史作品」上传 CSV，建立你的历史水位',
            },
            {
              key: 'followers',
              label: isEn ? 'Follower Growth' : '粉丝增长数据',
              lit: false,
              how: isEn
                ? 'Sync via extension on follower analytics or profile page'
                : '在创作者后台「粉丝分析」页用插件回填；在自己的主页上点回填也能记下当天的粉丝数',
            },
            {
              key: 'audience',
              label: isEn ? 'Audience Demographics' : '受众画像',
              lit: false,
              how: isEn
                ? 'Sync via extension on creator audience analytics page'
                : '同上，创作者后台「粉丝/受众分析」页用插件回填',
            },
          ] satisfies IlluminationSignal[]
        }
      />

      <OffscreenDataHint
        totalForAccount={totalRecords}
        visible={records.length}
        range={range}
        platformFilter={platformFilter}
        elsewhere={data?.elsewhere || []}
      />

      <div className="grid-stats">
        <Stat
          label={isEn ? 'Total Views' : '总播放'}
          value={fmtNum(totalViews)}
          foot={
            viewsDeltaPct === null ? (
              range === 'all' ? (
                isEn ? (
                  'All backfilled data combined'
                ) : (
                  '全部已回填数据合计'
                )
              ) : isEn ? (
                'No prior period data'
              ) : (
                '上一周期无数据'
              )
            ) : (
              <span style={{ color: viewsDeltaPct >= 0 ? 'var(--green)' : 'var(--red)' }}>
                {isEn ? 'PoP ' : '环比 '}
                {viewsDeltaPct >= 0 ? '▲' : '▼'}
                {Math.abs(viewsDeltaPct)}%
              </span>
            )
          }
        />
        <Stat
          label={isEn ? 'Total Engagements' : '总互动量'}
          value={fmtNum(totalInteractions)}
          foot={isEn ? 'Likes + Comments + Shares + Saves' : '赞 + 评 + 转 + 藏'}
        />
        <Stat
          label={isEn ? 'Posts' : '发布篇数'}
          value={publishCount}
          foot={`${isEn ? 'Filtered · ' : '当前筛选 · '}${range === 'all' ? (isEn ? 'All' : '全部') : range}`}
        />
        <Stat
          label={isEn ? 'Adopted & Published' : '采纳并发'}
          value={adoptedPublished}
          foot={isEn ? 'From AI recommendations' : '来自 AI 推荐的篇数'}
        />
      </div>

      <PageTabs
        variant="sub"
        initial={tabParam}
        tabs={[
          {
            key: 'overview',
            label: isEn ? 'Overview' : '总览',
            hint: isEn
              ? 'Core metric + three guardrails with post-level performance below'
              : '一个核心指标 + 三条安全线，下面是每篇作品的真实表现',
            node: (
              <>
                <div className="grid-asym-left" style={{ marginBottom: 16 }}>
                  <Card
                    title={isEn ? 'Core Metrics & Guardrails' : '核心指标与安全线'}
                    sub={
                      isEn
                        ? 'One North Star metric + three critical guardrails'
                        : '一个核心指标 + 三条不能踩的安全线'
                    }
                  >
                    <div className="stat">
                      <div className="stat-label">
                        {isEn
                          ? 'North Star · Weekly adopted & published topics / active accounts'
                          : '核心指标 · 周均采纳并发布选题数 / 活跃账号'}
                      </div>
                      <div className="stat-value" style={{ color: 'var(--brand)' }}>
                        {northStar}
                      </div>
                      <div className="stat-foot">
                        {isEn
                          ? `${adoptedPublished} adopted & published ÷ ${accounts} active accounts`
                          : `${adoptedPublished} 篇采纳发布 ÷ ${accounts} 个活跃账号（当前筛选估算）`}
                      </div>
                    </div>
                    <div className="divider" />
                    <div className="stack" style={{ gap: 14 }}>
                      <div>
                        <div className="row-between" style={{ marginBottom: 4 }}>
                          <span className="small">
                            <b>{isEn ? 'Topic Clash Rate' : '撞题率'}</b>
                          </span>
                          <span className="badge badge-gray">
                            {isEn ? 'Pending' : '样本积累中'}
                          </span>
                        </div>
                        <div className="small muted">
                          {isEn
                            ? 'Calculated once competitor & recommendation samples accumulate'
                            : '需积累更多同赛道竞对与推荐样本后自动计算'}
                        </div>
                      </div>
                      <div>
                        <div className="row-between" style={{ marginBottom: 4 }}>
                          <span className="small">
                            <b>{isEn ? 'Above-Baseline Content %' : '超基线内容占比'}</b>
                          </span>
                          <span className="small mono" style={{ color: 'var(--brand)', fontWeight: 700 }}>
                            {aboveBaselinePct}%
                          </span>
                        </div>
                        <Meter value={aboveBaselinePct} color="var(--brand)" />
                        <div className="small muted" style={{ marginTop: 4 }}>
                          {isEn
                            ? `Baseline views: ${fmtNum(Math.round(baselineViews))} · Higher is better`
                            : `基线播放 ${fmtNum(Math.round(baselineViews))} · 越高越好`}
                        </div>
                      </div>
                      <div>
                        <div className="row-between" style={{ marginBottom: 4 }}>
                          <span className="small">
                            <b>{isEn ? 'Compliance False Positive Rate' : '合规误报率'}</b>
                          </span>
                          <span className="badge badge-gray">
                            {isEn ? 'Pending' : '样本积累中'}
                          </span>
                        </div>
                        <div className="small muted">
                          {isEn
                            ? 'Calculated after compliance check feedback accumulates'
                            : '在合规预检中反馈「误报」后自动统计误报率'}
                        </div>
                      </div>
                    </div>
                  </Card>

                  <Card
                    title={isEn ? 'Recommended vs Manual' : '推荐 vs 自选'}
                    sub={isEn ? 'Comparing average views to validate AI value' : '用平均播放看 AI 推荐到底值不值'}
                  >
                    {publishCount === 0 ? (
                      <Empty
                        icon="📊"
                        text={
                          isEn
                            ? 'No data under current filter. Change time range or log a post below.'
                            : '当前筛选下还没有数据，换个时间段或先在下方登记一条'
                        }
                      />
                    ) : (
                      <div className="stack" style={{ gap: 16 }}>
                        <div>
                          <div className="row-between" style={{ marginBottom: 4 }}>
                            <span className="small">
                              <b>{isEn ? 'AI Recommended' : 'AI 推荐'}</b>{' '}
                              <span className="muted">({recommendCount})</span>
                            </span>
                            <span className="small mono">{fmtNum(recAvg)}</span>
                          </div>
                          <Meter value={(recAvg / maxAvg) * 100} color="var(--brand)" />
                        </div>
                        <div>
                          <div className="row-between" style={{ marginBottom: 4 }}>
                            <span className="small">
                              <b>{isEn ? 'Manual Selection' : '自选选题'}</b>{' '}
                              <span className="muted">({selfCount})</span>
                            </span>
                            <span className="small mono">{fmtNum(selfAvg)}</span>
                          </div>
                          <Meter value={(selfAvg / maxAvg) * 100} color="var(--muted, #94a3b8)" />
                        </div>
                        <div className="divider" />
                        <div className="row-between">
                          <span className="small muted">
                            {isEn ? 'Recommended vs Manual Avg Views' : '推荐相对自选平均播放'}
                          </span>
                          {liftPositive ? (
                            <span className="badge badge-green" style={{ fontSize: 13 }}>
                              +{lift}%
                            </span>
                          ) : (
                            <span className="badge badge-gray" style={{ fontSize: 13 }}>
                              {hasBothSamples ? `${lift}%` : '—'}
                            </span>
                          )}
                        </div>
                      </div>
                    )}
                  </Card>
                </div>

                <Card
                  title={
                    <div className="row" style={{ gap: 8, alignItems: 'center' }}>
                      <Icon.chart size={20} style={{ color: 'var(--brand)' }} />
                      <span>{isEn ? 'Post Performance Details' : '发布效果与表现明细'}</span>
                    </div>
                  }
                  sub={
                    isEn
                      ? 'Performance per post · Auto-tunes preference memory'
                      : '每条已登记内容的真实表现 · 更新数据即触发学习'
                  }
                  style={{ marginBottom: 16 }}
                >
                  {records.length === 0 ? (
                    <Empty
                      icon="📥"
                      text={
                        isEn
                          ? 'No post records for current filter. Add one in the Input tab.'
                          : '当前筛选下没有发布记录，用「录入与导入」页签登记第一条'
                      }
                    />
                  ) : (
                    <div className="table-wrap">
                      <table className="table">
                        <thead>
                          <tr>
                            <th>{isEn ? 'Platform' : '平台'}</th>
                            <th>{isEn ? 'Published / Title' : '发布时间 / 标题'}</th>
                            <th style={{ textAlign: 'right' }}>{isEn ? 'Views' : '播放'}</th>
                            <th style={{ textAlign: 'right' }}>{isEn ? 'Likes' : '点赞'}</th>
                            <th style={{ textAlign: 'right' }}>{isEn ? 'Comments' : '评论'}</th>
                            <th style={{ textAlign: 'right' }}>{isEn ? 'Shares' : '转发'}</th>
                            <th style={{ textAlign: 'right' }}>{isEn ? 'Saves' : '收藏'}</th>
                            <th>{isEn ? 'Origin' : '来源'}</th>
                            <th>{isEn ? 'Review' : '复盘'}</th>
                            <th>{isEn ? 'Sync' : '更新'}</th>
                          </tr>
                        </thead>
                        <tbody>
                          {records.map((r: any) => {
                            const m = r.metrics || {};
                            return (
                              <tr key={r.id}>
                                <td>
                                  <span className="badge badge-gray">{platformName(r.platform, lang)}</span>
                                </td>
                                <td>
                                  <div style={{ fontWeight: 600 }}>{r.title || '—'}</div>
                                  <div className="small muted">
                                    {r.publishedAt ? fmtDate(r.publishedAt) : isEn ? 'Unscheduled' : '未填日期'}
                                  </div>
                                  {r.needsBackfill && <AttachUrl recordId={r.id} platform={r.platform} />}
                                </td>
                                <td className="mono" style={{ textAlign: 'right' }}>
                                  {m.views ? fmtNum(m.views) : '—'}
                                </td>
                                <td className="mono" style={{ textAlign: 'right' }}>
                                  {m.likes ? fmtNum(m.likes) : '—'}
                                </td>
                                <td className="mono" style={{ textAlign: 'right' }}>
                                  {m.comments ? fmtNum(m.comments) : '—'}
                                </td>
                                <td className="mono" style={{ textAlign: 'right' }}>
                                  {m.shares ? fmtNum(m.shares) : '—'}
                                </td>
                                <td className="mono" style={{ textAlign: 'right' }}>
                                  {m.collects ? fmtNum(m.collects) : '—'}
                                </td>
                                <td>
                                  {r.fromRecommend ? (
                                    <span className="badge badge-brand">{isEn ? 'AI Rec' : 'AI 推荐'}</span>
                                  ) : (
                                    <span className="badge badge-gray">{isEn ? 'Manual' : '自选'}</span>
                                  )}
                                </td>
                                <td>
                                  <ReviewCell publishId={r.id} stored={r.storedReview || null} />
                                </td>
                                <td>
                                  <MetricsUpdater recordId={r.id} current={m} />
                                </td>
                              </tr>
                            );
                          })}
                        </tbody>
                      </table>
                    </div>
                  )}
                </Card>
              </>
            ),
          },
          {
            key: 'review',
            label: isEn ? 'Weekly Review' : 'AI 周复盘',
            hint: isEn ? 'Weekly performance diagnosis and memory feedback' : '每周表现诊断与记忆反哺',
            node: (
              <WeeklyReviewCard
                initial={data?.weekly || null}
                sampleCount={records.length}
                memories={data?.memories || []}
              />
            ),
          },
          {
            key: 'input',
            label: isEn ? 'Log & Import' : '录入与导入',
            hint: isEn
              ? 'Manually backfill a published post or import historical CSV'
              : '手动登记一条已发布作品，或批量导入历史作品 CSV',
            node: (
              <div className="stack" style={{ gap: 16 }}>
                <Card
                  title={isEn ? 'Manual Backfill' : '手动回填单篇作品'}
                  sub={
                    isEn
                      ? 'Paste a post link or log performance metrics manually'
                      : '贴入作品链接或手动登记播放、点赞、评论、收藏数据'
                  }
                >
                  <Backfill />
                </Card>
                <Card
                  title={isEn ? 'Import Historical Works (CSV)' : '批量导入历史作品 (CSV)'}
                  sub={
                    isEn
                      ? 'Upload creator backend export CSV to build your baseline'
                      : '上传创作者后台导出的作品明细表，建立你的历史水位基线'
                  }
                >
                  <ImportPosts />
                </Card>
              </div>
            ),
          },
        ]}
      />
    </>
  );
}

export default DataView;
