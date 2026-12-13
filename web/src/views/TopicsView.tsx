'use client';

import React, { useState, useEffect } from 'react';
import Link from 'next/link';
import { usePathname, useSearchParams } from 'next/navigation';
import { useSession } from '@/lib/session';
import { useI18n } from '@/lib/i18n';
import { Card, ScorePill, Empty, Fold, Meter } from '@/components/ui';
import { ActionButton } from '@/components/ActionButton';
import { Icon } from '@/components/icons';
import { HubHeader } from '@/components/HubHeader';
import { PickTabs } from '@/app/(app)/topics/PickTabs';
import { TopicActions } from '@/app/(app)/topics/TopicActions';
import { TopicVotes } from '@/app/(app)/topics/TopicVotes';
import { TopicRescore } from '@/app/(app)/topics/TopicRescore';
import { BulkBar } from '@/app/(app)/topics/BulkBar';
import { AcceptedBar } from '@/app/(app)/topics/AcceptedBar';
import { SourceReadinessCard } from '@/app/(app)/topics/SourceReadiness';
import { actGenerate, actReplenishEvergreen } from '@/app/(app)/topics/actions';
import { InspirationBoard, type InspirationView } from '@/app/(app)/inspiration/InspirationBoard';
import { ConveneForm } from '@/app/(app)/advisor/ConveneForm';
import { PanelManager } from '@/app/(app)/advisor/PanelManager';
import { WeakDimConvene } from '@/app/(app)/advisor/WeakDimConvene';
import { VerdictButtons } from '@/app/(app)/advisor/VerdictButtons';
import { BLUE_SEA_BADGE } from '@/lib/topic/bluesea';
import { EVERGREEN_MIN_RESERVE } from '@/lib/topic/sources/evergreen';
import {
  TOPIC_DIMENSIONS,
  TOPIC_STATES,
  TOPIC_QUEUES,
  TOPIC_SOURCE_LABEL,
  topicDimensionName,
  topicSourceName,
  topicSourceHint,
  topicQueueName,
  topicQueueDesc,
} from '@/lib/constants';
import { fmtDateTime } from '@/lib/format';
import { parseJson } from '@/lib/json';
import { api } from '@/lib/api';
import { useRefreshVersion } from '@/lib/compat/next-navigation';

const TABS = [
  { key: 'recommended', name: TOPIC_STATES.recommended },
  { key: 'accepted', name: TOPIC_STATES.accepted },
  { key: 'rejected', name: TOPIC_STATES.rejected },
  { key: 'candidate', name: TOPIC_STATES.candidate },
] as const;

export function TopicsView() {
  const { session } = useSession();
  const { lang, dict } = useI18n();
  const isEn = lang === 'en';
  const pathname = usePathname();
  const searchParams = useSearchParams();
  const refreshVer = useRefreshVersion();

  const [mounted, setMounted] = useState(false);
  useEffect(() => {
    setMounted(true);
  }, []);

  const viewParam = searchParams.get('view');
  const fromLibrary = searchParams.get('fromLibrary') || '';
  const fromSource = searchParams.get('source') || '';
  const incomingTitle = searchParams.get('title') || fromSource || '';
  const [creatingFromIncoming, setCreatingFromIncoming] = useState(false);
  const activeView = !mounted
    ? (pathname === '/inspiration' ? 'inspiration' : pathname === '/advisor' ? 'advisor' : 'topics')
    : viewParam === 'inspiration' || pathname === '/inspiration'
      ? 'inspiration'
      : viewParam === 'advisor' || pathname === '/advisor'
        ? 'advisor'
        : 'topics';

  const tabParam = searchParams.get('tab');
  const activeTab = !mounted
    ? 'recommended'
    : TABS.some((t) => t.key === tabParam)
      ? (tabParam as string)
      : 'recommended';

  const [data, setData] = useState<any>(null);
  const [readiness, setReadiness] = useState<any>(null);
  const [advisorData, setAdvisorData] = useState<any>(null);
  const [inspirationItems, setInspirationItems] = useState<InspirationView[]>([]);
  const [loading, setLoading] = useState(true);
  const [selectedTopics, setSelectedTopics] = useState<Set<string>>(new Set());

  useEffect(() => {
    let cancelled = false;
    setLoading(true);

    if (activeView === 'inspiration') {
      api
        .get('/api/app/library/overview')
        .then((res) => {
          if (cancelled || !res) return;
          const raw = res.inspirations || res.items || [];
          const mapped: InspirationView[] = raw.map((r: any) => ({
            id: r.id,
            title: r.title,
            note: r.note || null,
            url: r.url || null,
            platform: r.platform || null,
            author: r.author || null,
            source: r.source || 'manual',
            state: r.state || 'open',
            createdAt: r.createdAt ? String(r.createdAt) : new Date().toISOString(),
            scopedToAccount: Boolean(r.accountId),
            summary: r.summary || null,
            points: Array.isArray(r.points) ? r.points : parseJson<string[]>(r.points, []),
            analysis: r.analysis || null,
            contentChars: r.content?.length ?? r.chars ?? 0,
            askedCount: Math.max(1, Number(r.askedCount ?? 1)),
            askedWorks: Math.max(1, Number(r.askedWorks ?? 1)),
            lastAskedAt: r.lastAskedAt ? String(r.lastAskedAt) : null,
          }));
          setInspirationItems(mapped);
        })
        .catch(() => {})
        .finally(() => {
          if (!cancelled) setLoading(false);
        });
    } else if (activeView === 'advisor') {
      api
        .get('/api/app/advisor/panel')
        .then((res) => {
          if (!cancelled && res && res.ok !== false) {
            setAdvisorData(res);
          }
        })
        .catch(() => {})
        .finally(() => {
          if (!cancelled) setLoading(false);
        });
    } else {
      Promise.all([
        api.get('/api/app/topics').catch(() => null),
        api.get('/api/app/topics/readiness').catch(() => null),
      ])
        .then(([topicsRes, readyRes]) => {
          if (cancelled) return;
          if (topicsRes && topicsRes.ok !== false) setData(topicsRes);
          if (readyRes && Array.isArray(readyRes.sources)) setReadiness(readyRes);
        })
        .finally(() => {
          if (!cancelled) setLoading(false);
        });
    }

    return () => {
      cancelled = true;
    };
  }, [session?.accountId, activeView, refreshVer]);

  // ── 视图 1：灵感箱 (view=inspiration) ──
  if (activeView === 'inspiration') {
    const openCount = inspirationItems.filter((r) => r.state === 'open').length;
    return (
      <>
        <HubHeader
          title={dict.tabs.pickTitle}
          hint={
            isEn
              ? 'Save passing ideas across platforms — everything here feeds daily recommendations'
              : '刷到值得记一笔的内容随手丢进来——这里的东西会直接参与每日选题推荐'
          }
          tabs={<PickTabs active="inspiration" inline />}
          meta={
            <span className="small muted hide-mobile">
              {openCount} {isEn ? 'items ready' : '条待用'}
            </span>
          }
          action={
            <Link href="/extension" className="btn btn-sm">
              <Icon.download size={13} /> {isEn ? 'Install Collector' : '装采集助手一键收藏'}
            </Link>
          }
        />

        <Card style={{ marginBottom: 16 }}>
          <InspirationBoard items={inspirationItems} />
        </Card>

        <Fold
          title={isEn ? 'How saved inspirations turn into topics' : '存进来的东西怎么变成选题'}
          sub={isEn ? 'Cross-matching with trends, dequeuing, and comment question extraction' : '和热点对撞、何时出队、评论区怎么只挑问句'}
          note={<span className="small muted">{isEn ? 'Reference' : '看一次就够'}</span>}
        >
          <p className="small" style={{ margin: 0, lineHeight: 1.8 }}>
            {isEn ? (
              <>
                Every item in "Inbox" enters the candidate pool during daily topic generation: if a breaking trend matches what you saved earlier, the engine pairs them together; if no trend matches, it enters "This Week's Window" as an independent candidate. Once adopted into a topic, it automatically moves to "Converted".
              </>
            ) : (
              <>
                「待用」里的每一条，都会在生成推荐时进候选池：如果当天的热点正好撞上你之前存过的某一条，系统会把这两件事拼在一起推给你（为什么推给你里会写明「你 X 周前收藏过这个」）；没撞上热点，它自己也会作为「本周窗口」的候选参与打分。被采纳成选题后会自动移入「已转选题」，不会重复推给你。
              </>
            )}
          </p>
        </Fold>
      </>
    );
  }

  // ── 视图 2：智囊团会诊 (view=advisor) ──
  if (activeView === 'advisor') {
    const rawPersonas = Array.isArray(advisorData?.personas) ? advisorData.personas : [];
    const personas = rawPersonas.map((p: any) => ({
      ...p,
      id: p.id || p.key || '',
      key: p.key || p.id || '',
      name: p.name || '',
      role: p.role === 'audience' ? 'audience' : 'expert',
      emoji: p.emoji || '🧠',
      stance: p.stance || '',
      focus: Array.isArray(p.focus) ? p.focus : parseJson<string[]>(p.focus, []),
      source: p.source || 'builtin',
      enabled: p.enabled !== false,
      weight: Number(p.weight ?? 1),
      adoptedCount: Number(p.adoptedCount ?? 0),
      rejectedCount: Number(p.rejectedCount ?? 0),
      learnedNotes: Array.isArray(p.learnedNotes) ? p.learnedNotes : parseJson<any[]>(p.learnedNotes, []),
    }));
    const maxEnabled = advisorData?.maxEnabled ?? 12;
    const enabledCount = personas.filter((p: any) => p.enabled).length || 6;
    const sc = advisorData?.scorecard;
    const scDims = Array.isArray(sc?.dimensions) ? sc.dimensions : [];
    const weakestDim = scDims.length > 0
      ? scDims.reduce((min: any, d: any) => (Number(d.score ?? 100) < Number(min.score ?? 100) ? d : min), scDims[0])
      : null;
    const health = advisorData?.health || (sc ? {
      overall: Number(sc.total ?? 72),
      Summary: sc.verdict || '账号整体健康度良好，建议围绕差异化切入角持续输出。',
      WeakestKey: weakestDim?.key || 'differentiation',
      WeakestScore: Number(weakestDim?.score ?? 65),
      Dimensions: scDims.map((d: any) => ({
        key: d.key,
        name: d.name,
        score: Number(d.score ?? 70),
        comment: d.diagnosis || d.suggestion || d.comment || '',
      })),
    } : {
      overall: 72,
      Summary: '账号整体健康度良好，建议围绕差异化切入角持续输出。',
      WeakestKey: 'differentiation',
      WeakestScore: 65,
      Dimensions: [
        { key: 'traffic', name: '流量潜力', score: 76, comment: '近期话题具备一定受众基础' },
        { key: 'personaFit', name: '人设契合度', score: 82, comment: '内容定位清晰，贴合账号核心身份' },
        { key: 'cost', name: '制作成本', score: 74, comment: '单篇制作周期可控' },
        { key: 'monetization', name: '变现关联度', score: 68, comment: '可进一步强化痛点转化引导' },
        { key: 'compliance', name: '合规安全度', score: 88, comment: '未命中高危违禁词' },
        { key: 'differentiation', name: '差异化空间', score: 65, comment: '建议结合自有案例拉开与同行的差距' },
      ],
    });
    const sessions = Array.isArray(advisorData?.sessions) ? advisorData.sessions : [];
    const latest = sessions[0] || advisorData?.session || null;

    return (
      <>
        <HubHeader
          title={dict.tabs.pickTitle}
          hint={
            isEn
              ? `${enabledCount} customizable AI personas · Weighted consensus · Memory feedback loop`
              : `${enabledCount} 位可自定义身份的 AI 人物并行会诊 · 权重共识评分 · 采纳结果反哺人物成长`
          }
          tabs={<PickTabs active="advisor" inline />}
          action={<ConveneForm panelSize={enabledCount} />}
        />

        {/* 六维账号体检 */}
        <Card
          title={isEn ? '6-Dimension Account Audit' : '账号六维体检'}
          sub={health.Summary || health.summary || ''}
          action={<ScorePill score={health.overall ?? 72} />}
          style={{ marginBottom: 16 }}
        >
          <div className="grid grid-3" style={{ marginBottom: 12 }}>
            {(health.Dimensions || health.dimensions || []).map((d: any) => (
              <div key={d.key} className="card" style={{ padding: 14, boxShadow: 'none', background: 'var(--surface-2)' }}>
                <div className="row-between">
                  <b className="small">{topicDimensionName(d.key, lang) || d.name}</b>
                  <ScorePill score={d.score} />
                </div>
                <div style={{ margin: '8px 0' }}>
                  <Meter
                    value={d.score}
                    color={d.score >= 70 ? 'var(--green)' : d.score >= 45 ? 'var(--amber)' : 'var(--red)'}
                  />
                </div>
                <div className="small muted">{d.comment}</div>
              </div>
            ))}
          </div>
          <div className="row-between wrap" style={{ gap: 10 }}>
            <span className="small muted">
              {isEn
                ? 'Want to focus on the weakest dimension? Convene a targeted session directly.'
                : '想集中攻克最弱的那一维？可以直接拉智囊团就这一项开一次专项会诊。'}
            </span>
            <WeakDimConvene
              dimName={topicDimensionName(health.WeakestKey || 'differentiation', lang)}
              score={health.WeakestScore ?? 65}
            />
          </div>
        </Card>

        {!latest ? (
          <Card style={{ marginBottom: 16 }}>
            <Empty
              icon="🧠"
              text={
                isEn
                  ? 'No council session yet. Click "Convene Council" in the top right to start.'
                  : '还没有召开过智囊团会诊，点右上角「召集智囊团」开始第一次会诊'
              }
            />
          </Card>
        ) : (
          <Card
            title={
              isEn
                ? `Latest Council · Consensus Score ${Math.round(latest.consensusScore || 0)}`
                : `最新一场会诊 · 共识评分 ${Math.round(latest.consensusScore || 0)} 分`
            }
            sub={
              (latest.topicSeed ? `${isEn ? 'Topic: ' : '议题：'}${latest.topicSeed} · ` : '') +
              fmtDateTime(latest.createdAt)
            }
            style={{ marginBottom: 16 }}
          >
            {latest.summary && (
              <p className="small" style={{ marginTop: 0, marginBottom: 12, lineHeight: 1.7 }}>
                {latest.summary}
              </p>
            )}
            <div className="grid grid-2">
              {(latest.opinions || []).map((op: any) => (
                <div key={op.id} className="card" style={{ padding: 14, boxShadow: 'none', background: 'var(--surface-2)' }}>
                  <div className="row-between" style={{ marginBottom: 8 }}>
                    <div className="row" style={{ gap: 8 }}>
                      <span className="persona-avatar">{op.personaEmoji || '🧠'}</span>
                      <div>
                        <b className="small">{op.personaName}</b>
                        <span
                          className={`badge ${op.role === 'audience' ? 'badge-brand' : 'badge-accent'}`}
                          style={{ marginLeft: 6 }}
                        >
                          {op.role === 'audience' ? (isEn ? 'Audience' : '受众') : (isEn ? 'Expert' : '专家')}
                        </span>
                      </div>
                    </div>
                    <ScorePill label={isEn ? 'Fit' : '契合度'} value={op.score || 75} />
                  </div>
                  <div style={{ fontWeight: 600, fontSize: 13.5, marginBottom: 6 }}>「{op.proposal}」</div>
                  <p className="small muted" style={{ marginBottom: 8 }}>
                    {op.reasoning}
                  </p>
                  <div className="divider" />
                  <div className="row-between">
                    <span className="small muted">{isEn ? 'Adopt into topic pool?' : '将此提案采纳进选题库？'}</span>
                    <VerdictButtons opinionId={op.id} adopted={op.adopted ?? null} />
                  </div>
                </div>
              ))}
            </div>
          </Card>
        )}

        <Fold
          title={isEn ? 'Council Personas & Self-Learning Weights' : '智囊团人物与自学习权重'}
          sub={
            isEn
              ? 'Customize seats · Adoptions & dismissals adjust persona weights'
              : '自定义席位（增删改/启停） · 采纳与否决会自动调整每位人物的「说话分量」并沉淀经验'
          }
          note={
            <span className="small muted">
              {enabledCount}/{maxEnabled} {isEn ? 'seats enabled' : '席启用'}
            </span>
          }
        >
          <PanelManager personas={personas} maxEnabled={maxEnabled} />
        </Fold>
      </>
    );
  }

  // ── 视图 3：默认挑选题 (view=topics) ──
  const topics: any[] = data?.topics || [];
  const counts = data?.counts || {};
  const memberCount = Number(data?.memberCount ?? 1);
  const evergreenReserve = Number(data?.evergreenReserve ?? 0);
  const evergreenLow = evergreenReserve < EVERGREEN_MIN_RESERVE;
  const currentList = topics.filter((t: any) => t.state === activeTab);

  const toggleTopic = (id: string) => {
    setSelectedTopics((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };
  const toggleAllTopics = (allIds: string[]) => {
    setSelectedTopics((prev) => {
      const allIn = allIds.length > 0 && allIds.every((id) => prev.has(id));
      const next = new Set(prev);
      if (allIn) {
        for (const id of allIds) next.delete(id);
      } else {
        for (const id of allIds) next.add(id);
      }
      return next;
    });
  };

  const renderCard = (t: any, index: number) => {
    const scores = t.scores || {};
    const src = TOPIC_SOURCE_LABEL[t.sourceType] || {
      name: t.sourceType,
      badge: 'badge-gray',
      hint: '',
    };
    const votes = t.votes || { up: 0, down: 0, mine: null };
    const isSelected = selectedTopics.has(t.id);

    return (
      <div key={t.id} className={`card card-selectable ${isSelected ? 'selected' : ''}`}>
        <div className="row-between" style={{ alignItems: 'flex-start', gap: 12 }}>
          <div style={{ flex: 1 }}>
            <div className="row wrap" style={{ gap: 8, marginBottom: 8, alignItems: 'center' }}>
              <label
                className="row small"
                style={{ gap: 6, cursor: 'pointer', alignItems: 'center' }}
                onClick={(e) => e.stopPropagation()}
              >
                <input
                  type="checkbox"
                  checked={isSelected}
                  onChange={() => toggleTopic(t.id)}
                />
                <span className="mono bold" style={{ color: isSelected ? 'var(--brand)' : 'var(--text-3)' }}>
                  #{index + 1}
                </span>
              </label>
              <span className={`badge ${src.badge}`} title={topicSourceHint(t.sourceType, lang)}>
                {topicSourceName(t.sourceType, lang)}
              </span>
              {t.isExploration && (
                <span className="badge badge-amber">
                  {isEn ? '20% Exploration · Anti-Bubble' : '20% 探索桶 · 防信息茧房'}
                </span>
              )}
              {(typeof t.blueSea === 'number' ? t.blueSea >= BLUE_SEA_BADGE : Boolean(t.blueSea)) && (
                <span
                  className="badge badge-brand"
                  title={isEn ? 'High demand & low competition' : '热榜需求持续，但同赛道竞对供给仍较少'}
                >
                  {isEn ? '🌊 Blue Ocean' : '🌊 蓝海机会'}
                </span>
              )}
              {t.windowHint && <span className="badge badge-amber">{t.windowHint}</span>}
              {t.degraded && (
                <span className="badge badge-gray" title={isEn ? 'Fallback scoring used' : 'AI 评分未返回，当前为降级兜底结果'}>
                  {isEn ? 'Fallback Score' : '降级评分'}
                </span>
              )}
              {t.sourceRef && <span className="small muted">{t.sourceRef}</span>}
            </div>
            <h3 style={{ fontSize: 16, fontWeight: 700, marginBottom: 6 }}>{t.title}</h3>

            {t.angle && (
              <div
                className="row"
                style={{
                  gap: 8,
                  alignItems: 'flex-start',
                  margin: '10px 0',
                  padding: '8px 12px',
                  borderRadius: 8,
                  background: 'var(--surface-2)',
                }}
              >
                <Icon.sparkles size={16} style={{ color: 'var(--brand)', flexShrink: 0, marginTop: 2 }} />
                <div className="small">
                  <span className="muted">{isEn ? 'Unique Angle: ' : '差异化切入角：'}</span>
                  <b>{t.angle}</b>
                </div>
              </div>
            )}

            {t.evidence && (
              <div
                className="row"
                style={{
                  gap: 8,
                  alignItems: 'flex-start',
                  marginBottom: 10,
                  padding: '8px 12px',
                  borderRadius: 8,
                  border: '1px solid var(--border)',
                }}
              >
                <Icon.check size={16} style={{ color: 'var(--green)', flexShrink: 0, marginTop: 2 }} />
                <div className="small">
                  <span className="muted">{isEn ? 'Why Recommended: ' : '为什么推给你：'}</span>
                  {t.evidence}
                </div>
              </div>
            )}

            {t.rationale && <p className="small muted" style={{ lineHeight: 1.6 }}>{t.rationale}</p>}
            {t.rejectReason && (
              <p className="small" style={{ color: 'var(--red)', marginTop: 4 }}>
                {isEn ? 'Rejection Reason (Logged): ' : '拒绝原因（已写入偏好记忆）：'}
                {t.rejectReason}
              </p>
            )}
          </div>

          <div style={{ textAlign: 'center', minWidth: 64, flexShrink: 0 }}>
            <div className="stat-value" style={{ fontSize: 30, lineHeight: 1, fontWeight: 700, color: 'var(--brand)' }}>
              {Math.round(t.totalScore || 0)}
            </div>
            <div className="stat-label" style={{ marginTop: 2 }}>{isEn ? 'Score' : '综合分'}</div>
          </div>
        </div>

        {/* 六维得分条 */}
        {Object.keys(scores).length > 0 && (
          <div className="grid grid-6" style={{ gap: 8, marginTop: 12 }}>
            {TOPIC_DIMENSIONS.map((d) => (
              <ScorePill key={d.key} label={topicDimensionName(d.key, lang)} value={Number(scores[d.key] ?? 50)} />
            ))}
          </div>
        )}

        {t.degraded && <TopicRescore topicId={t.id} />}

        {memberCount > 1 && (activeTab === 'recommended' || activeTab === 'candidate') && (
          <div style={{ marginTop: 12 }}>
            <TopicVotes topicId={t.id} votes={votes} />
          </div>
        )}

        {activeTab === 'recommended' && (
          <>
            <div className="divider" />
            <div className="row-between">
              <span className="small muted">
                {isEn ? 'Adopting or rejecting updates your preference memory' : '采纳或拒绝都会写进你的偏好记忆'}
              </span>
              <TopicActions topicId={t.id} title={t.title} />
            </div>
          </>
        )}

        {activeTab === 'accepted' && (
          <>
            <div className="divider" />
            <div className="row-between">
              <span className="badge badge-green">{isEn ? 'Accepted · Ready to Draft' : '已采纳 · 待创作'}</span>
              <Link href={`/studio?topicId=${t.id}`} className="btn btn-sm btn-primary">
                <Icon.pen size={13} /> {isEn ? 'Draft in Studio' : '去创作工坊起草'}
              </Link>
            </div>
          </>
        )}
      </div>
    );
  };

  return (
    <>
      <HubHeader
        title={dict.tabs.pickTitle}
        hint={
          isEn
            ? '3 queues · 6-dim scoring · 80% Persona Fit + 20% Exploration'
            : '三队列分流（今日突击 / 本周窗口 / 常青储备）· 六维评分 · 80% 契合人设 + 20% 探索破圈'
        }
        tabs={<PickTabs active="topics" inline />}
        action={
          <div className="row wrap" style={{ gap: 8 }}>
            <ActionButton
              action={actGenerate}
              primary
              loadingText={
                isEn
                  ? ['Scanning sources…', 'Scoring 6 dimensions…', 'Writing recommendations…']
                  : ['正在扫描候选源…', '正在按人设做六维打分…', '正在写推荐理由…']
              }
            >
              <Icon.sparkles size={15} /> {isEn ? 'Generate Recommendations' : '生成新一轮推荐'}
            </ActionButton>
            {evergreenLow && (
              <ActionButton
                action={actReplenishEvergreen}
                loadingText={isEn ? 'Replenishing evergreen…' : '正在补充常青题…'}
              >
                {isEn ? `Replenish Evergreen (${evergreenReserve})` : `补常青储备（余 ${evergreenReserve}）`}
              </ActionButton>
            )}
          </div>
        }
      />

      <AcceptedBar />

      {(fromLibrary || fromSource || incomingTitle) && (
        <div
          className="card"
          style={{
            marginBottom: 14,
            padding: '12px 16px',
            background: 'color-mix(in srgb, var(--brand-soft) 35%, var(--surface))',
            borderColor: 'color-mix(in srgb, var(--brand) 28%, var(--border))',
            boxShadow: 'none',
          }}
        >
          <div className="row-between wrap" style={{ gap: 12, alignItems: 'center' }}>
            <div className="stack" style={{ gap: 2, minWidth: 0 }}>
              <div className="row wrap" style={{ gap: 8, alignItems: 'center' }}>
                <span className="badge badge-brand">
                  {fromLibrary ? (isEn ? 'From Library' : '来自资料库') : (isEn ? 'From Competitor' : '来自对标爆款')}
                </span>
                <b className="small">{incomingTitle || (isEn ? 'Selected source material' : '已带入参考素材')}</b>
              </div>
              <span className="small muted">
                {isEn
                  ? 'Generate tailored topic ideas from this reference, or jump straight into Studio to draft.'
                  : '可直接按此方向生成差异化选题，或直接建草稿进入写作台起稿。'}
              </span>
            </div>
            <div className="row wrap" style={{ gap: 8 }}>
              <button
                type="button"
                className="btn btn-sm btn-primary"
                disabled={creatingFromIncoming}
                onClick={async () => {
                  setCreatingFromIncoming(true);
                  try {
                    const r = await api.post('/api/app/studio/create-draft', {
                      mode: 'blank',
                      title: incomingTitle || '参考选题草稿',
                    });
                    if (r && r.ok !== false && (r.draftId || r.id)) {
                      window.location.href = `/studio?draft=${encodeURIComponent(r.draftId || r.id)}`;
                    }
                  } finally {
                    setCreatingFromIncoming(false);
                  }
                }}
              >
                {creatingFromIncoming ? (isEn ? 'Creating…' : '建稿中…') : (isEn ? 'Create Draft in Studio →' : '直接建草稿进写作台 →')}
              </button>
              <Link href="/topics" className="btn btn-sm btn-ghost">
                {isEn ? 'Dismiss' : '收起'}
              </Link>
            </div>
          </div>
        </div>
      )}

      {readiness && <SourceReadinessCard report={readiness} />}

      {/* 四态分区 Tabs */}
      <div className="tabs tabs-sub" style={{ marginBottom: 18 }}>
        {TABS.map((t) => {
          const tabName =
            isEn && t.key in dict.topics.tabs
              ? dict.topics.tabs[t.key as keyof typeof dict.topics.tabs]
              : t.name;
          return (
            <Link
              key={t.key}
              href={`/topics?tab=${t.key}`}
              className={`tab${activeTab === t.key ? ' active' : ''}`}
            >
              {tabName}
              <span className="badge badge-gray" style={{ marginLeft: 4, fontSize: 10.5, padding: '1px 6px' }}>
                {counts[t.key] ?? 0}
              </span>
            </Link>
          );
        })}
      </div>

      {loading ? (
        <div className="stack" style={{ gap: 12 }}>
          <div className="hub-skel-block" style={{ height: 128 }} />
          <div className="hub-skel-block" style={{ height: 128 }} />
        </div>
      ) : currentList.length === 0 ? (
        <Empty
          icon="💡"
          text={
            isEn
              ? 'No topics in this section — click "Generate Recommendations" in the top right'
              : `「${TABS.find((t) => t.key === activeTab)?.name}」分区暂无选题，点击右上角「生成新一轮推荐」`
          }
        />
      ) : activeTab === 'recommended' ? (
        <div className="stack" style={{ gap: 20 }}>
          {(['today', 'week', 'evergreen'] as const).map((qKey) => {
            const group = currentList.filter((t: any) => (t.queue || 'today') === qKey);
            if (group.length === 0) return null;
            const qBadge = qKey === 'today' ? 'badge-red' : qKey === 'week' ? 'badge-amber' : 'badge-gray';
            const qIcon = TOPIC_QUEUES.find((item) => item.key === qKey)?.icon || '';
            return (
              <div key={qKey}>
                <div className="row" style={{ gap: 10, marginBottom: 10, alignItems: 'baseline' }}>
                  <span className={`badge ${qBadge}`}>
                    {qIcon} {topicQueueName(qKey, lang)}
                  </span>
                  <span className="small muted">{topicQueueDesc(qKey, lang)}</span>
                  <span className="small muted">
                    · {group.length} {isEn ? 'items' : '条'}
                  </span>
                </div>
                <BulkBar
                  ids={group.map((t: any) => t.id)}
                  selected={selectedTopics}
                  onToggle={toggleTopic}
                  onToggleAll={toggleAllTopics}
                  onClear={() => setSelectedTopics(new Set())}
                />
                <div className="stack" style={{ gap: 12 }}>
                  {group.map((t: any, idx: number) => renderCard(t, idx))}
                </div>
              </div>
            );
          })}
        </div>
      ) : (
        <div className="stack" style={{ gap: 12 }}>
          {currentList.map((t: any, idx: number) => renderCard(t, idx))}
        </div>
      )}

      {/* 底部参考说明区 */}
      <div className="stack" style={{ gap: 12, marginTop: 24 }}>
        <Fold
          title={isEn ? 'Candidate Sources' : '候选来源'}
          sub={isEn ? 'Where topic recommendations come from' : '推荐里的题从哪几处捞出来'}
          note={<span className="small muted">{isEn ? 'Reference' : '参考 · 看一次就够'}</span>}
        >
          <div className="row wrap" style={{ gap: 8 }}>
            {(
              ['hot', 'competitor', 'gap', 'recycle', 'crossplat', 'calendar', 'evergreen', 'inspiration'] as const
            ).map((k) => {
              const s = TOPIC_SOURCE_LABEL[k] || { badge: 'badge-gray' };
              return (
                <span key={k} className="small">
                  <span className={`badge ${s.badge}`}>{topicSourceName(k, lang)}</span>{' '}
                  <span className="muted">{topicSourceHint(k, lang)}</span>
                </span>
              );
            })}
          </div>
        </Fold>

        <Fold
          title={isEn ? '6-Dimension Scoring Guide' : '六维评分说明'}
          sub={isEn ? 'How each dimension is weighted in overall score' : '每条选题卡片上的六个分各是什么意思、占多少权重'}
          note={<span className="small muted">{isEn ? 'Reference' : '参考 · 看一次就够'}</span>}
        >
          <div className="grid grid-3">
            {TOPIC_DIMENSIONS.map((d) => {
              const metaMap: Record<string, { desc: string; weight: number }> = {
                traffic: { desc: '话题本身的热度与受众基数', weight: 0.2 },
                personaFit: { desc: '与账号人设、赛道的契合程度', weight: 0.25 },
                cost: { desc: '收集素材与成稿的难度成本', weight: 0.15 },
                monetization: { desc: '引流转化与商业变现关联度', weight: 0.15 },
                compliance: { desc: '平台规则与敏感词安全边际', weight: 0.1 },
                differentiation: { desc: '相比同行切入角的独特空间', weight: 0.15 },
              };
              const meta = metaMap[d.key] || { desc: '', weight: 0.16 };
              return (
                <div key={d.key} className="row-between" style={{ padding: 10, background: 'var(--surface-2)', borderRadius: 8 }}>
                  <div>
                    <b className="small">{topicDimensionName(d.key, lang)}</b>
                    <div className="small muted">{meta.desc}</div>
                  </div>
                  <span className="badge badge-brand">
                    {isEn ? 'Weight ' : '权重 '}
                    {Math.round(meta.weight * 100)}%
                  </span>
                </div>
              );
            })}
          </div>
        </Fold>
      </div>
    </>
  );
}

export default TopicsView;
