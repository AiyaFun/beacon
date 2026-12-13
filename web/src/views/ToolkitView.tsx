'use client';

import React, { useState } from 'react';
import { useRouter } from 'next/navigation';
import Link from 'next/link';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { HubHeader } from '@/components/HubHeader';
import { MakeTabs } from '@/components/MakeTabs';
import { platformName } from '@/lib/constants';

type TitleCand = { formula: string; title: string; score: number; why: string };
type HookCand = { style: string; hook: string };
type DayPlan = { dayLabel: string; pillar: string; platform: string; title: string; angle: string; hook: string };

const PLATFORMS = ['xiaohongshu', 'wechat', 'douyin', 'shipinhao', 'zhihu', 'bilibili', 'toutiao', 'weibo'];

export function ToolkitView() {
  const router = useRouter();
  const { lang, dict } = useI18n();
  const isEn = lang === 'en';

  const [tab, setTab] = useState<'hooks' | 'teardown' | 'calendar'>('hooks');
  const [msg, setMsg] = useState('');
  const [err, setErr] = useState('');

  // ── Tab 1: 爆款标题 & 黄金前3秒 PK ──
  const [hookTopic, setHookTopic] = useState('');
  const [hookPlat, setHookPlat] = useState('xiaohongshu');
  const [hookBusy, setHookBusy] = useState(false);
  const [titles, setTitles] = useState<TitleCand[]>([]);
  const [hooks, setHooks] = useState<HookCand[]>([]);
  const [pickedHookIdx, setPickedHookIdx] = useState(0);
  const [usedMems, setUsedMems] = useState<number>(0);

  // ── Tab 2: 爆款拆解 & 同款骨架仿写 ──
  const [refText, setRefText] = useState('');
  const [myTopic, setMyTopic] = useState('');
  const [tdPlat, setTdPlat] = useState('xiaohongshu');
  const [tdBusy, setTdBusy] = useState(false);
  const [tdResult, setTdResult] = useState<any>(null);

  // ── Tab 3: 7天不断更排期日历 ──
  const [calNiche, setCalNiche] = useState('');
  const [calGoal, setCalGoal] = useState('涨粉破圈 + 建立专业人设信任');
  const [calPlats, setCalPlats] = useState<string[]>(['xiaohongshu', 'wechat', 'douyin']);
  const [calBusy, setCalBusy] = useState(false);
  const [days, setDays] = useState<DayPlan[]>([]);

  async function savePreferenceMemory(text: string) {
    setErr('');
    setMsg('');
    try {
      const r: any = await api.post('/api/app/persona/memory/add', { type: 'preference', content: text.slice(0, 260) });
      if (r?.ok) {
        setMsg(isEn ? '🧠 Saved to Long-Term Memory! Future AI drafts will follow this pattern.' : `🧠 已存入长期记忆：「${text.slice(0, 42)}…」后续写稿与改写将自动沿用`);
      } else {
        setErr(r?.error || '保存记忆失败');
      }
    } catch {
      setErr('保存记忆请求失败');
    }
  }

  async function createDraftAndOpen(title: string, bodyText: string, platform: string, toPublish = false) {
    setErr('');
    setMsg('');
    try {
      const res: any = await api.post('/api/app/studio/create-draft', {
        mode: 'paste',
        title,
        text: bodyText,
        platform,
      });
      const id = res?.draftId || res?.id;
      if (!res?.ok || !id) {
        setErr(res?.error || '创建草稿失败');
        return;
      }
      router.push(toPublish ? `/publish` : `/studio?draft=${encodeURIComponent(id)}`);
    } catch {
      setErr('创建草稿请求失败');
    }
  }

  async function runHooks() {
    if (!hookTopic.trim()) {
      setErr(isEn ? 'Enter a topic or idea first' : '请先输入你想写的主题或一句话观点');
      return;
    }
    setErr('');
    setMsg('');
    setHookBusy(true);
    try {
      const res: any = await api.post('/api/app/toolkit/hooks', {
        topic: hookTopic,
        platform: hookPlat,
      });
      if (!res?.ok) {
        setErr(res?.error || '生成失败');
        return;
      }
      setTitles(res.titles || []);
      setHooks(res.hooks || []);
      setPickedHookIdx(0);
      setUsedMems(Number(res.usedMemories || 0));
    } catch {
      setErr('请求失败');
    } finally {
      setHookBusy(false);
    }
  }

  async function runTeardown() {
    if (refText.trim().length < 20) {
      setErr(isEn ? 'Paste at least 20 chars of a viral post' : '请先粘贴不少于 20 字的对标爆款文案或短视频口播稿');
      return;
    }
    setErr('');
    setMsg('');
    setTdBusy(true);
    try {
      const res: any = await api.post('/api/app/toolkit/teardown', {
        referenceText: refText,
        myTopic,
        platform: tdPlat,
      });
      if (!res?.ok) {
        setErr(res?.error || '拆解失败');
        return;
      }
      setTdResult(res);
      setUsedMems(Number(res.usedMemories || 0));
    } catch {
      setErr('拆解请求失败');
    } finally {
      setTdBusy(false);
    }
  }

  async function runCalendar() {
    setErr('');
    setMsg('');
    setCalBusy(true);
    try {
      const res: any = await api.post('/api/app/toolkit/calendar', {
        niche: calNiche,
        goal: calGoal,
        platforms: calPlats,
      });
      if (!res?.ok) {
        setErr(res?.error || '生成排期失败');
        return;
      }
      setDays(res.days || []);
      if (!calNiche && res.niche) setCalNiche(res.niche);
      setUsedMems(Number(res.usedMemories || 0));
    } catch {
      setErr('排期请求失败');
    } finally {
      setCalBusy(false);
    }
  }

  return (
    <div className="page-shell">
      <HubHeader
        title={dict.tabs.makeTitle}
        hint={
          isEn
            ? 'Daily essentials for every creator: 6-formula title & 3-sec hook PK, viral structure teardown & clone, and 7-day content matrix — powered by your Persona & Memory'
            : '每位媒体人每天必用的三件套：爆款标题 & 黄金前3秒 PK、同行爆款拆解仿写、7天不断更排期矩阵（自动融合你的人设与长期记忆）'
        }
        tabs={<MakeTabs active="toolkit" inline />}
        action={
          <Link href="/persona" className="btn btn-sm">
            🧠 {usedMems > 0 ? `已注入 ${usedMems} 条记忆` : (isEn ? 'Persona & Memory' : '管理人设与记忆')}
          </Link>
        }
      />

      <div className="tabs tabs-sub">
        <button type="button" className={`tab${tab === 'hooks' ? ' active' : ''}`} onClick={() => setTab('hooks')}>
          🔥 {isEn ? 'Title & 3-Sec Hook PK' : '爆款标题 & 黄金前3秒 PK'}
        </button>
        <button type="button" className={`tab${tab === 'teardown' ? ' active' : ''}`} onClick={() => setTab('teardown')}>
          🔬 {isEn ? 'Viral Teardown & Clone' : '爆款拆解 & 同款骨架仿写'}
        </button>
        <button type="button" className={`tab${tab === 'calendar' ? ' active' : ''}`} onClick={() => setTab('calendar')}>
          📅 {isEn ? '7-Day Content Calendar' : '7天不断更排期日历'}
        </button>
      </div>

      {(msg || err) && (
        <div className={`banner ${err ? 'error' : 'ok'}`}>
          <span>{err || msg}</span>
        </div>
      )}

      {/* ── TAB 1: 爆款标题 & 黄金前 3 秒 PK ── */}
      {tab === 'hooks' && (
        <section className="card" style={{ padding: 18 }}>
          <div className="row wrap" style={{ gap: 10, marginBottom: 14 }}>
            <select className="select" value={hookPlat} onChange={(e) => setHookPlat(e.target.value)} style={{ width: 'auto' }}>
              {PLATFORMS.map((p) => (
                <option key={p} value={p}>{platformName(p, lang) || p}</option>
              ))}
            </select>
            <input
              className="input"
              style={{ flex: 1, minWidth: 240 }}
              value={hookTopic}
              onChange={(e) => setHookTopic(e.target.value)}
              onKeyDown={(e) => e.key === 'Enter' && runHooks()}
              placeholder={isEn ? 'Enter your topic, e.g., 3 AI workflows that save 2 hours/day…' : '输入你想写的主题或干货点，如：普通人下班后用 AI 做副业自媒体的 3 个避坑经验…'}
            />
            <button type="button" className="btn btn-primary" disabled={hookBusy} onClick={runHooks}>
              {hookBusy ? (isEn ? 'Generating…' : '正在推演 6 大公式…') : (isEn ? '🔥 PK 6 Viral Formulas' : '🔥 一键 PK 6 大爆款标题 + 黄金开头')}
            </button>
          </div>

          {hooks.length > 0 && (
            <div className="surface" style={{ padding: 14, borderRadius: 10, marginBottom: 16 }}>
              <div className="small" style={{ fontWeight: 700, marginBottom: 8 }}>
                ⚡ {isEn ? 'Step 1: Pick Your Golden 3-Second Opening Hook' : '第 1 步：选一段「黄金前 3 秒开头」（点选后可连同下方标题一键带入写稿）'}
              </div>
              <div className="grid grid-3" style={{ gap: 10 }}>
                {hooks.map((h, idx) => {
                  const active = idx === pickedHookIdx;
                  return (
                    <div
                      key={idx}
                      onClick={() => setPickedHookIdx(idx)}
                      className="card"
                      style={{
                        padding: 12,
                        cursor: 'pointer',
                        border: active ? '2px solid var(--brand)' : '1px solid var(--border)',
                      }}
                    >
                      <div className="row-between" style={{ marginBottom: 6 }}>
                        <span className={`badge ${active ? 'badge-brand' : 'badge-gray'}`}>{h.style}</span>
                        <button
                          type="button"
                          className="btn btn-sm btn-ghost"
                          style={{ fontSize: 11, padding: '1px 6px' }}
                          onClick={(e) => {
                            e.stopPropagation();
                            navigator.clipboard?.writeText(h.hook);
                            setMsg('已复制该段黄金开头');
                          }}
                        >
                          复制
                        </button>
                      </div>
                      <div className="small" style={{ lineHeight: 1.55 }}>{h.hook}</div>
                    </div>
                  );
                })}
              </div>
            </div>
          )}

          {titles.length > 0 && (
            <div>
              <div className="small" style={{ fontWeight: 700, marginBottom: 8 }}>
                🏆 {isEn ? 'Step 2: 6 Viral Title Formulas Ranked by Click Potential' : '第 2 步：6 大爆款标题公式 PK（点「记住偏好」可让 AI 越写越懂你的口味）'}
              </div>
              <div className="grid grid-2" style={{ gap: 12 }}>
                {titles.map((t, idx) => (
                  <div key={idx} className="surface" style={{ padding: 14, borderRadius: 10, border: '1px solid var(--border)' }}>
                    <div className="row-between" style={{ marginBottom: 6 }}>
                      <span className="badge badge-brand">{t.formula}</span>
                      <span className="badge badge-green">预估点击力 {t.score}</span>
                    </div>
                    <div style={{ fontWeight: 700, fontSize: 14.5, lineHeight: 1.45, marginBottom: 6 }}>{t.title}</div>
                    <div className="small muted" style={{ marginBottom: 10 }}>{t.why}</div>
                    <div className="row wrap" style={{ gap: 6 }}>
                      <button
                        type="button"
                        className="btn btn-sm btn-primary"
                        onClick={() => {
                          const opening = hooks[pickedHookIdx]?.hook || '';
                          createDraftAndOpen(t.title, opening ? `${opening}\n\n（在这里继续展开你的核心干货…）` : hookTopic, hookPlat, false);
                        }}
                      >
                        ✍️ 带标题+开头去写稿
                      </button>
                      <button
                        type="button"
                        className="btn btn-sm"
                        onClick={() => {
                          navigator.clipboard?.writeText(t.title);
                          setMsg(`已复制标题：「${t.title}」`);
                        }}
                      >
                        复制标题
                      </button>
                      <button
                        type="button"
                        className="btn btn-sm btn-ghost"
                        title="把这种标题套路记入长期记忆"
                        onClick={() => savePreferenceMemory(`标题偏好：喜欢采用「${t.formula}」公式（示例：${t.title}）`)}
                      >
                        🧠 记住偏好
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            </div>
          )}
        </section>
      )}

      {/* ── TAB 2: 爆款拆解 & 同款骨架原创仿写 ── */}
      {tab === 'teardown' && (
        <section className="card" style={{ padding: 18 }}>
          <div className="grid grid-2" style={{ gap: 16, alignItems: 'start' }}>
            <div className="stack" style={{ gap: 10 }}>
              <div className="small" style={{ fontWeight: 700 }}>
                1. 粘贴同行爆款笔记 / 公众号热文 / 短视频口播文案
              </div>
              <textarea
                className="textarea"
                rows={8}
                value={refText}
                onChange={(e) => setRefText(e.target.value)}
                placeholder="把刷到的高赞爆款文案粘贴到这里，AI 会自动拆出它的钩子公式、段落推进节奏与评论诱饵，并用这套骨架写你自己的原创主题（只学结构不抄袭原句）…"
              />
              <div className="row wrap" style={{ gap: 8 }}>
                <select className="select" value={tdPlat} onChange={(e) => setTdPlat(e.target.value)} style={{ width: 'auto' }}>
                  {PLATFORMS.map((p) => (
                    <option key={p} value={p}>{platformName(p, lang) || p}</option>
                  ))}
                </select>
                <input
                  className="input"
                  style={{ flex: 1 }}
                  value={myTopic}
                  onChange={(e) => setMyTopic(e.target.value)}
                  placeholder="输入你要迁移撰写的新主题（如：新手自由职业接单避坑）…"
                />
              </div>
              <button type="button" className="btn btn-primary" disabled={tdBusy} onClick={runTeardown}>
                {tdBusy ? '正在拆解骨架并原创迁移…' : '🔬 一键拆解爆款基因 + 生成同款骨架原创稿'}
              </button>
            </div>

            <div className="stack" style={{ gap: 12 }}>
              {!tdResult ? (
                <div className="surface" style={{ padding: 24, borderRadius: 10, textAlign: 'center' }}>
                  <div style={{ fontWeight: 600, marginBottom: 6 }}>为什么所有自媒体高手都在做「拆解迁移」？</div>
                  <p className="small muted" style={{ margin: 0, lineHeight: 1.6 }}>
                    爆款的选题不能照抄，但<b>底层情绪节奏与叙事骨架</b>可以跨话题复用。拆解后点「存入长期记忆」，以后你写任何新题 AI 都会自动套用这套高完读结构。
                  </p>
                </div>
              ) : (
                <>
                  <div className="surface" style={{ padding: 14, borderRadius: 10 }}>
                    <div className="row-between wrap" style={{ gap: 6, marginBottom: 8 }}>
                      <strong>🧬 爆款骨架拆解报告</strong>
                      {tdResult.memoryRule && (
                        <button
                          type="button"
                          className="btn btn-sm"
                          onClick={() => savePreferenceMemory(tdResult.memoryRule)}
                        >
                          🧠 将这套结构存入长期记忆
                        </button>
                      )}
                    </div>
                    <div className="small" style={{ marginBottom: 6 }}>
                      <b>开头钩子公式：</b>{tdResult.hookFormula}
                    </div>
                    <div className="small" style={{ marginBottom: 6 }}>
                      <b>段落推进节奏：</b>
                      <ul style={{ margin: '4px 0 0', paddingLeft: 18 }}>
                        {(tdResult.structureSteps || []).map((s: string, i: number) => (
                          <li key={i}>{s}</li>
                        ))}
                      </ul>
                    </div>
                    {Array.isArray(tdResult.reusablePatterns) && tdResult.reusablePatterns.length > 0 && (
                      <div className="small muted">
                        <b>可复用句式：</b>{tdResult.reusablePatterns.join(' ｜ ')}
                      </div>
                    )}
                  </div>

                  <div className="surface" style={{ padding: 14, borderRadius: 10, border: '1px solid var(--brand)' }}>
                    <div className="row-between wrap" style={{ gap: 6, marginBottom: 8 }}>
                      <strong>✨ 同款骨架 100% 原创仿写成稿</strong>
                      <div className="row" style={{ gap: 6 }}>
                        <button
                          type="button"
                          className="btn btn-sm"
                          onClick={() => {
                            const tags = (tdResult.tags || []).map((t: string) => `#${t}`).join(' ');
                            navigator.clipboard?.writeText(`${tdResult.rewrittenTitle}\n\n${tdResult.rewrittenContent}${tags ? '\n\n' + tags : ''}`);
                            setMsg('已复制原创仿写成稿与标签');
                          }}
                        >
                          复制全文
                        </button>
                        <button
                          type="button"
                          className="btn btn-sm btn-primary"
                          onClick={() => createDraftAndOpen(tdResult.rewrittenTitle, tdResult.rewrittenContent, tdPlat, false)}
                        >
                          ✍️ 存为草稿去精修
                        </button>
                      </div>
                    </div>
                    <div style={{ fontWeight: 700, marginBottom: 6 }}>{tdResult.rewrittenTitle}</div>
                    <div className="small" style={{ whiteSpace: 'pre-wrap', lineHeight: 1.6, maxHeight: 240, overflowY: 'auto' }}>
                      {tdResult.rewrittenContent}
                    </div>
                    {Array.isArray(tdResult.tags) && tdResult.tags.length > 0 && (
                      <div className="row wrap" style={{ gap: 5, marginTop: 8 }}>
                        {tdResult.tags.map((t: string) => (
                          <span key={t} className="badge badge-gray">#{t}</span>
                        ))}
                      </div>
                    )}
                  </div>
                </>
              )}
            </div>
          </div>
        </section>
      )}

      {/* ── TAB 3: 7 天不断更排期日历 ── */}
      {tab === 'calendar' && (
        <section className="card" style={{ padding: 18 }}>
          <div className="row wrap" style={{ gap: 10, marginBottom: 14 }}>
            <input
              className="input"
              style={{ flex: 1, minWidth: 200 }}
              value={calNiche}
              onChange={(e) => setCalNiche(e.target.value)}
              placeholder="输入你的赛道定位（留空则自动读取你的人设卡）…"
            />
            <input
              className="input"
              style={{ flex: 1, minWidth: 200 }}
              value={calGoal}
              onChange={(e) => setCalGoal(e.target.value)}
              placeholder="本周运营目标（如：涨粉破圈 / 推广新课程 / 提升互动）…"
            />
            <button type="button" className="btn btn-primary" disabled={calBusy} onClick={runCalendar}>
              {calBusy ? '正在编排 7 天矩阵…' : '📅 一键生成 7 天黄金排期日历'}
            </button>
          </div>

          <div className="row wrap" style={{ gap: 6, marginBottom: 14 }}>
            <span className="small muted">主力分发平台：</span>
            {PLATFORMS.slice(0, 6).map((p) => {
              const on = calPlats.includes(p);
              return (
                <button
                  key={p}
                  type="button"
                  className={`btn btn-sm ${on ? 'btn-primary' : ''}`}
                  onClick={() =>
                    setCalPlats((prev) => (prev.includes(p) ? (prev.length > 1 ? prev.filter((x) => x !== p) : prev) : [...prev, p]))
                  }
                >
                  {platformName(p, lang) || p}
                </button>
              );
            })}
          </div>

          {days.length > 0 && (
            <div className="grid grid-2" style={{ gap: 12 }}>
              {days.map((d, idx) => (
                <div key={idx} className="surface" style={{ padding: 14, borderRadius: 10, border: '1px solid var(--border)' }}>
                  <div className="row-between wrap" style={{ gap: 6, marginBottom: 6 }}>
                    <div className="row" style={{ gap: 6 }}>
                      <strong>{d.dayLabel}</strong>
                      <span
                        className={`badge ${
                          d.pillar.includes('流量') ? 'badge-amber' : d.pillar.includes('故事') ? 'badge-green' : 'badge-brand'
                        }`}
                      >
                        {d.pillar}
                      </span>
                    </div>
                    <span className="badge badge-gray">{platformName(d.platform, lang) || d.platform}</span>
                  </div>
                  <div style={{ fontWeight: 700, fontSize: 14, marginBottom: 4 }}>{d.title}</div>
                  <div className="small muted" style={{ marginBottom: 4 }}>切入点：{d.angle}</div>
                  <div className="small" style={{ padding: '6px 8px', borderRadius: 6, background: 'var(--bg-subtle, rgba(0,0,0,0.03))', marginBottom: 10 }}>
                    <b>开头钩子：</b>{d.hook}
                  </div>
                  <div className="row wrap" style={{ gap: 6 }}>
                    <button
                      type="button"
                      className="btn btn-sm btn-primary"
                      onClick={() => createDraftAndOpen(d.title, `${d.hook}\n\n【写作切入点】${d.angle}\n`, d.platform, false)}
                    >
                      ✍️ 一键起稿这篇
                    </button>
                    <button
                      type="button"
                      className="btn btn-sm"
                      onClick={() => {
                        setHookTopic(d.title);
                        setHookPlat(d.platform || 'xiaohongshu');
                        setTab('hooks');
                      }}
                    >
                      🔥 跑 6 个标题 PK
                    </button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </section>
      )}
    </div>
  );
}

export default ToolkitView;
