'use client';

import { useState, useTransition } from 'react';
import { useRouter } from 'next/navigation';
import { actPasswordLogin } from './actions';
import { useI18n } from '@/lib/i18n';

// 本机密码登录表单（个人创作者小站）。
// 只在 OaLoginPanel 查到「有人设过密码」时被渲染——没人设过就不摆一个必然失败的表单。
export function PasswordLoginForm({ defaultName }: { defaultName?: string }) {
  const { lang } = useI18n();
  const isEn = lang === 'en';
  const router = useRouter();
  const [pending, start] = useTransition();
  const [name, setName] = useState(defaultName ?? '');
  const [password, setPassword] = useState('');
  const [err, setErr] = useState('');

  function submit() {
    setErr('');
    start(async () => {
      const r = await actPasswordLogin(name, password);
      if (!r.ok) {
        setErr(r.message ?? (isEn ? 'Login failed' : '登录失败'));
        return;
      }
      router.replace('/');
      router.refresh();
    });
  }

  return (
    <form
      onSubmit={(e) => { e.preventDefault(); submit(); }}
      style={{ marginTop: 4, display: 'grid', gap: 10 }}
    >
      <div className="field" style={{ margin: 0 }}>
        <div className="field-label">{isEn ? 'Member Name' : '成员名'}</div>
        <input className="input" value={name} onChange={(e) => setName(e.target.value)} placeholder={isEn ? 'Admin name filled during setup' : '装机时填的管理员称呼'} autoComplete="username" />
      </div>
      <div className="field" style={{ margin: 0 }}>
        <div className="field-label">{isEn ? 'Local Password' : '本机密码'}</div>
        <input className="input" type="password" value={password} onChange={(e) => setPassword(e.target.value)} placeholder={isEn ? 'Password configured in setup wizard' : '装机向导里设的那个密码'} autoComplete="current-password" />
      </div>
      {err && <div className="small" style={{ color: 'var(--red)' }}>{err}</div>}
      <button className="btn-auth-primary" type="submit" disabled={pending || !name.trim() || !password}>
        {pending ? (isEn ? 'Logging in…' : '登录中…') : (isEn ? 'Log in' : '登录')}
      </button>
    </form>
  );
}
