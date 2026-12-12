'use client';

import { useState, useTransition } from 'react';
import { useRouter } from 'next/navigation';
import { Card } from '@/components/ui';
import { useContextMenu, RowMoreButton, type ContextMenuItem } from '@/components/ContextMenu';
import { actRunRecipeNow, actDeleteRecipe } from './recipe-actions';
import { useI18n } from '@/lib/i18n/context';

export type RecipeView = {
  id: string; name: string; origin: string; status: string;
  version: number; failCount: number; fields: string[];
  /**
   * 最近抓到的那一条（没有就是 null）。
   *
   * 【为什么必须显示出来】在补上落库之前，配方卡上只有状态与「跑一次」——
   * 用户看得到「能用」，却看不到**它到底抓到了什么**。而这条路上最贵的误解正是
   * 「以为数据在积累」。一张卡上没有数据，用户就没有理由怀疑库里是空的。
   */
  last: { at: Date; got: number; want: number; rowCount: number; pairs: [string, string][] } | null;
  /** 一共存了多少条。0 但状态是「能用」，说明它只是**跑得通**，从没存下过东西 */
  total: number;
};

/** 距今多久。整点粒度就够——采集是 6 小时一轮，分钟数没有意义。 */
function ago(d: Date, lang: string = 'zh'): string {
  const h = Math.floor((Date.now() - new Date(d).getTime()) / 3_600_000);
  if (lang === 'en') {
    if (h < 1) return 'just now';
    if (h < 24) return `${h}h ago`;
    return `${Math.floor(h / 24)}d ago`;
  }
  if (h < 1) return '刚刚';
  if (h < 24) return `${h} 小时前`;
  return `${Math.floor(h / 24)} 天前`;
}

// 【状态要说人话，不是把英文原样印出来】用户看到 'broken' 只会问「什么坏了」。
// 而且每一种都要说清**下一步该他做什么**——「等你登录」比「需要登录」有用，
// 因为后者读起来像是在陈述现象，前者是在派活。
const STATUS: Record<string, { text: string; textEn: string; cls: string; hint: string; hintEn: string }> = {
  active: { text: '能用', textEn: 'Active', cls: 'badge-green', hint: '', hintEn: '' },
  learning: { text: '还没学会', textEn: 'Learning', cls: '', hint: '点「跑一次」让它学一遍', hintEn: 'Click "Run Once" to train it' },
  broken: { text: '抓不到了', textEn: 'Broken', cls: 'badge-amber', hint: '站点可能改版了，下一轮会自动重学', hintEn: 'Site structure may have changed, will auto-relearn next round' },
  needs_login: { text: '等你登录', textEn: 'Needs Login', cls: 'badge-amber', hint: '点「跑一次」，它会把登录页推到你眼前', hintEn: 'Click "Run Once" to open the login page' },
  stopped: {
    text: '已停采', textEn: 'Paused', cls: 'badge-gray',
    hint: '这个站点的权利人要求不要再抓取。已经取到的数据也一并删掉了；配方留着但不会再跑',
    hintEn: 'The site owner requested no scraping. Scraped data was removed; recipe kept but will not run',
  },
  rate_limited: {
    text: '被站点拦下了', textEn: 'Rate Limited', cls: 'badge-amber',
    hint: '这次遇到人机验证或「访问过于频繁」。不是配方坏了，过一阵会自动再试；一直这样就把频率调低',
    hintEn: 'Encountered captcha or rate limiting. Will retry automatically; decrease frequency if persistent',
  },
};


// Go 迁移双路：配 NEXT_PUBLIC_BEACON_GO_API 优先走 Go REST，失败/未配/未迁回退原 Server Action。
async function goApp(path: string, body: unknown): Promise<any> {
  const base = process.env.NEXT_PUBLIC_BEACON_GO_API;
  if (!base) return null;
  try {
    const res = await fetch(`${base.replace(/\/+$/, '')}/api/app/${path}`, {
      method: 'POST', credentials: 'include', headers: { 'content-type': 'application/json' },
      body: JSON.stringify(body ?? {}),
    });
    if (res.status === 501) return null;
    return await res.json();
  } catch { return null; }
}

export function RecipeList({ items, readOnly, canRun }: { items: RecipeView[]; readOnly: boolean; canRun: boolean }) {
  const { lang } = useI18n();
  const isEn = lang === 'en';
  const [pending, start] = useTransition();
  const [busy, setBusy] = useState<string | null>(null);
  const [msg, setMsg] = useState<{ id: string; text: string; ok: boolean } | null>(null);
  const router = useRouter();
  const menu = useContextMenu();

  function runNow(id: string) {
    setMsg(null); setBusy(id);
    start(async () => {
      const res = await actRunRecipeNow(id);
      setBusy(null);
      setMsg({ id, text: res.detail ?? res.error ?? '', ok: res.ok });
      router.refresh();
    });
  }

  function remove(id: string) {
    setMsg(null);
    start(async () => {
      const res = (await goApp('skills/recipes/delete', { id })) ?? (await actDeleteRecipe(id));
      if (!res.ok) setMsg({ id, text: res.error ?? (isEn ? 'Failed to delete' : '删不掉'), ok: false });
      else router.refresh();
    });
  }

  function itemsFor(id: string): ContextMenuItem[] {
    if (readOnly) return [];
    const list: ContextMenuItem[] = [];
    if (canRun) list.push({ key: 'run', label: isEn ? 'Run once' : '跑一次', onSelect: () => runNow(id) });
    list.push({
      key: 'delete',
      label: isEn ? 'Delete recipe' : '删除配方',
      danger: true,
      confirm: isEn ? 'Click again to delete' : '再点一次，确认删除',
      onSelect: () => remove(id),
    });
    return list;
  }

  if (items.length === 0) {
    return (
      <Card title={isEn ? 'Scrape Recipes' : '采集配方'} sub={isEn ? 'Any site: specify URL & fields to extract, learns once and remembers' : '任意站点：指个网址、说要抓什么，学一次就记住'}>
        <p className="small muted" style={{ margin: 0, lineHeight: 1.9 }}>
          {isEn ? (
            <>
              None yet. In Assistant, ask <b>&quot;Scrape title and likes from xxx URL&quot;</b> to create one.
              Once learned, it runs repeatedly and <b>auto-relearns</b> if the site layout changes.
              {!canRun && <><br />(Local browser driver only available in appliance edition; cloud edition can use extension collector.)</>}
            </>
          ) : (
            <>
              还没有。在任务台跟 AI 说<b>「帮我抓 xxx 网址的标题和点赞数」</b>就会建一个。
              它学会之后能反复用，站点改版抓不到时会<b>自己重新学</b>。
              {!canRun && <><br />（本机浏览器驱动只在整机版可用；云端版可以用采集助手插件那条路。）</>}
            </>
          )}
        </p>
      </Card>
    );
  }

  return (
    <Card title={isEn ? 'Scrape Recipes' : '采集配方'} sub={isEn ? `${items.length} recipes · Auto-relearns if site changes` : `${items.length} 个 · 抓不到时会自己重学`}>
      <div className="stack" style={{ gap: 10 }}>
        {items.map((r) => {
          const st = STATUS[r.status] ?? { text: r.status, textEn: r.status, cls: '', hint: '', hintEn: '' };
          return (
            <div key={r.id} className="card has-row-more" style={{ padding: 12 }} onContextMenu={(e) => menu.open(e, itemsFor(r.id))}>
              <div className="row-between" style={{ gap: 8, flexWrap: 'wrap' }}>
                <div style={{ minWidth: 0 }}>
                  <b className="small">{r.name}</b>
                  <span className={`badge ${st.cls}`} style={{ marginLeft: 8 }}>{isEn ? st.textEn : st.text}</span>
                  {r.version > 1 && <span className="badge" style={{ marginLeft: 6 }}>{isEn ? `Learned ${r.version - 1} times` : `学过 ${r.version - 1} 次`}</span>}
                  <p className="small muted" style={{ margin: '4px 0 0', lineHeight: 1.7, wordBreak: 'break-all' }}>
                    {r.origin}
                    {r.fields.length > 0 && <>{isEn ? ` · Extracts ${r.fields.join(', ')}` : ` · 抓 ${r.fields.join('、')}`}</>}
                  </p>
                  {(isEn ? st.hintEn : st.hint) && <p className="small muted" style={{ margin: '2px 0 0' }}>{isEn ? st.hintEn : st.hint}</p>}
                  {/* 抓到了什么，就地给一眼。只印最近一条 + 总条数——
                      配方卡不是数据页，但「一条都没有」这件事必须在这里看得见 */}
                  {r.last ? (
                    <p className="small" style={{ margin: '4px 0 0', lineHeight: 1.7, color: 'var(--text-2)' }}>
                      {isEn ? `Captured ${ago(r.last.at, lang)}: ` : `${ago(r.last.at, lang)}抓到：`}
                      {r.last.rowCount > 0 && <b>{isEn ? `${r.last.rowCount} rows` : `${r.last.rowCount} 行`}</b>}
                      {r.last.rowCount > 0 && r.last.pairs.length > 0 && (isEn ? ', ' : '，')}
                      {r.last.pairs.map(([k, v]) => `${k}=${v}`).join(isEn ? ', ' : '，')}
                      {r.last.rowCount === 0 && r.last.got < r.last.want && (
                        <span className="badge badge-amber" style={{ marginLeft: 6 }}>
                          {isEn ? `Missing ${r.last.want - r.last.got} fields` : `少了 ${r.last.want - r.last.got} 个字段`}
                        </span>
                      )}
                      {isEn ? (
                        <span className="muted"> · Total {r.total} records</span>
                      ) : (
                        <span className="muted"> · 共 {r.total} 条</span>
                      )}
                    </p>
                  ) : (
                    <p className="small muted" style={{ margin: '4px 0 0' }}>
                      {isEn
                        ? `No data saved yet${r.status === 'active' ? ' (Recipe works, but extracted values were not retained—try "Run Once")' : ''}`
                        : `还没存下过数据${r.status === 'active' ? '（配方是通的，但每次抓到的值都没留下来——点「跑一次」试试）' : ''}`}
                    </p>
                  )}
                </div>
                {!readOnly && (
                  <div className="row" style={{ gap: 6 }}>
                    {canRun && (
                      <button
                        type="button" className="btn btn-sm btn-primary" disabled={pending}
                        onClick={() => runNow(r.id)}
                      >
                        {busy === r.id && pending ? (isEn ? 'Running…' : '跑着…') : (isEn ? 'Run Once' : '跑一次')}
                      </button>
                    )}
                    <button
                      type="button" className="btn btn-sm btn-ghost" disabled={pending}
                      onClick={() => remove(r.id)}
                    >
                      {isEn ? 'Delete' : '删除'}
                    </button>
                    <RowMoreButton onOpen={(e) => menu.open(e, itemsFor(r.id))} label={isEn ? 'More actions' : '更多操作'} />
                  </div>
                )}
              </div>
              {/* 结果就地显示：跑一次是有输出的动作，把结果甩到别处等于让人自己去找 */}
              {msg?.id === r.id && msg.text && (
                <p className="small" style={{ margin: '8px 0 0', lineHeight: 1.8, color: msg.ok ? 'var(--text-2)' : 'var(--red)' }}>
                  {msg.text}
                </p>
              )}
            </div>
          );
        })}
        {menu.node}
      </div>
    </Card>
  );
}
