'use client';

import React, { useEffect, useState } from 'react';
import Link from 'next/link';
import { api } from '@/lib/api';
import { platformName } from '@/lib/constants';
import { actAdaptMultiPlatform, actCreatePublishPlan } from '@/app/(app)/publish/actions';
import { actCheck } from '@/app/(app)/compliance/actions';

export type AIWorkflowIntent =
  | { kind: 'publish'; platforms: string[]; topic: string }
  | { kind: 'toolkit'; topic: string }
  | { kind: 'topics'; query: string }
  | { kind: 'compliance'; text: string }
  | { kind: 'settings'; focus: string };

const PLATFORM_KEYWORDS: Array<{ key: string; words: string[] }> = [
  { key: 'xiaohongshu', words: ['小红书', 'xhs', '红书', 'xiaohongshu'] },
  { key: 'wechat', words: ['公众号', '微信文章', '公号', 'wechat'] },
  { key: 'douyin', words: ['抖音', 'douyin'] },
  { key: 'shipinhao', words: ['视频号', 'shipinhao'] },
  { key: 'zhihu', words: ['知乎', 'zhihu'] },
  { key: 'bilibili', words: ['b站', '哔哩哔哩', 'bilibili'] },
  { key: 'toutiao', words: ['头条', '今日头条', 'toutiao'] },
  { key: 'baijiahao', words: ['百家号', 'baijiahao'] },
  { key: 'weibo', words: ['微博', 'weibo'] },
  { key: 'kuaishou', words: ['快手', 'kuaishou'] },
  { key: 'x', words: ['推特', 'twitter', '发x', '发 x'] },
  { key: 'youtube', words: ['youtube', '油管'] },
];

export function detectWorkflowIntent(raw: string): AIWorkflowIntent | null {
  const text = raw.trim();
  if (!text) return null;
  const lower = text.toLowerCase();

  // 1. 自媒体爆款工具箱（标题PK / 黄金前3秒 / 爆款拆解仿写 / 7天排期）
  if (/(工具箱|爆款标题|起标题|标题pk|黄金3秒|黄金前3秒|开头钩子|拆解爆款|爆款拆解|仿写|排期日历|7天排期|一周排期|断更)/i.test(text)) {
    return { kind: 'toolkit', topic: text };
  }

  // 2. 合规/防限流/防封检测
  if (/(合规|敏感词|违禁词|限流|防封|封号|查重|违规)/.test(text)) {
    return { kind: 'compliance', text };
  }

  // 2. 插件/设置/配置/环境引导
  if (/(设置|配置|插件|扩展|密钥|key|定时|工作流|安装|怎么用|新手|引导|绑定)/.test(lower) && !/(发布|发一篇|写一篇|帮我发)/.test(text)) {
    return { kind: 'settings', focus: text };
  }

  // 3. 发布 / 写内容到指定平台或多平台
  const matchedPlatforms: string[] = [];
  for (const item of PLATFORM_KEYWORDS) {
    if (item.words.some((w) => lower.includes(w))) {
      matchedPlatforms.push(item.key);
    }
  }
  const wantsPublish = /(发布|发一篇|发条|发个|写一篇|帮我写|帮我发|一稿多发|多平台|起稿|草稿)/.test(text);
  if (wantsPublish || matchedPlatforms.length > 0) {
    const platforms =
      matchedPlatforms.length > 0
        ? matchedPlatforms
        : /(多平台|全平台|一键分发|一稿多发)/.test(text)
          ? ['xiaohongshu', 'wechat', 'douyin']
          : ['xiaohongshu'];
    // 提取主题词
    let topic = text
      .replace(/(我要|帮我|我想|请|一键|直接|去|发一篇|发布到|发布|发条|发个|写一篇|写个|生成|关于|主题是|内容是)/g, ' ')
      .replace(/(小红书|公众号|抖音|视频号|知乎|B站|哔哩哔哩|今日头条|头条|百家号|微博|快手|多平台|全平台)/gi, ' ')
      .replace(/[，。,.：:！？!?]+/g, ' ')
      .trim();
    if (topic.length < 2) topic = '';
    return { kind: 'publish', platforms, topic };
  }

  // 4. 找选题 / 热点
  if (/(选题|热点|爆款|今天写什么|写啥|灵感)/.test(text)) {
    return { kind: 'topics', query: text };
  }

  return null;
}

export function AIActionCard({ intent, lang = 'zh' }: { intent: AIWorkflowIntent; lang?: string }) {
  const isEn = lang === 'en';
  if (intent.kind === 'publish') return <PublishStepCard intent={intent} isEn={isEn} />;
  if (intent.kind === 'toolkit') return <ToolkitQuickCard isEn={isEn} />;
  if (intent.kind === 'topics') return <TopicsStepCard isEn={isEn} />;
  if (intent.kind === 'compliance') return <ComplianceStepCard isEn={isEn} />;
  return <SettingsQuickCard isEn={isEn} />;
}

function PublishStepCard({
  intent,
  isEn,
}: {
  intent: { kind: 'publish'; platforms: string[]; topic: string };
  isEn: boolean;
}) {
  const [platforms, setPlatforms] = useState<string[]>(intent.platforms);
  const [topic, setTopic] = useState<string>(intent.topic || '');
  const [busy, setBusy] = useState(false);
  const [items, setItems] = useState<any[]>([]);
  const [activeIdx, setActiveIdx] = useState(0);
  const [checkMsg, setCheckMsg] = useState<string>('');
  const [planDone, setPlanDone] = useState<string>('');
  const [err, setErr] = useState<string>('');

  const quickPlats = ['xiaohongshu', 'wechat', 'douyin', 'zhihu', 'bilibili', 'shipinhao'];

  async function handleGenerate() {
    const promptTopic = topic.trim();
    if (!promptTopic) {
      setErr(isEn ? 'Enter a topic or idea first' : '先输入一句话主题或想法（如：AI 工具提升日常办公效率的 3 个技巧）');
      return;
    }
    setErr('');
    setCheckMsg('');
    setPlanDone('');
    setBusy(true);
    try {
      const res: any = await actAdaptMultiPlatform({
        title: promptTopic.slice(0, 32),
        content: `核心主题：${promptTopic}\n请围绕该主题产出完整、真诚、有实操价值的原创内容，并给出适合目标平台的标题、正文结构、搜索标签与首评互动。`,
        platforms,
      });
      if (!res?.ok || !Array.isArray(res.items)) {
        setErr(res?.error || (isEn ? 'Generation failed' : '生成失败，请检查登录状态或稍后重试'));
        return;
      }
      setItems(res.items);
      setActiveIdx(0);
    } catch {
      setErr(isEn ? 'Network error' : '网络请求失败');
    } finally {
      setBusy(false);
    }
  }

  async function handleCheckCompliance() {
    const cur = items[activeIdx];
    if (!cur) return;
    setErr('');
    setBusy(true);
    try {
      const r: any = await actCheck(`${cur.title}\n${cur.content}`, cur.platform);
      const hits = r?.hits || r?.issues || [];
      if (hits.length === 0) {
        setCheckMsg(isEn ? '✅ No sensitive or risky terms detected.' : '✅ 合规通过：未检出明显限流/违禁词，可放心进入下一步');
      } else {
        const words = hits.slice(0, 5).map((h: any) => h.word || h.term).filter(Boolean).join('、');
        setCheckMsg(isEn ? `⚠️ Flagged terms: ${words}` : `⚠️ 检出 ${hits.length} 处风险词（${words}），建议微调后再发`);
      }
    } catch {
      setCheckMsg(isEn ? 'Compliance check unavailable' : '合规检测暂时不可用');
    } finally {
      setBusy(false);
    }
  }

  async function handleDispatchPlan() {
    if (items.length === 0) return;
    setErr('');
    setBusy(true);
    try {
      const first = items[0];
      const created: any = await api.post('/api/app/studio/create-draft', {
        mode: 'paste',
        title: first.title || topic || 'AI 生成稿件',
        text: first.content,
        platform: first.platform || 'xiaohongshu',
      });
      const draftId = created?.draftId || created?.id;
      if (!created?.ok || !draftId) {
        setErr(created?.error || '落库草稿失败');
        return;
      }
      const overrides: Record<string, any> = {};
      for (const it of items) {
        overrides[it.platform] = {
          title: it.title,
          content: it.content,
          tags: it.tags || [],
          topics: it.tags || [],
          firstComment: it.firstComment || '',
          style: it.style || '',
          coverRatio: it.coverSpec?.ratio || '',
          coverFormat: it.coverSpec?.format || 'jpg',
        };
      }
      const planRes: any = await actCreatePublishPlan({
        draftId,
        platforms: items.map((x) => x.platform),
        aigcConfirmed: true,
        overrides,
      });
      if (!planRes?.ok) {
        setErr(planRes?.error || '生成发布计划失败');
        return;
      }
      setPlanDone(planRes.planId || 'ok');
    } catch {
      setErr('创建发布计划失败');
    } finally {
      setBusy(false);
    }
  }

  const cur = items[activeIdx];

  return (
    <div className="ai-action-card is-brand">
      <div className="row-between wrap" style={{ gap: 6, marginBottom: 8 }}>
        <span style={{ fontWeight: 700, fontSize: 13 }}>
          {isEn ? '🚀 Guided Publish Card' : '🚀 一键发布引导卡（3 步走完）'}
        </span>
        <span className="badge badge-green">
          {isEn ? 'Human-in-the-loop Safe' : '人机协同 · 不代点发布'}
        </span>
      </div>

      {/* Step 1: 选平台 & 写主题 */}
      <div className="row wrap" style={{ gap: 5, marginBottom: 8 }}>
        {quickPlats.map((p) => {
          const on = platforms.includes(p);
          return (
            <button
              key={p}
              type="button"
              className={`btn btn-xs ${on ? 'btn-primary' : ''}`}
              onClick={() =>
                setPlatforms((prev) =>
                  prev.includes(p) ? (prev.length > 1 ? prev.filter((x) => x !== p) : prev) : [...prev, p]
                )
              }
            >
              {platformName(p, isEn ? 'en' : 'zh') || p}
            </button>
          );
        })}
      </div>

      <div className="row" style={{ gap: 6, marginBottom: 8 }}>
        <input
          className="input"
          value={topic}
          onChange={(e) => setTopic(e.target.value)}
          placeholder={isEn ? 'What do you want to post about?' : '输入你想写的主题，如：春季穿搭避坑 / AI 效率工具实测…'}
          style={{ flex: 1, fontSize: 12.5 }}
        />
        <button type="button" className="btn btn-sm btn-primary" disabled={busy} onClick={handleGenerate}>
          {busy ? (isEn ? 'Working…' : '生成中…') : (isEn ? '① Generate' : '① 生成内容')}
        </button>
      </div>

      {/* Step 2: 预览结果 + 合规检测 + 建计划 */}
      {items.length > 0 && cur && (
        <div style={{ marginTop: 8, paddingTop: 8, borderTop: '1px solid var(--border)' }}>
          {items.length > 1 && (
            <div className="row wrap" style={{ gap: 5, marginBottom: 6 }}>
              {items.map((it, idx) => (
                <button
                  key={it.platform}
                  type="button"
                  className={`btn btn-xs ${idx === activeIdx ? 'btn-primary' : ''}`}
                  onClick={() => setActiveIdx(idx)}
                >
                  {platformName(it.platform, isEn ? 'en' : 'zh') || it.platform}
                </button>
              ))}
            </div>
          )}

          <div style={{ fontWeight: 600, fontSize: 12.5, marginBottom: 4 }}>{cur.title}</div>
          <div className="ai-action-preview">{cur.content}</div>
          {Array.isArray(cur.tags) && cur.tags.length > 0 && (
            <div className="row wrap" style={{ gap: 4, marginTop: 6 }}>
              {cur.tags.map((t: string) => (
                <span key={t} className="badge badge-gray" style={{ fontSize: 11 }}>
                  #{t}
                </span>
              ))}
              {cur.coverSpec?.ratio && (
                <span className="badge badge-brand" style={{ fontSize: 11 }}>
                  封面 {cur.coverSpec.ratio}
                </span>
              )}
            </div>
          )}

          <div className="row wrap" style={{ gap: 6, marginTop: 10 }}>
            <button type="button" className="btn btn-sm" disabled={busy} onClick={handleCheckCompliance}>
              {isEn ? '② Check Compliance' : '② 防限流检测'}
            </button>
            <button type="button" className="btn btn-sm btn-primary" disabled={busy} onClick={handleDispatchPlan}>
              {isEn ? '③ Create Publish Task' : '③ 派发发布任务'}
            </button>
            <Link href="/publish" className="btn btn-sm btn-ghost">
              {isEn ? 'Open Workbench →' : '去工作台配封面 →'}
            </Link>
          </div>
        </div>
      )}

      {checkMsg && <div className="small" style={{ marginTop: 6, color: checkMsg.startsWith('✅') ? 'var(--green)' : 'var(--amber-ink)' }}>{checkMsg}</div>}
      {planDone && (
        <div className="small" style={{ marginTop: 6, color: 'var(--green)' }}>
          ✅ {isEn ? 'Publish plan created!' : '已生成发布任务！打开创作者后台用浏览器插件一键填入草稿，确认后亲自点发布即可。'}{' '}
          <Link href={`/publish?plan=${planDone}`} style={{ fontWeight: 600, textDecoration: 'underline' }}>
            {isEn ? 'View Plan →' : '查看任务 →'}
          </Link>
        </div>
      )}
      {err && <div className="small" style={{ marginTop: 6, color: 'var(--red)' }}>{err}</div>}
    </div>
  );
}

function TopicsStepCard({ isEn }: { isEn: boolean }) {
  const [hot, setHot] = useState<any[]>([]);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    api
      .get('/api/app/public/hot')
      .then((res: any) => {
        const list = res?.items || res?.hot || [];
        setHot(Array.isArray(list) ? list.slice(0, 5) : []);
      })
      .catch(() => {})
      .finally(() => setLoading(false));
  }, []);

  return (
    <div className="ai-action-card">
      <div className="row-between" style={{ marginBottom: 8 }}>
        <span style={{ fontWeight: 700, fontSize: 13 }}>{isEn ? '🔥 Live Trending Topics' : '🔥 实时热点选题速览'}</span>
        <Link href="/topics" className="small" style={{ color: 'var(--brand)' }}>
          {isEn ? 'All Topics →' : '完整选题引擎 →'}
        </Link>
      </div>
      {loading ? (
        <div className="small muted">{isEn ? 'Loading…' : '正在拉取实时热榜…'}</div>
      ) : hot.length === 0 ? (
        <div className="small muted">{isEn ? 'No trending items right now.' : '暂未拉取到热点，可前往选题引擎生成专属选题。'}</div>
      ) : (
        <div className="stack" style={{ gap: 6 }}>
          {hot.map((h, i) => (
            <div key={h.id || i} className="row-between" style={{ gap: 8, fontSize: 12.5 }}>
              <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                {i + 1}. {h.title}
              </span>
              <Link href={`/topics?title=${encodeURIComponent(h.title || '')}`} className="btn btn-xs" style={{ flexShrink: 0 }}>
                {isEn ? 'Use' : '去写这篇'}
              </Link>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

function ComplianceStepCard({ isEn }: { isEn: boolean }) {
  const [text, setText] = useState('');
  const [platform, setPlatform] = useState('xiaohongshu');
  const [busy, setBusy] = useState(false);
  const [resMsg, setResMsg] = useState('');

  async function runCheck() {
    if (!text.trim()) return;
    setBusy(true);
    setResMsg('');
    try {
      const r: any = await actCheck(text, platform);
      const hits = r?.hits || r?.issues || [];
      setResMsg(
        hits.length === 0
          ? (isEn ? '✅ Clean! No risky terms found.' : '✅ 未发现高危违规/限流词，可放心发布')
          : (isEn
              ? `⚠️ Found ${hits.length} risky term(s): ${hits.slice(0, 6).map((x: any) => x.word).join(', ')}`
              : `⚠️ 发现 ${hits.length} 处风险词：${hits.slice(0, 6).map((x: any) => x.word).join('、')}（建议替换后再发）`)
      );
    } catch {
      setResMsg(isEn ? 'Check failed' : '检测失败，请稍后重试');
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="ai-action-card">
      <div className="row-between" style={{ marginBottom: 6 }}>
        <span style={{ fontWeight: 700, fontSize: 13 }}>{isEn ? '🛡️ Anti-Restriction & Compliance Check' : '🛡️ 小红书/多平台防限流合规速检'}</span>
        <Link href="/compliance" className="small" style={{ color: 'var(--brand)' }}>
          {isEn ? 'Full Checker →' : '完整合规台 →'}
        </Link>
      </div>
      <div className="small muted" style={{ marginBottom: 8, lineHeight: 1.5 }}>
        {isEn
          ? 'Safe account rules: human-in-the-loop publishing (extension only pre-fills drafts), original per-platform rewrite, and pre-publish sensitive-word screening.'
          : '安全护航原则：① 插件只预填草稿、不自动点发布；② 一稿多发用 AI 做差异化改写防查重；③ 发布前先过滤站外导流词与极限词。'}
      </div>
      <textarea
        className="textarea"
        rows={3}
        value={text}
        onChange={(e) => setText(e.target.value)}
        placeholder={isEn ? 'Paste draft text to check…' : '把待发文案贴这里，立即检测敏感词与导流风险…'}
        style={{ fontSize: 12 }}
      />
      <div className="row-between" style={{ marginTop: 6, gap: 6 }}>
        <select className="select" value={platform} onChange={(e) => setPlatform(e.target.value)} style={{ width: 'auto', fontSize: 12 }}>
          <option value="xiaohongshu">小红书</option>
          <option value="wechat">微信公众号</option>
          <option value="douyin">抖音</option>
          <option value="zhihu">知乎</option>
        </select>
        <button type="button" className="btn btn-sm btn-primary" disabled={busy || !text.trim()} onClick={runCheck}>
          {busy ? '检测中…' : '立即检测'}
        </button>
      </div>
      {resMsg && <div className="small" style={{ marginTop: 6, color: resMsg.startsWith('✅') ? 'var(--green)' : 'var(--amber-ink)' }}>{resMsg}</div>}
    </div>
  );
}

function ToolkitQuickCard({ isEn }: { isEn: boolean }) {
  const [topic, setTopic] = useState('');
  const [busy, setBusy] = useState(false);
  const [titles, setTitles] = useState<any[]>([]);

  async function quickPK() {
    if (!topic.trim()) return;
    setBusy(true);
    try {
      const r: any = await api.post('/api/app/toolkit/hooks', { topic, platform: 'xiaohongshu' });
      if (r?.ok) setTitles((r.titles || []).slice(0, 3));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="ai-action-card is-brand">
      <div className="row-between" style={{ marginBottom: 8 }}>
        <strong style={{ fontSize: 13 }}>🧰 {isEn ? 'Creator Viral Toolkit' : '自媒体爆款工具箱（每日必用三件套）'}</strong>
        <Link href="/toolkit" className="btn btn-xs btn-primary">
          {isEn ? 'Open Full Toolkit →' : '打开完整工具箱 →'}
        </Link>
      </div>
      <div className="row" style={{ gap: 6, marginBottom: 8 }}>
        <input
          className="input"
          value={topic}
          onChange={(e) => setTopic(e.target.value)}
          placeholder={isEn ? 'Quickly test a topic for 6 viral titles…' : '输入主题即刻试跑爆款标题公式…'}
          style={{ flex: 1, fontSize: 12 }}
        />
        <button type="button" className="btn btn-sm btn-primary" disabled={busy || !topic.trim()} onClick={quickPK}>
          {busy ? '生成中…' : '🔥 标题 PK'}
        </button>
      </div>
      {titles.length > 0 && (
        <div className="stack" style={{ gap: 4, marginBottom: 8 }}>
          {titles.map((t, i) => (
            <div key={i} className="small" style={{ padding: '6px 8px', borderRadius: 6, background: 'var(--surface-2)', border: '1px solid var(--border)' }}>
              <b>[{t.formula}]</b> {t.title}
            </div>
          ))}
        </div>
      )}
      <div className="row wrap" style={{ gap: 6 }}>
        <Link href="/toolkit" className="btn btn-xs">🔬 同行爆款拆解仿写</Link>
        <Link href="/toolkit" className="btn btn-xs">📅 7天不断更排期日历</Link>
        <Link href="/persona" className="btn btn-xs">🧬 15秒代表作文风克隆</Link>
      </div>
    </div>
  );
}

function SettingsQuickCard({ isEn }: { isEn: boolean }) {
  const [browserRead, setBrowserRead] = useState<boolean | null>(null);
  const [msg, setMsg] = useState('');

  async function toggleBrowserRead(next: boolean) {
    setMsg('');
    try {
      const r: any = await api.post('/api/app/extension/browser-read', { enabled: next });
      if (r?.ok !== false) {
        setBrowserRead(next);
        setMsg(next ? '已开启浏览器辅助读取（仅在你授权的页面按需读取）' : '已关闭浏览器辅助读取');
      } else {
        setMsg(r?.error || '切换失败');
      }
    } catch {
      setMsg('请求失败');
    }
  }

  return (
    <div className="ai-action-card">
      <div style={{ fontWeight: 700, fontSize: 13, marginBottom: 6 }}>
        {isEn ? '⚙️ AI Quick Setup & Extension Guide' : '⚙️ 免折腾快捷配置 · 插件与环境一键直达'}
      </div>
      <div className="stack" style={{ gap: 6, fontSize: 12 }}>
        <div className="row-between" style={{ padding: '6px 9px', borderRadius: 8, background: 'var(--surface-2)', border: '1px solid var(--border)' }}>
          <span>{isEn ? 'Browser Assisted Reading' : '浏览器插件辅助读取'}</span>
          <div className="row" style={{ gap: 4 }}>
            <button type="button" className={`btn btn-xs ${browserRead === true ? 'btn-primary' : ''}`} onClick={() => toggleBrowserRead(true)}>
              开启
            </button>
            <button type="button" className={`btn btn-xs ${browserRead === false ? 'btn-primary' : ''}`} onClick={() => toggleBrowserRead(false)}>
              关闭
            </button>
          </div>
        </div>
        <div className="row wrap" style={{ gap: 6 }}>
          <Link href="/extension" className="btn btn-sm btn-primary">
            🧩 {isEn ? 'Install Extension (3 Steps)' : '插件安装 3 步引导'}
          </Link>
          <Link href="/settings/keys" className="btn btn-sm">
            🔑 {isEn ? 'API Keys & Channels' : '配模型 / 公众号凭证'}
          </Link>
          <Link href="/persona" className="btn btn-sm">
            🪪 {isEn ? 'Creator Persona' : '账号人设卡'}
          </Link>
          <Link href="/workflows" className="btn btn-sm">
            ⏱️ {isEn ? 'Schedules & Workflows' : '自动化与定时任务'}
          </Link>
        </div>
      </div>
      {msg && <div className="small" style={{ marginTop: 6, color: 'var(--green)' }}>{msg}</div>}
    </div>
  );
}
