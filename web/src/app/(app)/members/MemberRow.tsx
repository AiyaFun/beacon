'use client';

import { useState, useTransition } from 'react';
import { useRouter } from 'next/navigation';
import { ROLE_LABEL, type Role } from '@/lib/rbac';
import { useI18n } from '@/lib/i18n';
import { actIssueLoginLink, actChangeRole, actSetMemberStatus, actRemoveMember } from './actions';

const ROLE_LABEL_EN: Record<Role, string> = {
  owner: 'Owner',
  admin: 'Admin',
  editor: 'Editor',
  viewer: 'Viewer',
};

// 单个成员的操作条：改角色 / 停用恢复 / 移除。
// locked=true 时（owner 或自己）只展示角色，不给任何入口——边界在 actions 里也再拦一次。

  async function goMembers(path: string, body: unknown): Promise<{ ok: boolean; error?: string; token?: string; url?: string; memberName?: string; message?: string } | null> {
    const base = process.env.NEXT_PUBLIC_BEACON_GO_API;
    if (!base) return null;
    try {
      const res = await fetch(`${base.replace(/\/+$/, '')}/api/app/members/${path}`, {
        method: 'POST', credentials: 'include', headers: { 'content-type': 'application/json' },
        body: JSON.stringify(body),
      });
      if (res.status === 401 || res.status === 403) return await res.json();
      return res.ok ? await res.json() : null;
    } catch { return null; }
  }

export function MemberRow({
  id,
  name,
  role,
  status,
  locked,
  lockReason,
  roles,
  canIssueLoginLink,
}: {
  id: string;
  name: string;
  role: string;
  status: string;
  locked: boolean;
  lockReason?: string;
  /** 可授予的角色由服务端按部署形态算好传进来（客户端读不到 BEACON_EDITION） */
  roles: Role[];
  /** 这个部署形态给不给「本机登录链接」（SaaS 有短信/微信登录，不需要也不该有） */
  canIssueLoginLink: boolean;
}) {
  const { lang } = useI18n();
  const router = useRouter();
  const [pending, start] = useTransition();
  const [msg, setMsg] = useState('');
  const [link, setLink] = useState('');

  function run(fn: () => Promise<{ ok: boolean; error?: string }>, confirm?: string) {
    if (confirm && !window.confirm(confirm)) return;
    setMsg('');
    start(async () => {
      const r = await fn();
      if (!r.ok) setMsg(r.error ?? (lang === 'en' ? 'Operation failed' : '操作失败'));
      else router.refresh();
      setTimeout(() => setMsg(''), 3500);
    });
  }

  if (locked) {
    return (
      <div className="row wrap" style={{ gap: 8, alignItems: 'center' }}>
        <span className="badge badge-gray">
          {lang === 'en' ? (ROLE_LABEL_EN[role as Role] ?? role) : (ROLE_LABEL[role as keyof typeof ROLE_LABEL] ?? role)}
        </span>
        {lockReason && <span className="small muted">{lockReason}</span>}
      </div>
    );
  }

  return (
    <div className="row wrap" style={{ gap: 8, alignItems: 'center' }}>
      <select
        className="select"
        style={{ width: 'auto' }}
        value={role}
        disabled={pending}
        onChange={(e) => run(async () => (await goMembers('role', { memberId: id, role: e.target.value })) ?? actChangeRole(id, e.target.value))}
      >
        {roles.map((r) => (
          <option key={r} value={r}>{lang === 'en' ? ROLE_LABEL_EN[r] : ROLE_LABEL[r]}</option>
        ))}
      </select>
      {/* 一次性登录链接：企业版里客户可能压根没配企业应用机器人，
          那样同事从头到尾登不进来。权力来源是「已登录的管理员」，
          不是「知道装机口令的人」——那个口令是印在桌面说明书上的一次性凭证。 */}
      {canIssueLoginLink && status === 'active' && (
        <button
          className="btn btn-sm btn-ghost"
          disabled={pending}
          onClick={() =>
            start(async () => {
              setMsg(''); setLink('');
              const r = (await goMembers('login-link', { memberId: id })) ?? await actIssueLoginLink(id);
              if (!r.ok) { setMsg(r.error ?? (lang === 'en' ? 'Generation failed' : '生成失败')); return; }
              setLink(r.url ?? '');
            })
          }
        >
          {lang === 'en' ? 'Create Login Link' : '生成登录链接'}
        </button>
      )}
      {status === 'active' ? (
        <button
          className="btn btn-sm btn-ghost"
          disabled={pending}
          onClick={() =>
            run(
              async () => (await goMembers('status', { memberId: id, status: 'suspended' })) ?? actSetMemberStatus(id, 'suspended'),
              lang === 'en'
                ? `Suspend "${name}"? Active login sessions will expire immediately, data will be preserved.`
                : `确认停用「${name}」？其登录会话会立即失效，数据保留。`,
            )
          }
        >
          {lang === 'en' ? 'Suspend' : '停用'}
        </button>
      ) : (
        <button className="btn btn-sm btn-ghost" disabled={pending} onClick={() => run(async () => (await goMembers('status', { memberId: id, status: 'active' })) ?? actSetMemberStatus(id, 'active'))}>
          {lang === 'en' ? 'Activate' : '恢复'}
        </button>
      )}
      <button
        className="btn btn-sm btn-ghost"
        style={{ color: 'var(--red)' }}
        disabled={pending}
        onClick={() =>
          run(
            async () => (await goMembers('remove', { memberId: id })) ?? actRemoveMember(id),
            lang === 'en'
              ? `Remove "${name}"? This member will lose all workspace access. This action cannot be undone.`
              : `确认移除「${name}」？该成员将失去本工作区的全部访问权，此操作不可撤销。`,
          )
        }
      >
        {lang === 'en' ? 'Remove' : '移除'}
      </button>
      {msg && <span className="small" style={{ color: 'var(--red)' }}>{msg}</span>}
      {link && (
        <span className="row wrap" style={{ gap: 6, flexBasis: '100%', marginTop: 6 }}>
          <input className="input" readOnly value={link} onFocus={(e) => e.currentTarget.select()} style={{ flex: 1, minWidth: 240, fontSize: 12 }} />
          <button
            className="btn btn-sm"
            onClick={() => { void navigator.clipboard?.writeText(link); setMsg(lang === 'en' ? 'Copied' : '已复制'); setTimeout(() => setMsg(''), 2000); }}
          >
            {lang === 'en' ? 'Copy' : '复制'}
          </button>
          {/* 有效期必须写在脸上：用户会以为这是个长期地址，存下来下次再用 */}
          <span className="small muted" style={{ flexBasis: '100%' }}>
            {lang === 'en'
              ? `Valid for 5 minutes, single-use only. Send to "${name}" directly; invalidates once used.`
              : `5 分钟内有效、只能用一次。发给「${name}」本人，用过就失效。`}
          </span>
        </span>
      )}
    </div>
  );
}
