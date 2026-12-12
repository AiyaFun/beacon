import React, { useState, useEffect } from 'react';
import Link from 'next/link';
import { useSession } from '@/lib/session';
import { useI18n } from '@/lib/i18n';
import { Card, Empty } from '@/components/ui';
import { HubHeader } from '@/components/HubHeader';
import { PRESET_NICHES, normalizeNiche } from '@/lib/topic/niches';
import { evergreenBoard } from '@/lib/topic/evergreen';
import { upcomingNodes } from '@/lib/topic/calendar';
import { sourceBrandName, TOPIC_SOURCE_LABEL } from '@/lib/constants';
import { parseJson } from '@/lib/json';
import { api } from '@/lib/api';

export default function TopicsTodayView() {
  const { lang } = useI18n();
  const en = lang === 'en';
  const { session } = useSession();

  const [niche, setNiche] = useState<string>(() => {
    if (typeof window !== 'undefined') {
      const sp = new URLSearchParams(window.location.search);
      return normalizeNiche(sp.get('niche'));
    }
    return PRESET_NICHES[0];
  });

  const [nicheInput, setNicheInput] = useState(niche);
  const [clusters, setClusters] = useState<Array<{
    id: string;
    title: string;
    summary?: string;
    sources: string | string[];
    heat?: number;
    lifecycle?: string;
  }>>([]);

  const todayStr = new Date().toISOString().slice(0, 10);

  useEffect(() => {
    api.get('/api/app/public/hot').then((res) => {
      if (res && Array.isArray(res.clusters)) {
        setClusters(res.clusters);
      }
    }).catch(() => {});
  }, []);

  const handleNicheSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    const clean = normalizeNiche(nicheInput);
    setNiche(clean);
    if (typeof window !== 'undefined') {
      const url = new URL(window.location.href);
      url.searchParams.set('niche', clean);
      window.history.replaceState(null, '', url.toString());
    }
  };

  const handlePresetClick = (n: string) => {
    setNiche(n);
    setNicheInput(n);
    if (typeof window !== 'undefined') {
      const url = new URL(window.location.href);
      url.searchParams.set('niche', n);
      window.history.replaceState(null, '', url.toString());
    }
  };

  const evergreen = evergreenBoard(niche);
  const nodes = upcomingNodes(new Date(), 30).slice(0, 6);

  const life: Record<string, string> = en
    ? { rising: 'rising', peak: 'peak', decay: 'cooling', cooling: 'cooling', faded: 'faded' }
    : { rising: '上升中', peak: '峰值', decay: '降温', cooling: '降温', faded: '已退' };

  return (
    <div className="pub-page" style={{ maxWidth: 1040, margin: '0 auto', padding: '24px 16px 60px' }}>
      <HubHeader
        title={en ? `Today’s topics · ${todayStr}` : `今日选题榜 · ${todayStr}`}
        hint={
          en
            ? 'Cross-platform spreading topics + evergreen formulas + upcoming calendar nodes. Read-only, no login.'
            : '跨平台扩散中的话题 + 常青公式 + 三十天内的节点。免登录，只读。'
        }
      />

      <Card
        title={en ? 'Spreading across platforms right now' : '正在跨平台扩散的话题'}
        sub={
          en
            ? 'Same story trending on ≥2 sources. Get there before it reaches your platform.'
            : '同一件事已在两个以上榜单同时出现——它到你的平台之前，还有一段窗口'
        }
        style={{ marginBottom: 16 }}
      >
        {clusters.length === 0 ? (
          <Empty icon="📡" text={en ? 'Clustering has not run today yet.' : '今天的话题聚类还没跑过，稍后再来。'} />
        ) : (
          <div className="grid grid-2" style={{ gap: 10 }}>
            {clusters.map((c, i) => {
              const sources = Array.isArray(c.sources) ? c.sources : parseJson<string[]>(c.sources, []);
              const lifeStatus = c.lifecycle || 'rising';
              return (
                <div key={c.id || i} className="card" style={{ padding: 14, boxShadow: 'none', background: 'var(--surface-2)' }}>
                  <div className="row" style={{ gap: 8, alignItems: 'flex-start' }}>
                    <span className={`rank-num${i < 3 ? ' top' : ''}`}>{i + 1}</span>
                    <div style={{ flex: 1 }}>
                      <b style={{ fontSize: 14 }}>{c.title}</b>
                      {c.summary && <div className="small muted" style={{ marginTop: 4, lineHeight: 1.6 }}>{c.summary}</div>}
                      <div className="row wrap" style={{ gap: 4, marginTop: 8 }}>
                        {sources.map((s) => (
                          <span key={s} className="badge badge-gray">{sourceBrandName(s)}</span>
                        ))}
                        <span className={`badge ${lifeStatus === 'peak' ? 'badge-red' : lifeStatus === 'rising' ? 'badge-green' : 'badge-amber'}`}>
                          {life[lifeStatus] ?? lifeStatus}
                        </span>
                      </div>
                      <div className="small muted" style={{ marginTop: 8 }}>
                        {en
                          ? `Why today: on ${sources.length} charts at once, ${life[lifeStatus] ?? lifeStatus}.`
                          : `为什么是今天：${sources.length} 个榜单同时在榜，处于「${life[lifeStatus] ?? lifeStatus}」阶段。`}
                      </div>
                    </div>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </Card>

      <Card
        title={en ? `Evergreen formulas · ${niche}` : `常青题 · ${niche}`}
        sub={
          en
            ? 'Topics that never depend on trends. Most days have no hot topic; these carry those days.'
            : '不依赖任何热点的选题。大部分日子是没有热点的，靠这些撑'
        }
        action={
          <form onSubmit={handleNicheSubmit} className="row" style={{ gap: 6 }}>
            <input
              className="input"
              value={nicheInput}
              onChange={(e) => setNicheInput(e.target.value)}
              maxLength={20}
              placeholder={en ? 'your niche' : '换成你的赛道词'}
              style={{ width: 160 }}
            />
            <button type="submit" className="btn btn-sm">{en ? 'Switch' : '换赛道'}</button>
          </form>
        }
        style={{ marginBottom: 16 }}
      >
        <div className="row wrap" style={{ gap: 6, marginBottom: 12 }}>
          {PRESET_NICHES.map((n) => (
            <button
              key={n}
              type="button"
              onClick={() => handlePresetClick(n)}
              className={`badge ${n === niche ? 'badge-brand' : 'badge-gray'}`}
              style={{ cursor: 'pointer', border: 'none' }}
            >
              {n}
            </button>
          ))}
        </div>
        <div className="grid grid-2" style={{ gap: 10 }}>
          {evergreen.map((e) => (
            <div key={e.key} className="card" style={{ padding: 14, boxShadow: 'none', background: 'var(--surface-2)' }}>
              <b style={{ fontSize: 14 }}>{e.title}</b>
              <div className="small muted" style={{ marginTop: 6, lineHeight: 1.6 }}>{en ? 'Why it lasts: ' : '为什么常青：'}{e.why}</div>
              <span className={`badge ${TOPIC_SOURCE_LABEL.evergreen?.badge || 'badge-gray'}`} style={{ marginTop: 8 }}>
                {en ? TOPIC_SOURCE_LABEL.evergreen?.nameEn : TOPIC_SOURCE_LABEL.evergreen?.name}
              </span>
            </div>
          ))}
        </div>
      </Card>

      <Card
        title={en ? 'Calendar nodes in the next 30 days' : '三十天内的流量节点'}
        sub={en ? 'Predictable every year. Win by preparing early.' : '每年确定会来的节点，赢在提前量'}
        style={{ marginBottom: 16 }}
      >
        {nodes.length === 0 ? (
          <div className="small muted">{en ? 'No known node in the next 30 days.' : '未来 30 天没有已登记的节点。'}</div>
        ) : (
          <div className="stack" style={{ gap: 6 }}>
            {nodes.map((n) => (
              <div
                key={`${n.node.key}-${n.date.toISOString()}`}
                className="row-between"
                style={{ gap: 10, padding: '6px 0', borderTop: '1px solid var(--surface-2)' }}
              >
                <span>
                  <b>{n.node.name}</b> <span className="small muted">{n.node.why}</span>
                </span>
                <span className="small muted" style={{ whiteSpace: 'nowrap' }}>
                  {en ? `in ${n.daysUntil} days` : `还有 ${n.daysUntil} 天`}
                </span>
              </div>
            ))}
          </div>
        )}
      </Card>

      <Card style={{ textAlign: 'center' }}>
        <div className="stack" style={{ gap: 8, alignItems: 'center', padding: '8px 0' }}>
          <b>{en ? 'Five more sources need your account' : '还有五条来源，要认识你才算得出'}</b>
          <span className="small muted" style={{ maxWidth: 620, lineHeight: 1.7 }}>
            {en
              ? 'Opportunity gap, revived posts, cross-platform syndication, inspiration box and reader questions all depend on your own data. The wizard gets them running in about ten minutes.'
              : '抢跑窗口、旧文翻新、跨平台补发、灵感箱、读者提问——都要看你的主战平台、你的旧作和你的读者。登录后十分钟的开场向导把它们点亮。'}
          </span>
          <Link href={session ? '/onboarding' : '/login'} className="btn btn-primary btn-sm">
            {session ? (en ? 'Run the wizard' : '去跑开场向导') : (en ? 'Start free · 30 days Pro' : '免费开始 · 送 30 天标准版')}
          </Link>
        </div>
      </Card>
    </div>
  );
}
