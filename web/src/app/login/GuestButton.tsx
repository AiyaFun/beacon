'use client';

import { useTransition } from 'react';
import { useRouter } from 'next/navigation';
import { actGuestLogin } from './actions';
import { useI18n } from '@/lib/i18n';

export function GuestButton() {
  const { lang } = useI18n();
  const isEn = lang === 'en';
  const [pending, start] = useTransition();
  const router = useRouter();

  function go() {
    start(async () => {
      const r = await actGuestLogin();
      if (r.ok) {
        router.replace('/');
        router.refresh();
      }
    });
  }

  return (
    <div style={{ marginTop: 18 }}>
      <div className="login-divider" style={{ marginBottom: 12 }}>
        <span>{isEn ? 'or' : '或'}</span>
      </div>
      <button
        type="button"
        className="btn-auth-outline"
        onClick={go}
        disabled={pending}
      >
        {pending ? (isEn ? 'Entering demo…' : '进入演示中…') : (isEn ? '👀 Guest Access · Try Demo' : '👀 游客访问 · 免注册体验')}
      </button>
      <div className="small muted" style={{ textAlign: 'center', marginTop: 8 }}>
        {isEn
          ? 'No registration needed. Explore demo workspace with sample data (read-only)'
          : '无需注册，直接进入含示例数据的演示工作台（只读）'}
      </div>
    </div>
  );
}
