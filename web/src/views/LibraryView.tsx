'use client';

import React, { useState, useEffect } from 'react';
import Link from 'next/link';
import { useSession } from '@/lib/session';
import { useI18n } from '@/lib/i18n';
import { LibraryConsole, type LibraryItem } from '@/app/(app)/library/LibraryConsole';
import { parseJson } from '@/lib/json';
import { api } from '@/lib/api';
import { useRefreshVersion } from '@/lib/compat/next-navigation';

export function LibraryView() {
  const { session } = useSession();
  const { lang } = useI18n();
  const isEn = lang === 'en';
  const refreshVer = useRefreshVersion();

  const [data, setData] = useState<any>(null);

  useEffect(() => {
    let cancelled = false;
    api
      .get('/api/app/library/overview')
      .then((res) => {
        if (!cancelled && res && res.ok !== false) {
          setData(res);
        }
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [session?.accountId, refreshVer]);

  const items: LibraryItem[] = (data?.items || []).map((r: any) => ({
    id: r.id,
    title: r.title,
    url: r.url || null,
    author: r.author || null,
    platform: r.platform || null,
    note: r.note || null,
    summary: r.summary || null,
    points: Array.isArray(r.points) ? r.points : parseJson<string[]>(r.points, []),
    analysis: r.analysis || null,
    excerpt: (r.content ?? r.excerpt ?? '').slice(0, 300),
    chars: r.content?.length ?? r.chars ?? 0,
    state: r.state || 'open',
    createdAt: r.createdAt ? String(r.createdAt) : new Date().toISOString(),
  }));

  const topNotice = (
    <div className="banner">
      <span className="muted">
        {isEn
          ? 'Unified Library & Inspiration Inbox — synced automatically with Topic Engine.'
          : '这里与「挑选题 · 灵感箱」共用同一份资料库，存进来的链接与灵感会自动参与选题推荐。'}
      </span>
      <Link href="/topics" style={{ color: 'var(--brand)', fontWeight: 600 }}>
        {isEn ? 'Go to Topic Engine →' : '去选题引擎转化 →'}
      </Link>
    </div>
  );

  return (
    <div className="page-shell">
      <LibraryConsole items={items} hasArkChannel={Boolean(data?.hasArkChannel)} topNotice={topNotice} />
    </div>
  );
}

export default LibraryView;
