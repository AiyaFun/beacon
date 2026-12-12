'use client';

import { useState, useTransition } from 'react';
import { useRouter } from 'next/navigation';
import { useContextMenu, type ContextMenuItem } from '@/components/ContextMenu';
import { actSavePreset, actTogglePreset, actDeletePreset } from './preset-actions';
import { AUTH_GROUPS, groupOf, toolsForGroups, type AuthGroupKey } from '@/lib/agent/auth-groups';
import { useI18n } from '@/lib/i18n/context';

// ── 一键任务的管理区（/workflows#presets）────────────────────────────────────
//
// 【零新路由】它挂在智能体那一页的锚点区块里，而不是造一个 /presets。
// 定时也在这一页——「配一次、以后一键或到点自动跑」本来就是同一件事的两种触发。

export type PresetRow = {
  id: string;
  title: string;
  goal: string;
  agentTemplateId: string | null;
  authMode: string;
  preauthorizedTools: string[];
  enabled: boolean;
  /** 走哪条模型渠道：null = 自动 */
  providerId: string | null;
};

export type ModelOption = { id: string; label: string; note?: string };

export type AgentOption = { id: string; label: string; autonomous: boolean };
export type ToolOption = { name: string; label: string; costly?: boolean; contract?: boolean };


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

export function PresetManager({
  presets,
  agents,
  tools,
  models = [],
}: {
  presets: PresetRow[];
  agents: AgentOption[];
  tools: ToolOption[];
  /** 可选的模型渠道（lib/llm/selectable.ts）；空 = 不显示选择 */
  models?: ModelOption[];
}) {
  const router = useRouter();
  const { lang } = useI18n();
  const isEn = lang === 'en';
  const [pending, start] = useTransition();
  const [editing, setEditing] = useState<PresetRow | null>(null);
  const [err, setErr] = useState('');
  const menu = useContextMenu();

  const blank = (): PresetRow => ({
    id: '', title: '', goal: '', agentTemplateId: null,
    authMode: 'unattended', preauthorizedTools: [], enabled: true, providerId: null,
  });

  function save(row: PresetRow) {
    setErr('');
    start(async () => {
      const r = (await goApp('workflows/presets/save', {
        id: row.id || undefined,
        title: row.title,
        goal: row.goal,
        agentTemplateId: row.agentTemplateId,
        authMode: row.authMode,
        preauthorizedTools: row.preauthorizedTools,
        providerId: row.providerId,
      })) ?? (await actSavePreset({
        id: row.id || undefined,
        title: row.title,
        goal: row.goal,
        agentTemplateId: row.agentTemplateId,
        authMode: row.authMode,
        preauthorizedTools: row.preauthorizedTools,
        providerId: row.providerId,
      }));
      if (!r.ok) { setErr(r.error ?? (isEn ? 'Failed to save' : '没能保存')); return; }
      setEditing(null);
      router.refresh();
    });
  }

  function act(fn: () => Promise<{ ok: boolean; error?: string }>) {
    setErr('');
    start(async () => {
      const r = await fn();
      if (!r.ok) { setErr(r.error ?? (isEn ? 'Failed to complete' : '没能完成')); return; }
      router.refresh();
    });
  }

  return (
    <div id="presets" style={{ scrollMarginTop: 80 }}>
      {/* 标题与说明**不在这里再印一遍**：外面包着的 Card 已经有同一句 title/sub
          （用户 2026-08-26 截图里「一键任务」上下两行连着出现两次）。这里只留动作按钮。 */}
      <div className="row" style={{ justifyContent: 'flex-end', marginBottom: 10 }}>
        <button className="btn btn-sm" disabled={pending} onClick={() => setEditing(blank())}>
          {isEn ? '＋ New Preset' : '＋ 新建一张'}
        </button>
      </div>

      {presets.length === 0 && !editing && (
        <p className="small muted">
          {isEn ? 'No one-click tasks yet. Save recurring tasks as cards to dispatch with a single click.' : '还没有一键任务。反复要做的事存成一张卡，以后点一下就派。'}
        </p>
      )}

      <div className="stack" style={{ gap: 8 }}>
        {presets.map((p) => (
          <div
            key={p.id}
            className="row-between wrap has-row-more"
            style={{ gap: 8, padding: '8px 0', borderTop: '1px solid var(--line)' }}
            onContextMenu={(e) => menu.open(e, [
              { key: 'edit', label: isEn ? 'Edit' : '编辑', onSelect: () => setEditing(p) },
              {
                key: 'toggle',
                label: p.enabled ? (isEn ? 'Disable' : '停用') : (isEn ? 'Enable' : '启用'),
                onSelect: () => act(async () => (await goApp('workflows/presets/toggle', { id: p.id, enabled: !p.enabled })) ?? (await actTogglePreset(p.id, !p.enabled))),
              },
              {
                key: 'delete',
                label: isEn ? 'Delete preset' : '删除一键任务',
                danger: true,
                confirm: isEn ? 'Click again to delete' : '再点一次，确认删除',
                onSelect: () => act(async () => (await goApp('workflows/presets/delete', { id: p.id })) ?? (await actDeletePreset(p.id))),
              },
            ] satisfies ContextMenuItem[])}
          >
            <span className="row wrap" style={{ gap: 8, minWidth: 0, alignItems: 'baseline' }}>
              <strong className="small">⚡ {p.title}</strong>
              <span className="small muted" style={{ minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis' }}>
                {(p.goal ?? '').slice(0, 40)}{(p.goal ?? '').length > 40 ? '…' : ''}
              </span>
              {p.agentTemplateId && (
                <span className="badge badge-gray">
                  {agents.find((a) => a.id === p.agentTemplateId)?.label ?? (isEn ? '(Agent deleted)' : '（智能体已删除）')}
                </span>
              )}
              {(p.preauthorizedTools ?? []).length > 0 && (
                <span className="badge badge-amber">{isEn ? `${(p.preauthorizedTools ?? []).length} actions authorized` : `已授权 ${(p.preauthorizedTools ?? []).length} 个动作`}</span>
              )}
              {!p.enabled && <span className="badge badge-gray">{isEn ? 'Disabled' : '已停用'}</span>}
            </span>
            <span className="row" style={{ gap: 6 }}>
              <button className="btn btn-sm btn-ghost" disabled={pending} onClick={() => setEditing(p)}>{isEn ? 'Edit' : '改'}</button>
              <button className="btn btn-sm btn-ghost" disabled={pending} onClick={() => act(async () => (await goApp('workflows/presets/toggle', { id: p.id, enabled: !p.enabled })) ?? (await actTogglePreset(p.id, !p.enabled)))}>
                {p.enabled ? (isEn ? 'Disable' : '停用') : (isEn ? 'Enable' : '启用')}
              </button>
              <button className="btn btn-sm btn-ghost" disabled={pending} onClick={() => act(async () => (await goApp('workflows/presets/delete', { id: p.id })) ?? (await actDeletePreset(p.id)))}>{isEn ? 'Delete' : '删'}</button>
            </span>
          </div>
        ))}
        {menu.node}
      </div>

      {editing && <PresetForm row={editing} agents={agents} tools={tools} models={models} pending={pending} onCancel={() => setEditing(null)} onSave={save} />}
      {err && <div className="small" style={{ marginTop: 8, color: 'var(--red)' }}>{err}</div>}
    </div>
  );
}

function PresetForm({
  row, agents, tools, models, pending, onCancel, onSave,
}: {
  row: PresetRow;
  agents: AgentOption[];
  tools: ToolOption[];
  models: ModelOption[];
  pending: boolean;
  onCancel: () => void;
  onSave: (r: PresetRow) => void;
}) {
  const { lang } = useI18n();
  const isEn = lang === 'en';
  const [draft, setDraft] = useState<PresetRow>(row);
  const checked = new Set<AuthGroupKey>(
    AUTH_GROUPS.filter((g) => tools.some((t) => groupOf(t) === g.key && draft.preauthorizedTools.includes(t.name))).map((g) => g.key),
  );

  function toggleGroup(key: AuthGroupKey) {
    const next = new Set(checked);
    if (next.has(key)) next.delete(key); else next.add(key);
    const names = toolsForGroups(tools, [...next]);
    setDraft({ ...draft, preauthorizedTools: names, authMode: names.length ? 'preauthorized' : 'confirm_each' });
  }
  const askEach = draft.authMode !== 'unattended';

  return (
    <div className="card" style={{ padding: 14, marginTop: 12 }}>
      <div className="stack" style={{ gap: 10 }}>
        <input
          className="input" placeholder={isEn ? 'Card title, e.g., Review yesterday performance & advise' : '卡片名字，例如：看昨天数据给建议'}
          value={draft.title} disabled={pending}
          onChange={(e) => setDraft({ ...draft, title: e.target.value })}
        />
        <textarea
          className="textarea" rows={3} placeholder={isEn ? 'Goal prompt to dispatch, e.g., Check my post metrics over past 3 days and pick 2 reusable patterns' : '派出去的那句话，例如：看看我最近三天的作品数据，挑两条值得复用的思路'}
          value={draft.goal} disabled={pending}
          onChange={(e) => setDraft({ ...draft, goal: e.target.value })}
        />
        <label className="small">
          {isEn ? 'Assign to: ' : '让谁干：'}
          <select
            className="select" style={{ marginLeft: 8, maxWidth: 280 }}
            value={draft.agentTemplateId ?? ''} disabled={pending}
            onChange={(e) => setDraft({ ...draft, agentTemplateId: e.target.value || null })}
          >
            <option value="">{isEn ? 'General Assistant' : '通用助手'}</option>
            {agents.map((a) => (
              <option key={a.id} value={a.id}>{a.label}{a.autonomous ? (isEn ? ' (Autonomous)' : '（自主）') : ''}</option>
            ))}
          </select>
        </label>
        {models.length > 0 && (
          <label className="small">
            {isEn ? 'Model: ' : '用哪个模型：'}
            <select
              className="select" style={{ marginLeft: 8, maxWidth: 280 }}
              value={draft.providerId ?? ''} disabled={pending}
              onChange={(e) => setDraft({ ...draft, providerId: e.target.value || null })}
              title={isEn ? 'Which model channel this card runs on; a schedule can override it' : '这张卡派出去走哪条渠道；挂成定时时可以在定时上另选'}
            >
              {models.map((m) => <option key={m.id} value={m.id === 'auto' ? '' : m.id}>{m.label}{m.note ? ` · ${m.note}` : ''}</option>)}
            </select>
          </label>
        )}

        <div>
          <div className="small" style={{ marginBottom: 6 }}>{isEn ? 'When dispatched:' : '这张卡派出去时：'}</div>
          <label className="row small" style={{ gap: 8, alignItems: 'flex-start', cursor: 'pointer', marginBottom: 6 }}>
            <input type="radio" name="preset-auth-mode" checked={!askEach} disabled={pending}
              onChange={() => setDraft({ ...draft, authMode: 'unattended', preauthorizedTools: [] })} style={{ marginTop: 3 }} />
            <span><strong>{isEn ? 'Run autonomously' : '直接跑完'}</strong><span className="muted" style={{ marginLeft: 6 }}>{isEn ? 'Execute without asking each step, report at completion (Default)' : '不逐个问你，做完汇报（缺省）'}</span></span>
          </label>
          <label className="row small" style={{ gap: 8, alignItems: 'flex-start', cursor: 'pointer', marginBottom: 6 }}>
            <input type="radio" name="preset-auth-mode" checked={askEach} disabled={pending}
              onChange={() => setDraft({ ...draft, authMode: 'confirm_each', preauthorizedTools: [] })} style={{ marginTop: 3 }} />
            <span><strong>{isEn ? 'Ask before each step' : '每一步都先问我'}</strong><span className="muted" style={{ marginLeft: 6 }}>{isEn ? 'Checked categories below run preauthorized; unchecked will pause and ask' : '下面勾上的几类不用问，没勾的照旧停下来'}</span></span>
          </label>
          {askEach && AUTH_GROUPS.map((g) => {
            const inGroup = tools.filter((t) => groupOf(t) === g.key);
            if (inGroup.length === 0) return null;
            return (
              <label key={g.key} className="row small" style={{ gap: 8, alignItems: 'flex-start', cursor: 'pointer', marginBottom: 6, marginLeft: 24 }}>
                <input type="checkbox" checked={checked.has(g.key)} disabled={pending} onChange={() => toggleGroup(g.key)} style={{ marginTop: 3 }} />
                <span><strong>{isEn ? g.nameEn : g.name}</strong><span className="muted" style={{ marginLeft: 6 }}>{isEn ? g.hintEn : g.hint}</span></span>
              </label>
            );
          })}
          {/* 与派发卡同一条说明：签合约那几样是机制级的闸，勾了也仍然会问 */}
          <div className="small muted">
            {isEn ? (
              <>
                Publish plans, long-term memory, recurring schedules, and new agents <strong>will always ask for confirmation regardless of setting</strong>.
              </>
            ) : (
              <>
                建发布计划、写长期记忆、配定时、拼新智能体这几样<strong>无论选哪种都会再问你一次</strong>。
              </>
            )}
          </div>
        </div>

        <div className="row wrap" style={{ gap: 8 }}>
          <button className="btn btn-sm btn-primary" disabled={pending || !draft.title.trim() || !draft.goal.trim()} onClick={() => onSave(draft)}>
            {pending ? (isEn ? 'Saving...' : '保存中…') : (isEn ? 'Save' : '保存')}
          </button>
          <button className="btn btn-sm btn-ghost" disabled={pending} onClick={onCancel}>{isEn ? 'Cancel' : '取消'}</button>
        </div>
      </div>
    </div>
  );
}
