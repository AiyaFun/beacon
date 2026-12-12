'use client';

import React from 'react';
import { useI18n } from '@/lib/i18n';

export default function NotFound() {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  return (
    <div style={{ minHeight: '60vh', display: 'flex', alignItems: 'center', justifyContent: 'center', padding: '40px 16px' }}>
      <div style={{ textAlign: 'center', maxWidth: 400 }}>
        <div style={{ fontSize: 64, marginBottom: 16 }}>🔍</div>
        <h1 style={{ fontSize: 20, fontWeight: 700, marginBottom: 8, color: 'var(--text-1, #1a1a1a)' }}>
          {isEn ? 'Page Not Found' : '页面不存在'}
        </h1>
        <p style={{ color: 'var(--text-2, #666)', fontSize: 14, lineHeight: 1.7, marginBottom: 24 }}>
          {isEn
            ? 'The page you are looking for might have been removed or the URL is incorrect.'
            : '你访问的页面可能已被移除或地址有误。'}
        </p>
        <a href="/" className="btn btn-primary" style={{ textDecoration: 'none', display: 'inline-block' }}>
          {isEn ? 'Back to Home' : '回到首页'}
        </a>
      </div>
    </div>
  );
}
