'use client';

import Link from 'next/link';
import { useI18n } from '@/lib/i18n';

export type SettingsTabKey =
  | 'keys'
  | 'settings'
  | 'notifications'
  | 'members'
  | 'billing'
  | 'account';

export function SettingsTabs({
  active,
  inline,
}: {
  active: SettingsTabKey;
  inline?: boolean;
}) {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  const tabs: { key: SettingsTabKey; label: string; href: string }[] = [
    { key: 'keys', label: isEn ? 'API & Keys' : '接入与密钥', href: '/settings/keys' },
    { key: 'settings', label: isEn ? 'Runtime' : '运行设置', href: '/settings' },
    { key: 'notifications', label: isEn ? 'Channels' : '消息渠道', href: '/notifications' },
    { key: 'members', label: isEn ? 'Members' : '成员与权限', href: '/members' },
    { key: 'billing', label: isEn ? 'Billing' : '套餐与计费', href: '/billing' },
    { key: 'account', label: isEn ? 'Account' : '账号与安全', href: '/settings/account' },
  ];

  return (
    <div className={`tabs${inline ? ' tabs-inline' : ''}`} style={{ marginBottom: inline ? 0 : 18 }}>
      {tabs.map((t) => (
        <Link key={t.key} href={t.href} className={`tab${t.key === active ? ' active' : ''}`}>
          {t.label}
        </Link>
      ))}
    </div>
  );
}
