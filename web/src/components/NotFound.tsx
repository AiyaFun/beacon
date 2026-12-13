'use client';

import React from 'react';
import { useI18n } from '@/lib/i18n';

export default function NotFound() {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  return (
    <div style={{ minHeight: '65vh', display: 'flex', alignItems: 'center', justifyContent: 'center', padding: '40px 16px' }}>
      <div className="card" style={{ textAlign: 'center', maxWidth: 440, width: '100%', padding: '36px 28px' }}>
        <div style={{ fontSize: 48, marginBottom: 12 }}>🔍</div>
        <h1 style={{ fontSize: 20, fontWeight: 750, margin: '0 0 8px', color: 'var(--text)' }}>
          {isEn ? 'Page Not Found' : '页面不存在'}
        </h1>
        <p className="small muted" style={{ lineHeight: 1.7, margin: '0 0 24px' }}>
          {isEn
            ? 'The page you are looking for might have been removed or the URL is incorrect.'
            : '你访问的页面可能已被移除或地址有误。'}
        </p>
        <a href="/" className="btn btn-primary">
          {isEn ? 'Back to Home' : '回到首页'}
        </a>
      </div>
    </div>
  );
}
