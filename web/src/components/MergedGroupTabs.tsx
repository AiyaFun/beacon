'use client';

import React from 'react';
import Link from 'next/link';
import { useI18n } from '@/lib/i18n';

export function ClientTabs({
  active,
  inline = true,
}: {
  active: 'extension' | 'desktop';
  inline?: boolean;
}) {
  const { lang } = useI18n();
  const isEn = lang === 'en';
  const tabs = [
    { key: 'extension', href: '/extension', label: isEn ? 'Browser Extension' : '浏览器采集插件' },
    { key: 'desktop', href: '/desktop', label: isEn ? 'Desktop App' : '桌面客户端' },
  ] as const;

  return (
    <div className={`tabs${inline ? ' tabs-inline' : ''}`} style={{ marginBottom: inline ? 0 : 14 }}>
      {tabs.map((t) => (
        <Link key={t.key} href={t.href} className={`tab${t.key === active ? ' active' : ''}`}>
          {t.label}
        </Link>
      ))}
    </div>
  );
}

export function SupportTabs({
  active,
  inline = true,
}: {
  active: 'help' | 'feedback';
  inline?: boolean;
}) {
  const { lang } = useI18n();
  const isEn = lang === 'en';
  const tabs = [
    { key: 'help', href: '/help', label: isEn ? 'Help & Docs' : '使用帮助' },
    { key: 'feedback', href: '/feedback', label: isEn ? 'Feedback' : '问题反馈' },
  ] as const;

  return (
    <div className={`tabs${inline ? ' tabs-inline' : ''}`} style={{ marginBottom: inline ? 0 : 14 }}>
      {tabs.map((t) => (
        <Link key={t.key} href={t.href} className={`tab${t.key === active ? ' active' : ''}`}>
          {t.label}
        </Link>
      ))}
    </div>
  );
}

export function MergedGroupTabs(_props: { pathname: string }) {
  return null;
}
