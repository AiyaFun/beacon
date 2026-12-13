'use client';

import React from 'react';
import Link from 'next/link';
import { useI18n } from '@/lib/i18n';

export function PublicHeader({ rightSlot }: { rightSlot?: React.ReactNode }) {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  return (
    <header className="public-topbar">
      <div className="public-topbar-inner">
        <Link href="/" className="public-brand">
          <span className="public-brand-mark">烽</span>
          <span>{isEn ? 'Beacon' : '烽火台'}</span>
        </Link>
        <div className="row" style={{ gap: 8, alignItems: 'center' }}>
          {rightSlot}
          <Link href="/" className="btn btn-sm">
            {isEn ? '← Back to Workspace' : '← 返回工作台'}
          </Link>
        </div>
      </div>
    </header>
  );
}
