'use client';

import React from 'react';
import Link from 'next/link';
import { useI18n } from '@/lib/i18n';
import { HubHeader } from '@/components/HubHeader';
import { OpsNav } from '@/app/(ops)/OpsNav';

export function OpsShell({
  title,
  hint,
  error,
  action,
  children,
}: {
  title: string;
  hint?: React.ReactNode;
  error?: string;
  action?: React.ReactNode;
  children: React.ReactNode;
}) {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  return (
    <div className="ops-page">
      <header className="ops-topbar">
        <div className="ops-topbar-inner">
          <div className="row wrap" style={{ gap: 10, alignItems: 'center' }}>
            <Link href="/ops" className="ops-brand">
              <span className="ops-brand-mark">烽</span>
              <span>{isEn ? 'Beacon · Ops Console' : '烽火台 · 平台运维台'}</span>
            </Link>
            <span className="badge badge-red">{isEn ? 'Cross-Tenant' : '跨租户 · 平台级'}</span>
          </div>
          <OpsNav />
          <Link className="btn btn-sm" href="/">
            {isEn ? '← Back to Workspace' : '← 返回工作台'}
          </Link>
        </div>
      </header>

      <main className="ops-content">
        <div className="page-shell">
          <HubHeader title={title} hint={hint} action={action} />
          {error ? <div className="banner error">{error}</div> : null}
          {children}
        </div>
      </main>
    </div>
  );
}
