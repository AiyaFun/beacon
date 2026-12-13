'use client';

import React, { useState, useEffect } from 'react';
import { useSearchParams } from 'next/navigation';
import { useSession } from '@/lib/session';
import { useI18n } from '@/lib/i18n';
import { HubHeader } from '@/components/HubHeader';
import { AssetTabs } from '@/components/AssetTabs';
import { PageTabs } from '@/components/PageTabs';
import { Card, Meter, Empty, Stat } from '@/components/ui';
import { Icon } from '@/components/icons';
import { PersonaEditor } from '@/app/(app)/persona/PersonaEditor';
import { MemoryEditor } from '@/app/(app)/persona/MemoryEditor';
import { MemoryAddForm } from '@/app/(app)/persona/MemoryAddForm';
import { VersionHistory, type VersionRow } from '@/app/(app)/persona/VersionHistory';
import { AccountManager } from '@/app/(app)/persona/AccountManager';
import { StyleAnalyzeButton } from '@/app/(app)/persona/StyleAnalyzeButton';
import { OptimizeMemoryButton } from '@/app/(app)/persona/OptimizeMemoryButton';
import { StyleCloneCard } from '@/app/(app)/persona/StyleCloneCard';
import { actUpdateMemory } from '@/app/(app)/persona/actions';
import { triggerSpaRefresh } from '@/lib/compat/next-navigation';
import { readPersona, personaCompleteness } from '@/lib/persona';
import type { FingerprintItem } from '@/lib/style';
import { MEMORY_TYPES, platformName } from '@/lib/constants';
import { relTime } from '@/lib/format';
import { api } from '@/lib/api';
import { useRefreshVersion } from '@/lib/compat/next-navigation';

type MemoryTypeKey = keyof typeof MEMORY_TYPES;

function confColor(c: number): string {
  if (c >= 0.7) return 'var(--green)';
  if (c >= 0.5) return 'var(--amber)';
  return 'var(--muted, #94a3b8)';
}

export function PersonaView() {
  const { session } = useSession();
  const { lang, dict } = useI18n();
  const isEn = lang === 'en';
  const searchParams = useSearchParams();
  const tabParam = searchParams.get('tab') || undefined;
  const refreshVer = useRefreshVersion();

  const [data, setData] = useState<any>(null);
  const [memQuery, setMemQuery] = useState('');
  const [togglingId, setTogglingId] = useState<string | null>(null);

  async function toggleMemoryActive(id: string, content: string, nextActive: boolean) {
    setTogglingId(id);
    try {
      await actUpdateMemory(id, content, nextActive);
      triggerSpaRefresh();
    } finally {
      setTogglingId(null);
    }
  }

  useEffect(() => {
    let cancelled = false;
    api
      .get('/api/app/persona')
      .then((res) => {
        if (!cancelled && res && res.ok !== false) {
          setData(res);
        }
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [session?.accountId, refreshVer]);

  const persona = data?.card ? readPersona(typeof data.card === 'string' ? data.card : JSON.stringify(data.card)) : readPersona('{}');
  const completeness = Number(data?.completeness ?? personaCompleteness(persona));
  const fingerprint = data?.fingerprint || { voice: [], format: [], topic: [] };
  const memories: any[] = data?.memories || [];
  const allAccounts: any[] = data?.accounts || session?.accounts || [];
  const stats = data?.stats || {};

  const versionRows: VersionRow[] = (data?.versions || []).map((v: any) => ({
    id: v.id,
    version: v.version,
    editedBy: v.editedBy || '',
    createdAt: v.createdAt ? String(v.createdAt) : new Date().toISOString(),
    identity: v.identity ?? '',
    audience: v.audience ?? '',
  }));

  const memoryTypeKeys = Object.keys(MEMORY_TYPES) as MemoryTypeKey[];
  const grouped = new Map<MemoryTypeKey, any[]>();
  for (const k of memoryTypeKeys) grouped.set(k, []);
  const qLower = memQuery.trim().toLowerCase();
  for (const m of memories) {
    if (qLower && !String(m.content || '').toLowerCase().includes(qLower)) continue;
    const k = m.type as MemoryTypeKey;
    if (grouped.has(k)) grouped.get(k)!.push(m);
  }
  const activeCount = memories.filter((m) => m.active).length;
  const activePrefs = memories.filter((m) => m.active && (m.type === 'preference' || m.type === 'performance'));
  const memThisWeek = Number(stats.memoriesThisWeek ?? 0);

  return (
    <>
      <HubHeader
        title={isEn ? 'Memory & Materials' : '记忆与素材'}
        hint={
          isEn
            ? 'Memory evolves with your account; suggestions from data, final persona is yours'
            : '记忆越用越懂你的账号；数据只提议，人设你说了算'
        }
        tabs={<AssetTabs active="persona" inline />}
      />

      <PageTabs
        variant="sub"
        initial={tabParam}
        tabs={[
          {
            key: 'persona',
            label: isEn ? 'Persona' : '人设',
            hint: isEn
              ? 'Identity & tone of voice — grounds recommendations and drafts'
              : '这个账号是谁、说话什么味道——推荐与初稿都以它为准',
            node: (
              <>
                <StyleCloneCard />
                <Card
                  title={dict.assets.personaTitle}
                  sub={data?.account?.name || session?.memberName}
                  style={{ marginBottom: 16 }}
                  action={
                    <div className="row" style={{ gap: 12, alignItems: 'center' }}>
                      <div className="stack" style={{ gap: 2, minWidth: 120 }}>
                        <div className="row-between">
                          <span className="small muted">{isEn ? 'Completeness' : '完善度'}</span>
                          <span className="small">
                            <b>{completeness}%</b>
                          </span>
                        </div>
                        <Meter value={completeness} />
                      </div>
                    </div>
                  }
                >
                  <VersionHistory rows={versionRows} />
                  <div className="stack" style={{ gap: 14 }}>
                    <div className="grid grid-2" style={{ gap: 14 }}>
                      <PersonaLine
                        icon="user"
                        label={isEn ? 'Identity' : '身份'}
                        value={persona.identity}
                        emptyText={isEn ? '(Not set)' : '（未填写）'}
                      />
                      <PersonaLine
                        icon="users"
                        label={isEn ? 'Target Audience' : '目标受众'}
                        value={persona.audience}
                        emptyText={isEn ? '(Not set)' : '（未填写）'}
                      />
                      <PersonaLine
                        icon="sparkles"
                        label={isEn ? 'Value Proposition' : '价值主张'}
                        value={persona.valueProp}
                        emptyText={isEn ? '(Not set)' : '（未填写）'}
                      />
                      <PersonaLine
                        icon="radar"
                        label={isEn ? 'Niche' : '赛道'}
                        value={persona.niche}
                        emptyText={isEn ? '(Not set)' : '（未填写）'}
                      />
                      <PersonaLine
                        icon="chat"
                        label={isEn ? 'Tone & Style' : '语气风格'}
                        value={persona.tone}
                        emptyText={isEn ? '(Not set)' : '（未填写）'}
                      />
                    </div>

                    <div className="divider" />

                    <PersonaBadges
                      label={isEn ? 'Can Do' : '能做'}
                      items={persona.canDo}
                      tone="green"
                      empty={isEn ? 'No boundaries defined' : '未定义内容边界'}
                    />
                    <PersonaBadges
                      label={isEn ? "Can't Do / Guardrails" : '不能做 / 红线'}
                      items={persona.cantDo}
                      tone="red"
                      empty={isEn ? 'No guardrails defined' : '未定义内容红线'}
                    />
                    <PersonaBadges
                      label={isEn ? 'Core Platforms' : '主战平台'}
                      items={(persona.platforms || []).map((p) => platformName(p))}
                      tone="brand"
                      empty={isEn ? 'No platform selected' : '未选择平台'}
                    />

                    <div className="divider" />
                    <PersonaEditor initial={persona} />
                  </div>
                </Card>

                <Card
                  title={isEn ? 'Style Fingerprint' : '风格指纹'}
                  sub={isEn ? 'Extracted automatically from top-performing content' : '从历史高表现内容自动提取'}
                  style={{ marginBottom: 16 }}
                >
                  <p className="small muted" style={{ marginTop: -6, marginBottom: 12 }}>
                    {isEn
                      ? 'Captures your consistent expression habits across 3 dimensions as implicit generation constraints.'
                      : '三层刻画你的稳定表达习惯，生成时作为隐性约束——让 AI 写出来更像你，而不是通用腔。'}
                  </p>
                  <div className="grid grid-3" style={{ gap: 12 }}>
                    <FingerprintLayer
                      title={isEn ? 'Voice Layer' : '语气层 voice'}
                      items={fingerprint.voice || []}
                      tone="brand"
                      lang={lang}
                    />
                    <FingerprintLayer
                      title={isEn ? 'Format Layer' : '结构层 format'}
                      items={fingerprint.format || []}
                      tone="accent"
                      lang={lang}
                    />
                    <FingerprintLayer
                      title={isEn ? 'Topic Layer' : '选题层 topic'}
                      items={fingerprint.topic || []}
                      tone="amber"
                      lang={lang}
                    />
                  </div>
                  <div style={{ marginTop: 12 }}>
                    <StyleAnalyzeButton />
                  </div>
                </Card>
              </>
            ),
          },
          {
            key: 'memory',
            label: isEn ? 'Memory' : '记忆',
            hint: isEn
              ? 'What AI has learned from your edits and data'
              : '系统从你的修改与数据里记住的东西：记住了什么、这周新记了什么、怎么优化',
            node: (
              <>
                <Card
                  title={isEn ? 'Long-term Memory' : '长期记忆'}
                  sub={
                    isEn
                      ? `${memories.length} total · ${activeCount} active`
                      : `共 ${memories.length} 条 · ${activeCount} 条已生效`
                  }
                  style={{ marginBottom: 16 }}
                >
                  <p className="small muted" style={{ marginTop: -6, marginBottom: 10 }}>
                    {isEn
                      ? 'Fully visible, editable, and deletable. Inferred memories require repeated observations before becoming active.'
                      : '全程可见、可编辑、可删除。推断类记忆需同类行为累计多次才会「生效」；生效的按「置信度 × 时间衰减」排队带入每次生成。'}
                  </p>
                  <div style={{ marginBottom: 14 }}>
                    <MemoryAddForm />
                  </div>

                  <div className="row-between wrap" style={{ gap: 8, marginBottom: 14, padding: '10px 12px', borderRadius: 8, background: 'var(--surface-2)' }}>
                    <span className="small muted">
                      {isEn
                        ? `🔄 Active Loop: ${activeCount} memories are live-injected into Studio, Multi-Publish & Viral Toolkit. Saving human edits auto-learns new habits.`
                        : `🔄 闭环已开启：当前 ${activeCount} 条生效记忆正实时注入「AI写稿 · 爆款工具箱 · 多平台改写」；在工坊保存人工改稿时也会自动提炼新偏好。`}
                    </span>
                    <input
                      className="input"
                      value={memQuery}
                      onChange={(e) => setMemQuery(e.target.value)}
                      placeholder={isEn ? 'Filter memories…' : '搜索记忆词条…'}
                      style={{ maxWidth: 200, fontSize: 12.5 }}
                    />
                  </div>

                  {memories.length === 0 ? (
                    <Empty
                      icon="🧠"
                      text={
                        isEn
                          ? 'No memories yet — adopted/rejected topics, edits, and recorded data will crystallize into memories'
                          : '还没有记忆——采纳/拒绝选题、改稿、登记数据都会沉淀成记忆'
                      }
                    />
                  ) : (
                    <div className="stack" style={{ gap: 18 }}>
                      {memoryTypeKeys.map((k) => {
                        const list = grouped.get(k) ?? [];
                        const meta = MEMORY_TYPES[k];
                        return (
                          <div key={k}>
                            <div className="row" style={{ gap: 8, marginBottom: 8, alignItems: 'baseline' }}>
                              <b className="small">{isEn ? meta.nameEn : meta.name}</b>
                              <span className="small muted">{isEn ? meta.descEn : meta.desc}</span>
                              <span className="badge badge-gray">{list.length}</span>
                            </div>
                            {list.length === 0 ? (
                              <div className="small muted" style={{ paddingLeft: 2 }}>
                                {isEn ? 'None yet' : '暂无'}
                              </div>
                            ) : (
                              <div className="stack" style={{ gap: 8 }}>
                                {list.map((m) => (
                                  <div
                                    key={m.id}
                                    className="card"
                                    style={{
                                      padding: 12,
                                      boxShadow: 'none',
                                      background: 'var(--surface-2)',
                                      opacity: m.active ? 1 : 0.62,
                                    }}
                                  >
                                    <div className="row-between" style={{ alignItems: 'flex-start', gap: 10 }}>
                                      <div style={{ flex: 1 }}>
                                        <div className="row" style={{ gap: 8, alignItems: 'center', marginBottom: 6 }}>
                                          <span className={`dot ${m.active ? 'dot-green' : 'dot-amber'}`} />
                                          {m.active ? (
                                            <span className="badge badge-green">{isEn ? 'Active' : '已生效'}</span>
                                          ) : (
                                            <span className="badge badge-gray">
                                              {isEn ? 'Observing, Inactive' : '观察中，未生效'}
                                            </span>
                                          )}
                                          <span className="small muted">
                                            {isEn
                                              ? `Hit ${m.hitCount || 1} time${(m.hitCount || 1) > 1 ? 's' : ''}`
                                              : `命中 ${m.hitCount || 1} 次`}
                                          </span>
                                          {m.updatedAt && (
                                            <span className="small muted">· {relTime(m.updatedAt)}</span>
                                          )}
                                        </div>
                                      </div>
                                      <button
                                        type="button"
                                        className="btn btn-sm"
                                        disabled={togglingId === m.id}
                                        onClick={() => toggleMemoryActive(m.id, m.content, !m.active)}
                                        style={{ fontSize: 11.5, padding: '2px 8px' }}
                                      >
                                        {m.active ? (isEn ? 'Pause' : '暂停生效') : (isEn ? 'Activate' : '立即启用')}
                                      </button>
                                    </div>
                                    <MemoryEditor id={m.id} content={m.content} />
                                    <div className="row" style={{ gap: 8, alignItems: 'center', marginTop: 10 }}>
                                      <span className="small muted" style={{ minWidth: 44 }}>
                                        {isEn ? 'Confidence' : '置信度'}
                                      </span>
                                      <div style={{ flex: 1, maxWidth: 180 }}>
                                        <Meter
                                          value={m.confidence ?? 0.5}
                                          max={1}
                                          color={confColor(m.confidence ?? 0.5)}
                                        />
                                      </div>
                                      <span className="small mono">
                                        {Math.round((m.confidence ?? 0.5) * 100)}%
                                      </span>
                                    </div>
                                  </div>
                                ))}
                              </div>
                            )}
                          </div>
                        );
                      })}
                    </div>
                  )}
                </Card>

                <Card
                  title={isEn ? 'Account Growth Summary' : '账号成长小结'}
                  sub={
                    isEn
                      ? `${memThisWeek} new memories learned this week · Rule-based aggregation, zero AI cost`
                      : `本周系统新记住 ${memThisWeek} 件事 · 规则聚合，不烧 AI 额度`
                  }
                  style={{ marginBottom: 16 }}
                >
                  <div className="grid-stats">
                    <Stat
                      label={isEn ? 'Persona Completeness' : '人设完善度'}
                      value={`${completeness}%`}
                      foot={
                        completeness >= 75
                          ? isEn
                            ? 'Qualified'
                            : '已达标'
                          : isEn
                            ? 'Keep refining'
                            : '继续完善'
                      }
                    />
                    <Stat
                      label={isEn ? 'Active Memories' : '已生效记忆'}
                      value={activeCount}
                      foot={isEn ? `Out of ${memories.length} total` : `共 ${memories.length} 条`}
                    />
                    <Stat
                      label={isEn ? 'Long-term Memory' : '长期记忆'}
                      value={memories.length}
                      foot={isEn ? `+${memThisWeek} this week` : `本周 +${memThisWeek}`}
                    />
                    <Stat
                      label={isEn ? 'Material Library' : '素材库'}
                      value={stats.materialCount ?? 0}
                      foot={isEn ? 'Distinctive materials' : '差异化原料'}
                      href="/material"
                    />
                  </div>
                  <div className="grid-stats">
                    <Stat
                      label={isEn ? 'Adopted Topics' : '采纳选题'}
                      value={stats.topicAccepted ?? 0}
                      foot={isEn ? 'Drafting / Published' : '含创作中/已发布'}
                      href="/topics"
                    />
                    <Stat
                      label={isEn ? 'Rejected Topics' : '拒绝选题'}
                      value={stats.topicRejected ?? 0}
                      foot={isEn ? 'Taste negative feedback' : '口味负反馈'}
                      href="/topics"
                    />
                    <Stat
                      label={isEn ? 'Drafts' : '草稿'}
                      value={stats.draftCount ?? 0}
                      foot={isEn ? 'Creative output' : '创作产出'}
                      href="/studio"
                    />
                    <Stat
                      label={isEn ? 'Published' : '已发布'}
                      value={stats.publishCount ?? 0}
                      foot={isEn ? 'Recorded publishes' : '登记的发布'}
                      href="/data"
                    />
                  </div>
                  {activePrefs.length > 0 ? (
                    <>
                      <div className="small muted" style={{ marginBottom: 8 }}>
                        {isEn
                          ? 'Active preferences & insights:'
                          : '已生效的偏好与结论（按置信度排队进注入位）：'}
                      </div>
                      <div className="stack" style={{ gap: 6 }}>
                        {activePrefs.slice(0, 5).map((p) => (
                          <div key={p.id} className="row" style={{ gap: 8, alignItems: 'center' }}>
                            <span className="dot dot-green" />
                            <span className="small" style={{ flex: 1 }}>
                              {p.content}
                            </span>
                            <span className="badge badge-gray" style={{ fontSize: 10 }}>
                              {Math.round((p.confidence ?? 0.5) * 100)}%
                            </span>
                          </div>
                        ))}
                      </div>
                    </>
                  ) : (
                    <div className="small muted">
                      {isEn
                        ? 'No active preferences yet — adopt/reject topics or express explicit preferences in chat to build your taste profile.'
                        : '还没有生效的偏好——多用几次「采纳/拒绝选题」和对话里的显式表态，系统会开始记住你的口味。'}
                    </div>
                  )}
                </Card>

                <Card
                  title={isEn ? 'Continuous Learning & Optimization' : '持续学习与优化'}
                  sub={
                    isEn
                      ? 'Memories grow sharper with use · Automated daily at 05:30, or trigger manually'
                      : '记忆越用越准 · 每天自动优化一次，也可手动触发'
                  }
                  style={{ marginBottom: 16 }}
                  action={
                    <span className="badge badge-brand">
                      <Icon.refresh size={13} /> {isEn ? 'Dedupe · Activate · Forget' : '去重 · 生效 · 遗忘'}
                    </span>
                  }
                >
                  <div className="stack" style={{ gap: 14 }}>
                    <p className="small muted" style={{ lineHeight: 1.7 }}>
                      {isEn
                        ? 'The system continuously deduplicates and merges memories, activates repeatedly verified insights, and decays unverified observations.'
                        : '系统会持续把记忆去重合并、让反复验证的结论「生效」、给久未复验的老旧观察降权遗忘（降权不删除，可随时恢复）。绩效回流后自动跑一轮（每日 05:30），用最新数据反哺；也可在这里立即优化。'}
                    </p>
                    <OptimizeMemoryButton />
                  </div>
                </Card>
              </>
            ),
          },
          {
            key: 'accounts',
            label: isEn ? 'Accounts' : '账号管理',
            hint: isEn
              ? 'Creator accounts in this workspace: create, switch, merge, archive'
              : '这个工作区里的创作账号：新建、切换、合并、归档',
            node: (
              <Card
                title={isEn ? 'My Accounts' : '我的账号'}
                sub={
                  isEn
                    ? `${allAccounts.filter((a) => (a.status || 'active') === 'active').length} active accounts`
                    : `${allAccounts.filter((a) => (a.status || 'active') === 'active').length} 个活跃账号`
                }
                style={{ marginBottom: 16 }}
              >
                <AccountManager
                  accounts={allAccounts.map((a: any) => ({
                    id: a.id,
                    name: isEn && (a.name === '我的账号' || !a.name) ? 'My Account' : a.name,
                    platform: a.platform,
                    platformLabel: platformName(a.platform, lang),
                    handle: a.handle || '',
                    status: a.status || 'active',
                    isCurrent: a.id === session?.accountId || Boolean(a.isCurrent),
                    draftCount: Number(a.draftCount ?? a._count?.drafts ?? 0),
                    publishCount: Number(a.publishCount ?? a._count?.publishRecords ?? 0),
                    personaScore: Number(a.personaScore ?? completeness),
                  }))}
                />
              </Card>
            ),
          },
        ]}
      />
    </>
  );
}

function PersonaLine({
  icon,
  label,
  value,
  emptyText,
}: {
  icon: keyof typeof Icon;
  label: string;
  value?: string;
  emptyText?: string;
}) {
  const IconCmp = Icon[icon];
  return (
    <div className="stack" style={{ gap: 4 }}>
      <div className="row" style={{ gap: 6, color: 'var(--brand)' }}>
        <IconCmp size={14} /> <span className="small" style={{ color: 'var(--muted, #94a3b8)' }}>{label}</span>
      </div>
      <div className="small" style={{ color: value ? 'var(--text)' : 'var(--muted, #94a3b8)' }}>
        {value || emptyText || '（未填写）'}
      </div>
    </div>
  );
}

function PersonaBadges({
  label,
  items,
  tone,
  empty,
}: {
  label: string;
  items: string[];
  tone: 'green' | 'red' | 'brand';
  empty: string;
}) {
  return (
    <div className="row" style={{ gap: 10, alignItems: 'baseline' }}>
      <span className="small muted" style={{ minWidth: 84 }}>
        {label}
      </span>
      {!items || items.length === 0 ? (
        <span className="small muted">{empty}</span>
      ) : (
        <div className="wrap" style={{ gap: 6 }}>
          {items.map((it, i) => (
            <span key={i} className={`badge badge-${tone}`}>
              {it}
            </span>
          ))}
        </div>
      )}
    </div>
  );
}

function FingerprintLayer({
  title,
  items,
  tone,
  lang,
}: {
  title: string;
  items: FingerprintItem[];
  tone: string;
  lang?: string;
}) {
  return (
    <div className="card" style={{ padding: 12, boxShadow: 'none', background: 'var(--surface-2)' }}>
      <div className="small muted" style={{ marginBottom: 8 }}>
        {title}
      </div>
      {!items || items.length === 0 ? (
        <span className="small muted">{lang === 'en' ? 'None extracted' : '暂无提取'}</span>
      ) : (
        <div className="stack" style={{ gap: 6 }}>
          {items.map((it, i) => (
            <div key={i} className="row" style={{ gap: 8, alignItems: 'center' }}>
              <span className={`badge badge-${tone}`}>{it.tag}</span>
              <div style={{ flex: 1, height: 4, borderRadius: 2, background: 'var(--border)' }}>
                <div
                  style={{
                    width: `${Math.round((it.score || 0) * 100)}%`,
                    height: '100%',
                    borderRadius: 2,
                    background: `var(--${tone})`,
                  }}
                />
              </div>
              <span className="small muted" style={{ minWidth: 32, textAlign: 'right' }}>
                {Math.round((it.score || 0) * 100)}%
              </span>
              {it.count > 1 && <span className="small muted">×{it.count}</span>}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

export default PersonaView;
