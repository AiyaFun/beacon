'use client';

import React, { useEffect, useMemo, useState } from 'react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { useRefreshVersion } from '@/lib/compat/next-navigation';
import { Overlay, DrawerCard } from '@/components/Overlay';

type TopicItem = {
  id: string;
  title: string;
  angle?: string;
  angleShape?: string;
  rationale?: string;
  totalScore?: number;
  scores?: Record<string, number>;
  sourceType?: string;
  sourceRef?: string;
  queue?: string;
  evidence?: string;
  windowHint?: string;
  blueSea?: boolean;
  state?: string;
  createdAt?: string;
};

type FilterKey = 'all' | 'rising' | 'video' | 'highfit' | 'fresh';

const PLATFORM_CHIPS = [
  { key: 'x', short: 'X', label: 'X / 海外', free: false },
  { key: 'youtube', short: 'Y', label: 'YouTube', free: true },
  { key: 'bilibili', short: 'B', label: 'B站', free: true },
  { key: 'zhihu', short: '知', label: '知乎 / 公众号', free: true },
  { key: 'xiaohongshu', short: '小', label: '小红书', free: false },
  { key: 'douyin', short: '抖', label: '抖音', free: false },
] as const;

const SOURCE_LABELS: Record<string, string> = {
  hot_cluster: '多榜共振',
  hotlist: '全网热榜',
  hot: '全网热榜',
  competitor: '对标爆款',
  evergreen: '常青高转化',
  inspiration: '灵感箱命中',
  reader_question: '评论区追问',
  comment: '评论区追问',
  'rival-comment': '同行评论痛点',
  calendar: '节点窗口',
  blue_sea: '蓝海抢跑',
  gap: '跨平台抢跑',
  recycle: '旧文回温',
  crossplat: '跨平台搬运',
  advisor: '智囊团建议',
  manual: '手动录入',
};

function parseClusterSources(raw: any): string[] {
  if (Array.isArray(raw)) return raw.map(String).filter(Boolean);
  if (typeof raw === 'string') {
    const t = raw.trim();
    if (t.startsWith('[')) {
      try {
        const arr = JSON.parse(t);
        if (Array.isArray(arr)) return arr.map(String).filter(Boolean);
      } catch {}
    }
    return t ? t.split(/[,，·\s]+/).filter(Boolean) : [];
  }
  return [];
}

function formatNowBadge(isEn: boolean) {
  const d = new Date();
  const mm = String(d.getMonth() + 1).padStart(2, '0');
  const dd = String(d.getDate()).padStart(2, '0');
  const hh = String(d.getHours()).padStart(2, '0');
  const min = String(d.getMinutes()).padStart(2, '0');
  const weeks = isEn
    ? ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat']
    : ['周日', '周一', '周二', '周三', '周四', '周五', '周六'];
  return `${mm}-${dd} ${weeks[d.getDay()]} · ${hh}:${min}${isEn ? '' : ' 版'}`;
}

function splitEvidence(raw?: string): string[] {
  if (!raw) return [];
  const trimmed = raw.trim();
  if (!trimmed) return [];
  if (trimmed.startsWith('[')) {
    try {
      const arr = JSON.parse(trimmed);
      if (Array.isArray(arr)) {
        return arr
          .map((x) => (typeof x === 'string' ? x : x?.title || x?.summary || x?.text || ''))
          .filter(Boolean)
          .slice(0, 4);
      }
    } catch {}
  }
  return trimmed
    .split(/\n+|[；;]/)
    .map((s) => s.trim())
    .filter((s) => s.length > 3)
    .slice(0, 4);
}

function buildAngles(topic: TopicItem, isEn: boolean) {
  const baseAngle = (topic.angle || '').trim();
  const items: Array<{ tag: string; text: string }> = [];
  if (baseAngle) {
    items.push({ tag: isEn ? 'Core' : '主切入', text: baseAngle });
  }
  items.push({
    tag: isEn ? 'Compare' : '对比',
    text: isEn
      ? `Compare "${topic.title}" with common alternatives using real metrics or pitfalls.`
      : `把「${topic.title.slice(0, 18)}」和主流方案放一张表里对比，直给结论和避坑点。`,
  });
  items.push({
    tag: isEn ? 'How-to' : '实操',
    text: isEn
      ? 'Give a 3-step reproducible workflow so readers can try it immediately.'
      : '拆成 3 步可复现流程，第一屏先放实测结果，再讲具体步骤。',
  });
  return items.slice(0, 3);
}

function hitPlatformsFor(topic: TopicItem): Set<string> {
  const txt = `${topic.title || ''} ${topic.sourceRef || ''} ${topic.evidence || ''} ${topic.angle || ''}`.toLowerCase();
  const hits = new Set<string>();
  if (txt.includes('x.com') || txt.includes('twitter') || txt.includes('grok') || txt.includes('开源') || txt.includes('agent')) hits.add('x');
  if (txt.includes('youtube') || txt.includes('视频') || txt.includes('实测')) hits.add('youtube');
  if (txt.includes('bilibili') || txt.includes('b站') || txt.includes('教程')) hits.add('bilibili');
  if (txt.includes('知乎') || txt.includes('公众号') || txt.includes('长文') || txt.includes('深度')) hits.add('zhihu');
  if (txt.includes('小红书') || txt.includes('图文') || txt.includes('清单')) hits.add('xiaohongshu');
  if (txt.includes('抖音') || txt.includes('短视频') || txt.includes('口播')) hits.add('douyin');
  if (hits.size === 0) {
    hits.add('zhihu');
    hits.add('xiaohongshu');
  }
  return hits;
}

export function HotTopicBoard({
  onSwitchClassic,
}: {
  onSwitchClassic?: () => void;
}) {
  const { lang } = useI18n();
  const isEn = lang === 'en';
  const router = useRouter();
  const refreshVer = useRefreshVersion();

  const [topics, setTopics] = useState<TopicItem[]>([]);
  const [readiness, setReadiness] = useState<any>(null);
  const [personaTags, setPersonaTags] = useState<string[]>([]);
  const [rivals, setRivals] = useState<string[]>([]);
  const [hotCountBySource, setHotCountBySource] = useState<Record<string, number>>({});
  const [loading, setLoading] = useState(true);
  const [generating, setGenerating] = useState(false);
  const [creatingFormat, setCreatingFormat] = useState<string | null>(null);
  const [toast, setToast] = useState<{ ok: boolean; text: string } | null>(null);

  const [filter, setFilter] = useState<FilterKey>('all');
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [mix, setMix] = useState({ shortPost: 3, longArticle: 1, video: 1 });
  const [selectedAngleIdx, setSelectedAngleIdx] = useState(0);

  // 同屏一键成稿抽屉状态
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [drawerDraftId, setDrawerDraftId] = useState<string | null>(null);
  const [drawerFormat, setDrawerFormat] = useState<'short' | 'long' | 'video'>('short');
  const [drawerText, setDrawerText] = useState('');
  const [drawerStreaming, setDrawerStreaming] = useState(false);
  const [drawerError, setDrawerError] = useState('');
  const [copied, setCopied] = useState(false);

  const loadBoard = async () => {
    setLoading(true);
    try {
      const [topicsRes, readyRes, personaRes, compRes, hotRes] = await Promise.all([
        api.get('/api/app/topics').catch(() => null),
        api.get('/api/app/topics/readiness').catch(() => null),
        api.get('/api/app/persona').catch(() => null),
        api.get('/api/app/competitors').catch(() => null),
        api.get('/api/app/public/hot').catch(() => null),
      ]);

      let list: TopicItem[] = Array.isArray(topicsRes?.topics) ? topicsRes.topics : [];
      // 如果账号下还没有生成过选题，自动把全网实时热点聚类映射成可直接点选的候选榜
      if (list.length === 0 && Array.isArray(hotRes?.clusters) && hotRes.clusters.length > 0) {
        list = hotRes.clusters.slice(0, 12).map((c: any, idx: number) => ({
          id: `hot_${c.id || idx}`,
          title: c.title,
          rationale: c.summary || '多平台正在同时发酵的热点话题，适合抢在主平台饱和前切入。',
          angle: c.summary ? `结合自身视角拆解：${c.summary.slice(0, 48)}` : '结合你的赛道给出实测/避坑结论',
          totalScore: Math.max(62, Math.min(98, Number(c.heat || 86 - idx * 2))),
          sourceType: 'hot_cluster',
          evidence: parseClusterSources(c.sources).join(' · '),
          windowHint: c.lifecycle === 'rising' ? '还在涨' : c.lifecycle === 'peak' ? '峰值窗口' : '已稳住',
          blueSea: c.lifecycle === 'rising',
          state: 'recommended',
        }));
      }
      setTopics(list);
      if (list.length > 0 && !list.some((t) => t.id === selectedId)) {
        setSelectedId(list[0].id);
      }

      if (readyRes && readyRes.ok !== false) setReadiness(readyRes);

      const card = personaRes?.card || personaRes?.persona || {};
      const tags: string[] = [];
      if (typeof card.identity === 'string' && card.identity.trim()) {
        tags.push(...card.identity.split(/[，,、/\s]+/).filter((x: string) => x.length >= 2).slice(0, 2));
      }
      if (Array.isArray(card.canDo)) tags.push(...card.canDo.slice(0, 2));
      if (Array.isArray(card.platforms)) tags.push(...card.platforms.slice(0, 2));
      setPersonaTags(Array.from(new Set(tags)).slice(0, 4));

      const compList = Array.isArray(compRes?.accounts)
        ? compRes.accounts
        : Array.isArray(compRes?.items)
          ? compRes.items
          : Array.isArray(compRes?.competitors)
            ? compRes.competitors
            : [];
      setRivals(
        compList
          .slice(0, 4)
          .map((c: any) => (c.handle ? (c.handle.startsWith('@') ? c.handle : `@${c.handle}`) : c.name))
          .filter(Boolean)
      );

      const counts: Record<string, number> = {};
      if (Array.isArray(hotRes?.clusters)) {
        counts.totalClusters = hotRes.clusters.length;
        for (const c of hotRes.clusters) {
          const srcs = parseClusterSources(c.sources);
          for (const s of srcs) {
            const k = String(s).toLowerCase();
            if (k.includes('youtube')) counts.youtube = (counts.youtube || 0) + 1;
            else if (k.includes('bili')) counts.bilibili = (counts.bilibili || 0) + 1;
            else if (k.includes('zhihu') || k.includes('wechat')) counts.zhihu = (counts.zhihu || 0) + 1;
            else if (k.includes('xhs') || k.includes('xiaohongshu')) counts.xiaohongshu = (counts.xiaohongshu || 0) + 1;
            else if (k.includes('douyin')) counts.douyin = (counts.douyin || 0) + 1;
            else counts.x = (counts.x || 0) + 1;
          }
        }
      }
      setHotCountBySource(counts);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadBoard();
  }, [refreshVer]);

  const filteredTopics = useMemo(() => {
    return topics.filter((t) => {
      if (filter === 'rising') return Boolean(t.blueSea) || t.queue === 'today' || (t.windowHint || '').includes('涨');
      if (filter === 'video') {
        const s = `${t.title} ${t.angle || ''} ${t.angleShape || ''}`;
        return /视频|实测|教程|拆解|演示|对比|脚本/.test(s) || (t.totalScore || 0) >= 78;
      }
      if (filter === 'highfit') return (t.totalScore || 0) >= 75;
      if (filter === 'fresh') return t.state !== 'accepted' && t.state !== 'rejected';
      return true;
    });
  }, [topics, filter]);

  const activeTopic = useMemo(() => {
    return filteredTopics.find((t) => t.id === selectedId) || filteredTopics[0] || null;
  }, [filteredTopics, selectedId]);

  const activeIndex = activeTopic ? filteredTopics.findIndex((t) => t.id === activeTopic.id) + 1 : 0;

  async function handleGenerate() {
    if (generating) return;
    setGenerating(true);
    setToast(null);
    try {
      const res = await api.post('/api/app/topics/generate', { mix });
      if (res && res.ok !== false) {
        setToast({ ok: true, text: isEn ? 'Fresh topics generated!' : '已为你刷新并生成最新爆款选题！' });
        await loadBoard();
      } else {
        setToast({ ok: false, text: res?.error || (isEn ? 'Generation failed' : '生成选题失败，请检查模型渠道或稍后重试') });
      }
    } finally {
      setGenerating(false);
    }
  }

  async function streamDraftContent(draftId: string, topicId?: string, angle?: string) {
    setDrawerStreaming(true);
    setDrawerError('');
    setDrawerText('');
    try {
      const res = await fetch('/api/studio/draft/stream', {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'content-type': 'application/json' },
        body: JSON.stringify({
          draftId,
          topicId: topicId && !topicId.startsWith('hot_') ? topicId : undefined,
          angle: angle || undefined,
        }),
      });
      if (!res.ok || !res.body) {
        const errJson = await res.json().catch(() => null);
        setDrawerError(errJson?.error || `生成失败 (${res.status})，可点击「进写作台精修」手动编辑`);
        return;
      }
      const reader = res.body.getReader();
      const decoder = new TextDecoder();
      let buf = '';
      let acc = '';
      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        buf += decoder.decode(value, { stream: true });
        const parts = buf.split('\n\n');
        buf = parts.pop() || '';
        for (const chunk of parts) {
          const lines = chunk.split('\n');
          let evName = '';
          let dataLine = '';
          for (const l of lines) {
            if (l.startsWith('event:')) evName = l.slice(6).trim();
            else if (l.startsWith('data:')) dataLine += l.slice(5).trim();
          }
          if (!dataLine || dataLine === '[DONE]') continue;
          try {
            const parsed = JSON.parse(dataLine);
            if (evName === 'error' || parsed?.error) {
              setDrawerError(parsed.error || '生成中断');
            } else if (typeof parsed?.text === 'string') {
              acc += parsed.text;
              setDrawerText(acc);
            } else if (typeof parsed === 'string') {
              acc += parsed;
              setDrawerText(acc);
            }
          } catch {}
        }
      }
    } catch (e: any) {
      setDrawerError(e?.message || '流式生成连接中断');
    } finally {
      setDrawerStreaming(false);
    }
  }

  async function handleCreateDraft(format: 'short' | 'long' | 'video' | 'studio') {
    if (!activeTopic || creatingFormat) return;
    setCreatingFormat(format);
    setToast(null);
    try {
      const isVirtualHot = activeTopic.id.startsWith('hot_');
      const platformMap = {
        short: 'xiaohongshu',
        long: 'wechat',
        video: 'douyin',
        studio: 'wechat',
      } as const;

      const pickedAngle = buildAngles(activeTopic, isEn)[selectedAngleIdx]?.text || activeTopic.angle || '';

      let draftId: string | null = null;
      if (!isVirtualHot) {
        const r = await api.post('/api/app/topics/accept', {
          id: activeTopic.id,
          topicId: activeTopic.id,
          platform: platformMap[format],
          createDraft: true,
        });
        if (r && r.ok !== false && r.draftId) {
          draftId = r.draftId;
        }
      }
      if (!draftId) {
        const created = await api.post('/api/app/studio/create-draft', {
          mode: 'blank',
          title: activeTopic.title,
          platform: platformMap[format],
        });
        if (created && created.ok !== false && (created.draftId || created.id)) {
          draftId = created.draftId || created.id;
        }
      }

      if (format === 'studio') {
        if (draftId) router.push(`/studio?draft=${encodeURIComponent(draftId)}`);
        else router.push(`/studio?title=${encodeURIComponent(activeTopic.title)}`);
        return;
      }

      // 同屏右侧打开流式初稿抽屉，不跳页
      setDrawerFormat(format);
      setDrawerDraftId(draftId);
      setDrawerOpen(true);
      setCopied(false);
      if (draftId) {
        await streamDraftContent(draftId, activeTopic.id, pickedAngle);
      } else {
        setDrawerError('草稿创建失败，请检查登录状态或进入写作台重试');
      }
    } finally {
      setCreatingFormat(null);
    }
  }

  async function handleCopyDraft() {
    if (!drawerText) return;
    try {
      await navigator.clipboard.writeText(drawerText);
      setCopied(true);
      setTimeout(() => setCopied(false), 1800);
    } catch {}
  }

  const readinessSources: Array<{ name: string; state: string; reason?: string; action?: { href: string; text: string } }> =
    Array.isArray(readiness?.sources) ? readiness.sources : [];

  const platformCards = useMemo(() => {
    const activeCount = readiness?.active ?? 0;
    return PLATFORM_CHIPS.map((p) => {
      const n = hotCountBySource[p.key] || 0;
      const connected = n > 0 || p.free || (p.key === 'x' && activeCount >= 2);
      return {
        ...p,
        connected,
        count: n,
        metricText: n > 0 ? `${n} 话题` : connected ? (p.free ? '实时监听' : `${topics.length || 0} 候选`) : '—',
        subText: connected
          ? (n > 0 ? `今日聚合 ${n} 条热点信号` : p.free ? '已免费接入公共榜单' : '按你的定位自动筛选')
          : `待接：点击绑定 ${p.label} 数据源`,
      };
    });
  }, [hotCountBySource, readiness, topics.length]);

  const evidenceList = activeTopic ? splitEvidence(activeTopic.evidence) : [];
  const angleList = activeTopic ? buildAngles(activeTopic, isEn) : [];

  return (
    <div className="htb-root">
      {/* 顶行：标题 + 版本时间 + 平台接入摘要 + 模式切换 */}
      <div className="htb-topbar">
        <div className="htb-title-group">
          <h1 className="htb-title">{isEn ? 'Today’s Viral Topics' : '今日爆款选题'}</h1>
          <span className="htb-time-pill">{formatNowBadge(isEn)}</span>
          <span className="htb-dot-pill is-on">
            <i className="htb-dot" />
            {isEn
              ? `${platformCards.filter((p) => p.connected).length}/${platformCards.length} platforms live`
              : `已接入 ${platformCards.filter((p) => p.connected).length}/${platformCards.length} 平台信号`}
          </span>
        </div>
        {onSwitchClassic && (
          <button type="button" className="btn btn-sm" onClick={onSwitchClassic}>
            {isEn ? 'Classic Workspace' : '切回完整工作台'}
          </button>
        )}
      </div>

      {/* 一行设定条：我的定位 + 对标账号 + 这次要出 + 「出选题」主按钮 */}
      <div className="htb-context-bar">
        <div className="htb-ctx-col">
          <div className="htb-ctx-label">{isEn ? 'My Positioning' : '我的定位'}</div>
          <div className="htb-chip-row">
            {(personaTags.length > 0 ? personaTags : ['AI 工具实测', '效率工作流', '干货拆解']).map((tag) => (
              <Link key={tag} href="/persona" className="htb-tag-chip">{tag}</Link>
            ))}
            <Link href="/persona" className="htb-tag-chip is-add">+ 调整</Link>
          </div>
        </div>

        <div className="htb-ctx-col">
          <div className="htb-ctx-label">{isEn ? 'Rival Accounts' : '对标账号'}</div>
          <div className="htb-chip-row">
            {rivals.length > 0 ? (
              rivals.map((r) => (
                <Link key={r} href="/competitors" className="htb-tag-chip">{r}</Link>
              ))
            ) : (
              <Link href="/competitors" className="htb-tag-chip is-add">+ 添加对标账号</Link>
            )}
          </div>
        </div>

        <div className="htb-ctx-col">
          <div className="htb-ctx-label">{isEn ? 'Output Mix' : '这次要出'}</div>
          <div className="htb-chip-row">
            <button
              type="button"
              className="htb-tag-chip"
              onClick={() => setMix((m) => ({ ...m, shortPost: m.shortPost >= 6 ? 1 : m.shortPost + 1 }))}
            >
              短帖 {mix.shortPost} 篇
            </button>
            <button
              type="button"
              className="htb-tag-chip"
              onClick={() => setMix((m) => ({ ...m, longArticle: m.longArticle >= 3 ? 0 : m.longArticle + 1 }))}
            >
              长文 {mix.longArticle} 篇
            </button>
            <button
              type="button"
              className="htb-tag-chip"
              onClick={() => setMix((m) => ({ ...m, video: m.video >= 3 ? 0 : m.video + 1 }))}
            >
              视频 {mix.video} 条
            </button>
          </div>
        </div>

        <div className="htb-ctx-cta">
          <button
            type="button"
            className="htb-generate-btn"
            onClick={handleGenerate}
            disabled={generating}
          >
            {generating ? (isEn ? 'Generating…' : '正在出选题…') : (isEn ? 'Generate Topics' : '出选题')}
          </button>
          <span className="htb-cta-note">
            {readiness ? `已点亮 ${readiness.active ?? 0}/${readiness.total ?? 8} 数据源` : '一键按定位重算热度榜'}
          </span>
        </div>
      </div>

      {toast && (
        <div className={`htb-toast${toast.ok ? ' is-ok' : ' is-err'}`}>
          <span>{toast.text}</span>
          <button type="button" onClick={() => setToast(null)}>×</button>
        </div>
      )}

      {/* 平台信号卡片条：已接实线卡，未接虚线卡 */}
      <div className="htb-source-grid">
        {platformCards.map((card) => (
          <Link
            key={card.key}
            href={card.connected ? '/hotlists' : '/extension'}
            className={`htb-source-card${card.connected ? ' is-connected' : ' is-pending'}`}
          >
            <div className="htb-source-head">
              <span className="htb-source-name">{card.label}</span>
              <span className={`htb-source-badge${card.connected ? ' is-on' : ''}`}>
                {card.connected ? (card.free ? '免费' : '已接') : '待接'}
              </span>
            </div>
            <div className="htb-source-val">{card.metricText}</div>
            <div className="htb-source-sub">{card.subText}</div>
          </Link>
        ))}
      </div>

      {/* 主工作区：左侧话题热度榜（60%） + 右侧详情与一键成稿（40%） */}
      <div className="htb-workspace">
        <section className="htb-list-pane">
          <div className="htb-pane-head">
            <strong className="htb-pane-title">{isEn ? 'Topic Heat Ranking' : '话题热度榜'}</strong>
            <div className="htb-filter-pills">
              {([
                ['all', '全部'],
                ['rising', '还在涨'],
                ['video', '适合视频'],
                ['highfit', '高匹配'],
                ['fresh', '没做过的'],
              ] as Array<[FilterKey, string]>).map(([key, label]) => (
                <button
                  key={key}
                  type="button"
                  className={`htb-filter-pill${filter === key ? ' active' : ''}`}
                  onClick={() => setFilter(key)}
                >
                  {label}
                </button>
              ))}
            </div>
          </div>

          {loading ? (
            <div className="htb-empty-box">
              <div className="skeleton" style={{ height: 56, marginBottom: 10 }} />
              <div className="skeleton" style={{ height: 56, marginBottom: 10 }} />
              <div className="skeleton" style={{ height: 56 }} />
            </div>
          ) : filteredTopics.length === 0 ? (
            <div className="htb-empty-box">
              <p style={{ marginBottom: 12, color: 'var(--text-2)' }}>
                {isEn ? 'No topics match this filter yet.' : '当前筛选下暂无候选选题，点右上角「出选题」立即生成。'}
              </p>
              <button type="button" className="btn btn-primary btn-sm" onClick={handleGenerate} disabled={generating}>
                {generating ? '生成中…' : '立即出选题'}
              </button>
            </div>
          ) : (
            <div className="htb-rank-list">
              {filteredTopics.map((item, idx) => {
                const isSelected = activeTopic?.id === item.id;
                const score = Math.round(item.totalScore || 72);
                const heatWidth = Math.max(18, Math.min(100, score));
                const sourceName = SOURCE_LABELS[item.sourceType || ''] || '热点信号';
                const hits = hitPlatformsFor(item);
                const isRising = Boolean(item.blueSea) || (item.windowHint || '').includes('涨') || item.queue === 'today';

                return (
                  <div
                    key={item.id}
                    role="button"
                    tabIndex={0}
                    className={`htb-rank-row${isSelected ? ' active' : ''}`}
                    onClick={() => setSelectedId(item.id)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter' || e.key === ' ') {
                        e.preventDefault();
                        setSelectedId(item.id);
                      }
                    }}
                  >
                    <div className="htb-rank-no">
                      <span className="htb-rank-idx">{idx + 1}</span>
                      <span className={`htb-rank-delta${isRising ? ' is-up' : ''}`}>
                        {idx < 2 ? '热' : isRising ? '↑' : '—'}
                      </span>
                    </div>

                    <div className="htb-rank-main">
                      <div className="htb-rank-title">{item.title}</div>
                      <div className="htb-rank-meta">
                        <span className={`htb-mini-pill${idx < 2 ? ' is-brand' : ' is-blue'}`}>{sourceName}</span>
                        <span className={`htb-mini-pill${isRising ? ' is-green' : ' is-gray'}`}>
                          {isRising ? '▲ 还在涨' : (item.windowHint || '稳态常青')}
                        </span>
                        {item.state === 'accepted' && <span className="htb-mini-pill is-gray">已采纳</span>}
                      </div>
                      <div className="htb-heat-track">
                        <div className="htb-heat-bar" style={{ width: `${heatWidth}%` }} />
                      </div>
                    </div>

                    <div className="htb-rank-platforms" aria-label="覆盖平台">
                      {PLATFORM_CHIPS.map((p) => (
                        <span key={p.key} className={`htb-plat-sq${hits.has(p.key) ? ' is-hit' : ''}`} title={p.label}>
                          {p.short}
                        </span>
                      ))}
                    </div>

                    <div className="htb-rank-score" title="综合推荐分">
                      {score}
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </section>

        {/* 右侧详情与一键成稿 */}
        <aside className="htb-detail-pane">
          {activeTopic ? (
            <div className="htb-detail-card">
              <div className="htb-detail-head">
                <span className="htb-detail-index">#{activeIndex} 详情</span>
                <h2 className="htb-detail-title">{activeTopic.title}</h2>
              </div>

              <div className="htb-why-box">
                <div className="htb-why-label">为什么值得做：</div>
                <p className="htb-why-text">
                  {activeTopic.rationale || '该话题在多个内容源同时出现且匹配你的账号定位，适合立刻切入给出差异化观点。'}
                </p>
              </div>

              {evidenceList.length > 0 && (
                <div className="htb-detail-sec">
                  <div className="htb-sec-label">代表信号 / 来源依据</div>
                  <div className="htb-evidence-list">
                    {evidenceList.map((ev, i) => (
                      <div key={i} className="htb-evidence-item">
                        {ev}
                      </div>
                    ))}
                  </div>
                </div>
              )}

              <div className="htb-detail-sec">
                <div className="htb-sec-label">可以从这几个角度写</div>
                <div className="htb-angle-list">
                  {angleList.map((ag, i) => (
                    <div
                      key={i}
                      role="button"
                      tabIndex={0}
                      className={`htb-angle-item${selectedAngleIdx === i ? ' is-picked' : ''}`}
                      onClick={() => setSelectedAngleIdx(i)}
                      onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') setSelectedAngleIdx(i); }}
                    >
                      <span className="htb-angle-tag">{ag.tag}</span>
                      <span className="htb-angle-text">{ag.text}</span>
                    </div>
                  ))}
                </div>
              </div>

              {readinessSources.some((s) => s.state === 'dormant') && (
                <div className="htb-detail-sec">
                  <div className="htb-sec-label">想让榜单更准？可顺手点亮</div>
                  <div className="htb-chip-row">
                    {readinessSources
                      .filter((s) => s.state === 'dormant' && s.action)
                      .slice(0, 3)
                      .map((s) => (
                        <Link key={s.name} href={s.action!.href} className="htb-tag-chip">
                          {s.name} →
                        </Link>
                      ))}
                  </div>
                </div>
              )}

              <div className="htb-action-bar">
                <button
                  type="button"
                  className="htb-act-btn is-primary"
                  disabled={Boolean(creatingFormat) || drawerStreaming}
                  onClick={() => handleCreateDraft('short')}
                >
                  {creatingFormat === 'short' ? '创建中…' : '做成短帖'}
                </button>
                <button
                  type="button"
                  className="htb-act-btn"
                  disabled={Boolean(creatingFormat) || drawerStreaming}
                  onClick={() => handleCreateDraft('long')}
                >
                  {creatingFormat === 'long' ? '创建中…' : '写长文'}
                </button>
                <button
                  type="button"
                  className="htb-act-btn"
                  disabled={Boolean(creatingFormat) || drawerStreaming}
                  onClick={() => handleCreateDraft('video')}
                >
                  {creatingFormat === 'video' ? '创建中…' : '做视频'}
                </button>
                <button
                  type="button"
                  className="htb-act-btn"
                  disabled={Boolean(creatingFormat)}
                  onClick={() => handleCreateDraft('studio')}
                >
                  进工作台精修
                </button>
              </div>
            </div>
          ) : (
            <div className="htb-detail-card">
              <div className="htb-empty-box">点击左侧任意话题，右侧立即查看切入角度并一键成稿。</div>
            </div>
          )}
        </aside>
      </div>

      {/* 同屏一键成稿抽屉：统一走 Overlay + DrawerCard */}
      {drawerOpen && activeTopic && (
        <Overlay
          variant="drawer"
          label={activeTopic.title}
          onClose={() => !drawerStreaming && setDrawerOpen(false)}
          closable={!drawerStreaming}
        >
          <DrawerCard
            title={
              <>
                <span className="badge badge-brand">
                  {drawerFormat === 'short' ? '短帖初稿' : drawerFormat === 'long' ? '长文初稿' : '视频脚本'}
                </span>
                <span>{activeTopic.title}</span>
              </>
            }
            onClose={!drawerStreaming ? () => setDrawerOpen(false) : undefined}
            closeDisabled={drawerStreaming}
            closeLabel="关闭"
            bodyStyle={{ display: 'flex', flexDirection: 'column' }}
            footerBetween
            footer={
              <>
                <div className="row wrap" style={{ gap: 8 }}>
                  <button
                    type="button"
                    className="btn btn-sm btn-primary"
                    disabled={!drawerText}
                    onClick={handleCopyDraft}
                  >
                    {copied ? '已复制 ✓' : '一键复制全文'}
                  </button>
                  {drawerDraftId && (
                    <button
                      type="button"
                      className="btn btn-sm"
                      disabled={drawerStreaming}
                      onClick={() => streamDraftContent(drawerDraftId, activeTopic.id, angleList[selectedAngleIdx]?.text)}
                    >
                      {drawerStreaming ? '生成中…' : '重新生成一版'}
                    </button>
                  )}
                </div>
                {drawerDraftId && (
                  <button
                    type="button"
                    className="btn btn-sm btn-brand-soft"
                    disabled={drawerStreaming}
                    onClick={async () => {
                      if (drawerText.trim()) {
                        await api.post('/api/app/studio/human-version', { draftId: drawerDraftId, content: drawerText }).catch(() => null);
                      }
                      setDrawerOpen(false);
                      router.push(`/studio?draft=${encodeURIComponent(drawerDraftId)}`);
                    }}
                  >
                    进写作台精修 / 配封面 →
                  </button>
                )}
              </>
            }
          >
            {drawerError && (
              <div className="banner error">{drawerError}</div>
            )}

            {drawerStreaming && !drawerText ? (
              <div className="empty" style={{ borderStyle: 'solid' }}>
                正在按你的定位与选定角度实时流式生成初稿…
              </div>
            ) : (
              <textarea
                className="htb-drawer-editor"
                style={{ flex: 1, minHeight: 320 }}
                value={drawerText}
                onChange={(e) => setDrawerText(e.target.value)}
                placeholder="初稿内容将在此实时生成，也可直接修改后复制发布…"
              />
            )}
          </DrawerCard>
        </Overlay>
      )}
    </div>
  );
}

export default HotTopicBoard;
