'use client';

import Link from 'next/link';
import { usePathname } from 'next/navigation';
import { useI18n } from '@/lib/i18n';

const ITEMS = [
  { href: '/ops', labelZh: '总览', labelEn: 'Overview' },
  { href: '/ops/tenants', labelZh: '租户', labelEn: 'Tenants' },
  { href: '/ops/ai', labelZh: '全域 AI', labelEn: 'Global AI' },
  { href: '/ops/health', labelZh: '采集健康', labelEn: 'Ingest Health' },
  { href: '/ops/parser', labelZh: '解析自愈', labelEn: 'Parser Self-Healing' },
  { href: '/ops/audit', labelZh: '审计日志', labelEn: 'Audit Logs' },
  { href: '/ops/growth', labelZh: '增长漏斗', labelEn: 'Growth Funnel' },
];

export function OpsNav() {
  const rawPath = usePathname() || '/ops';
  const path = rawPath.length > 1 && rawPath.endsWith('/') ? rawPath.slice(0, -1) : rawPath;
  const { lang } = useI18n();
  const isEn = lang === 'en';
  return (
    <nav className="tabs tabs-inline ops-nav" aria-label={isEn ? 'Operations sections' : '运维板块'}>
      {ITEMS.map((it) => {
        const active = it.href === '/ops' ? path === '/ops' : path.startsWith(it.href);
        return (
          <Link
            key={it.href}
            href={it.href}
            className={`tab${active ? ' active' : ''}`}
            aria-current={active ? 'page' : undefined}
          >
            {isEn ? it.labelEn : it.labelZh}
          </Link>
        );
      })}
    </nav>
  );
}
