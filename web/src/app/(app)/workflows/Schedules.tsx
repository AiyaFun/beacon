'use client';

import { useEffect, useState, useTransition } from 'react';
import { useRouter } from 'next/navigation';
import { actCreateSchedule, actToggleSchedule, actDeleteSchedule, actSetScheduleModel } from './schedule-actions';
import { scheduleWhen, DOW, DOW_EN } from '@/lib/workflow/schedule-format';
import { Overlay, DialogCard } from '@/components/Overlay';
import { useContextMenu, RowMoreButton, type ContextMenuItem } from '@/components/ContextMenu';
import { useI18n } from '@/lib/i18n/context';

// 定时智能体：让一条模板每天/每周自己跑。
//
// 【界面上必须先把账说清楚】这是唯一一个「用户睡着时会花他钱」的功能。
// 所以三件事写在脸上，不藏进说明文档：每天最多跑几次、连续失败会自动停、只建计划不真发。

export type ScheduleRow = {
  id: string;
  templateName: string;
  atHour: number;
  atMinute: number;
  weekdays: number[];
  enabled: boolean;
  failStreak: number;
  lastRunAt: string | null;
  lastStatus: string | null;
  lastError: string | null;
  /** 走哪条模型渠道（null = 自动 / 用卡上的） */
  providerId: string | null;
  modelLabel: string;
};

export type AgentOption = { id: string; name: string };
export type ModelOption = { id: string; label: string };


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

export function Schedules({
  rows = [],
  agents = [],
  maxSchedules = 20,
  maxRunsPerDay = 5,
  autoPauseFails = 3,
  readOnly = false,
  scheduleWorks = true,
  models = [],
}: {
  rows?: ScheduleRow[];
  agents?: AgentOption[];
  models?: ModelOption[];
  maxSchedules?: number;
  maxRunsPerDay?: number;
  autoPauseFails?: number;
  readOnly?: boolean;
  scheduleWorks?: boolean;
}) {

  const router = useRouter();
  const { lang } = useI18n();
  const isEn = lang === 'en';
  const [pending, start] = useTransition();
  const [err, setErr] = useState('');
  const [form, setForm] = useState({ templateId: agents[0]?.id ?? '', hour: 9, minute: 0, weekdays: [] as number[], providerId: '' });

  function run(fn: () => Promise<{ ok: boolean; error?: string }>) {
    setErr('');
    start(async () => {
      const r = await fn();
      if (!r.ok) { setErr(r.error ?? (isEn ? 'Operation failed' : '操作失败')); return; }
      router.refresh();
    });
  }

  const menu = useContextMenu();

  function itemsFor(r: { id: string; enabled: boolean }): ContextMenuItem[] {
    if (readOnly) return [];
    return [
      {
        key: 'toggle',
        label: r.enabled ? (isEn ? 'Disable' : '停用') : (isEn ? 'Enable' : '启用'),
        onSelect: () => run(async () => (await goApp('workflows/schedules/toggle', { id: r.id, enabled: !r.enabled })) ?? (await actToggleSchedule(r.id, !r.enabled))),
      },
      {
        key: 'delete',
        label: isEn ? 'Delete schedule' : '删除定时任务',
        danger: true,
        confirm: isEn ? 'Click again to delete' : '再点一次，确认删除',
        onSelect: () => run(async () => (await goApp('workflows/schedules/delete', { id: r.id })) ?? (await actDeleteSchedule(r.id))),
      },
    ];
  }

  const full = rows.length >= maxSchedules;
  /** 新建弹窗（2026-08-26 豆包式）。页头「＋ 定时任务」发事件打开，卡内按钮也能开 */
  const [dialogOpen, setDialogOpen] = useState(false);
  useEffect(() => {
    const open = () => setDialogOpen(true);
    window.addEventListener('beacon:new-schedule', open);
    return () => window.removeEventListener('beacon:new-schedule', open);
  }, []);

  // 定时不会跑的形态（整机版只启一个 next start，用的是空实现的进程内队列）：
  // 直接说清楚，不给配。让用户配一个永不执行的计划比不给这个功能更糟——
  // 他会以为配好了，然后等着看不存在的稿子。
  if (!scheduleWorks) {
    return (
      <div>
        {/* 措辞不写死成某一档形态：这条分支现在**只剩本机开发**会走到
            （整机版 2026-08-21 起是 BEACON_QUEUE=local，定时跑在 web 进程里）。
            只说事实——这台机器上没有在跑，以及怎么才有。 */}
        <p className="small muted" style={{ marginTop: 0 }}>
          {isEn ? (
            <>
              Scheduled runs are not active on this host, so configuring them will not trigger runs at the set time.
              If needed: click &quot;Run Once&quot; manually on the agent cards above; or set <code>BEACON_QUEUE</code> to{' '}
              <code>local</code> (runs inside the web process, default in appliance mode) or <code>bullmq</code> with a worker process.
            </>
          ) : (
            <>
              这台机器上没有在跑定时，配了也不会到点触发，所以这里暂不提供定时计划。
              需要的话：在上面的智能体卡片上点「跑一遍」手动触发；
              或把 <code>BEACON_QUEUE</code> 设成 <code>local</code>（定时跑在网站进程里，整机版就是这么装的）、
              设成 <code>bullmq</code> 并起一个 worker 进程（私有化 compose 里有这个服务）。
            </>
          )}
        </p>
      </div>
    );
  }

  return (
    <div>
      <p className="small muted" style={{ marginTop: 0 }}>
        {/* 这里是 JSX 不是 markdown：写 **粗体** 会把星号原样印在页面上 */}
        {isEn ? (
          <>
            Scheduled runs consume quota, guarded by 3 rules: each workspace <strong>runs at most {maxRunsPerDay} times per day</strong>,
            auto-pauses after {autoPauseFails} consecutive failures, and publish steps only draft without real posting. Times in Beijing Time (UTC+8).
          </>
        ) : (
          <>
            定时跑的是会花钱的东西，所以有三道闸：每个工作区<strong>每天最多跑 {maxRunsPerDay} 次</strong>、
            连续失败 {autoPauseFails} 次自动停用、发布那一步只建计划不会真的发出去。时刻按北京时间。
          </>
        )}
      </p>

      {err && <p className="small" style={{ color: 'var(--red)' }}>{err}</p>}

      {rows.length === 0 ? (
        <p className="small muted">{isEn ? 'No scheduled tasks yet.' : '还没有定时计划。'}</p>
      ) : (
        <div className="stack" style={{ gap: 2, marginBottom: 14 }}>
          {rows.map((r) => (
            <div key={r.id} className="tool-row has-row-more" onContextMenu={(e) => menu.open(e, itemsFor(r))}>
              <span className="run-main">
                <span className="row" style={{ gap: 6, flexWrap: 'wrap' }}>
                  <strong style={{ fontSize: 13 }}>{r.templateName}</strong>
                  <span className="badge badge-gray">{scheduleWhen(Array.isArray(r.weekdays) ? r.weekdays : [], r.atHour, r.atMinute, lang)}</span>
                  {!r.enabled && (
                    <span className="badge badge-amber">
                      {r.failStreak >= autoPauseFails ? (isEn ? 'Auto-paused on failure streak' : '连续失败已自动停用') : (isEn ? 'Disabled' : '已停用')}
                    </span>
                  )}
                  {r.lastStatus === 'failed' && r.enabled && <span className="badge badge-red">{isEn ? 'Failed last run' : '上次失败'}</span>}
                  {r.lastStatus === 'skipped' && <span className="badge badge-amber">{isEn ? 'Capped by daily limit' : '上次被上限拦下'}</span>}
                  {r.lastStatus === 'skipped_manual' && <span className="badge badge-gray">{isEn ? 'Skipped today (manual)' : '今天已手动跳过'}</span>}
                  {models.length > 0 && (readOnly
                    ? <span className="badge badge-gray" title={isEn ? 'Model channel' : '模型渠道'}>{r.modelLabel}</span>
                    : (
                      <select className="input" style={{ width: 'auto', padding: '0 6px', height: 22, fontSize: 12 }} value={r.providerId ?? ''} disabled={pending} title={isEn ? 'Model channel for this schedule' : '这条定时走哪条模型渠道'}
                        onChange={(e) => run(async () => (await goApp('workflows/schedules/set-model', { id: r.id, providerId: e.target.value || null })) ?? (await actSetScheduleModel(r.id, e.target.value || null)))}>
                        {models.map((m) => <option key={m.id} value={m.id === 'auto' ? '' : m.id}>{m.label}</option>)}
                      </select>
                    ))}
                </span>
                <span className="small muted">
                  {r.lastRunAt ? (isEn ? `Last run ${r.lastRunAt}` : `上次 ${r.lastRunAt}`) : (isEn ? 'Never run' : '还没跑过')}
                  {r.lastError ? ` · ${r.lastError}` : ''}
                </span>
              </span>
              {!readOnly && (
                <span className="row" style={{ gap: 6, flexShrink: 0 }}>
                  <button className="btn btn-sm btn-ghost" disabled={pending} onClick={() => run(async () => (await goApp('workflows/schedules/toggle', { id: r.id, enabled: !r.enabled })) ?? (await actToggleSchedule(r.id, !r.enabled)))}>
                    {r.enabled ? (isEn ? 'Disable' : '停用') : (isEn ? 'Enable' : '启用')}
                  </button>
                  <button className="btn btn-sm btn-ghost" disabled={pending} onClick={() => run(async () => (await goApp('workflows/schedules/delete', { id: r.id })) ?? (await actDeleteSchedule(r.id)))}>
                    {isEn ? 'Delete' : '删除'}
                  </button>
                  <RowMoreButton onOpen={(e) => menu.open(e, itemsFor(r))} label={isEn ? 'More actions' : '更多操作'} />
                </span>
              )}
            </div>
          ))}
          {menu.node}
        </div>
      )}

      {/* 卡内不再放新建按钮：页头右侧已有「＋ 定时任务」（用户 2026-08-26：
          「顶部已经有任务新建了，下面就直接不要了」）。上限满时保存动作由服务端闸拦。 */}

      {dialogOpen && !readOnly && agents.length > 0 && (
        <Overlay label={isEn ? 'New Scheduled Task' : '新建定时任务'} onClose={() => setDialogOpen(false)} closable={!pending}>
          <DialogCard
            size="md"
            title={isEn ? 'New Scheduled Task' : '新建定时任务'}
            subtitle={
              isEn
                ? `Beijing Time (UTC+8) · Max ${maxRunsPerDay} runs/day · Auto-paused after ${autoPauseFails} consecutive failures`
                : `时刻按北京时间 · 每天最多跑 ${maxRunsPerDay} 次 · 连续失败 ${autoPauseFails} 次自动停用`
            }
            onClose={() => setDialogOpen(false)}
            closeDisabled={pending}
            closeLabel={isEn ? 'Close' : '关闭'}
            footer={
              <>
                <button type="button" className="btn btn-sm" onClick={() => setDialogOpen(false)} disabled={pending}>
                  {isEn ? 'Cancel' : '取消'}
                </button>
                <button
                  type="button"
                  className="btn btn-sm btn-primary"
                  disabled={pending || full || !form.templateId}
                  onClick={() => run(async () => { const r = (await goApp('workflows/schedules/create', { templateId: form.templateId, atHour: form.hour, atMinute: form.minute, weekdays: form.weekdays, providerId: form.providerId || null })) ?? (await actCreateSchedule({ templateId: form.templateId, atHour: form.hour, atMinute: form.minute, weekdays: form.weekdays, providerId: form.providerId || null })); if (r?.ok !== false) setDialogOpen(false); return r; })}
                >
                  {isEn ? 'Save' : '保存'}
                </button>
              </>
            }
          >
            <div>
              <label className="field-label">{isEn ? 'Target Agent' : '哪个智能体'}</label>
              <select className="select" value={form.templateId} onChange={(e) => setForm({ ...form, templateId: e.target.value })} aria-label={isEn ? 'Select agent' : '选智能体'}>
                {agents.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
              </select>
            </div>
            {models.length > 0 && (
              <div>
                <label className="field-label">{isEn ? 'Model channel' : '用哪个模型'}</label>
                <select className="select" value={form.providerId} onChange={(e) => setForm({ ...form, providerId: e.target.value })} aria-label={isEn ? 'Model channel' : '模型渠道'}>
                  {models.map((m) => <option key={m.id} value={m.id === 'auto' ? '' : m.id}>{m.label}</option>)}
                </select>
              </div>
            )}
            <div className="row" style={{ gap: 10 }}>
              <div style={{ flex: 1 }}>
                <label className="field-label">{isEn ? 'Hour' : '几点'}</label>
                <select className="select" value={form.hour} onChange={(e) => setForm({ ...form, hour: Number(e.target.value) })} aria-label={isEn ? 'Hour' : '小时'}>
                  {Array.from({ length: 24 }, (_, h) => <option key={h} value={h}>{String(h).padStart(2, '0')}{isEn ? ':00' : ' 点'}</option>)}
                </select>
              </div>
              <div style={{ flex: 1 }}>
                <label className="field-label">{isEn ? 'Minute' : '几分（整十）'}</label>
                <select className="select" value={form.minute} onChange={(e) => setForm({ ...form, minute: Number(e.target.value) })} aria-label={isEn ? 'Minute' : '分钟'}>
                  {[0, 10, 20, 30, 40, 50].map((m) => <option key={m} value={m}>{String(m).padStart(2, '0')}{isEn ? ' min' : ' 分'}</option>)}
                </select>
              </div>
            </div>
            <div>
              <div className="field-label">{isEn ? 'Repeat' : '重复'}</div>
              <div className="row wrap" style={{ gap: 10 }}>
                {(isEn ? DOW_EN : DOW).map((d, i) => (
                  <label key={i} className="row small" style={{ gap: 5, cursor: 'pointer' }}>
                    <input
                      type="checkbox"
                      checked={form.weekdays.includes(i)}
                      onChange={() => setForm({ ...form, weekdays: form.weekdays.includes(i) ? form.weekdays.filter((x) => x !== i) : [...form.weekdays, i].sort() })}
                    />
                    {d}
                  </label>
                ))}
                <span className="small muted">{isEn ? '(None checked = Daily)' : '（都不勾 = 每天）'}</span>
              </div>
            </div>
            {err && <div className="small" style={{ color: 'var(--red)' }}>{err}</div>}
          </DialogCard>
        </Overlay>
      )}

      {agents.length === 0 && <p className="small muted">{isEn ? 'Install an agent first before configuring a schedule.' : '先装一个智能体，才能给它排定时。'}</p>}
    </div>
  );
}
