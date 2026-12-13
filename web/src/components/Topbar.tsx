'use client';

import React, { useState, useEffect } from 'react';
import Link from 'next/link';
import { useSession } from '@/lib/session';
import { AccountSwitcher } from './AccountSwitcher';
import { LanguageSwitcher } from './LanguageSwitcher';
import { NotificationBell } from './NotificationBell';
import { ModelStatusBadge } from './ModelStatusBadge';
import { MobileNav } from './MobileNav';
import { Icon } from './icons';
import { visibleNav } from '@/lib/nav';
import { api } from '@/lib/api';

export function Topbar() {
  const { session } = useSession();
  const [accounts, setAccounts] = useState<any[]>([]);
  const [notifCount, setNotifCount] = useState(0);
  const [notifItems, setNotifItems] = useState<any[]>([]);

  useEffect(() => {
    if (!session) return;
    let alive = true;
    api.get('/api/app/notifications').then((res) => {
      if (!alive || !res || res.ok === false) return;
      setNotifCount(Number(res.count ?? 0));
      setNotifItems(Array.isArray(res.items) ? res.items : []);
    }).catch(() => {});
    return () => { alive = false; };
  }, [session?.memberId, session?.workspaceId]);

  useEffect(() => {
    if (session) {
      const list = Array.isArray(session.accounts) ? session.accounts : [];
      if (list.length > 0) {
        setAccounts(list.map((a: any) => ({
          id: a.id,
          name: a.name || '我的账号',
          platform: a.platform || 'multi',
          platformLabel: a.platformLabel || a.platform || '综合',
        })));
      } else {
        setAccounts([{
          id: session.accountId,
          name: session.memberName || '我的账号',
          platform: 'wechat',
          platformLabel: '微信公众号',
        }]);
      }
    }
  }, [session]);

  return (
    <div className="topbar">
      <MobileNav nav={visibleNav()} />
      <div className="row topbar-account" style={{ gap: 10 }}>
        {session && (
          <AccountSwitcher
            currentId={session.accountId}
            accounts={accounts.length > 0 ? accounts : [{ id: session.accountId, name: session.memberName || '我的账号', platform: 'other', platformLabel: '默认' }]}
          />
        )}
      </div>
      <div className="spacer" />
      <ModelStatusBadge isDemo={Boolean((session as any)?.isDemo)} rawLabel="智能体调度引擎" />
      <Link
        href="/settings"
        className="topbar-icon-btn"
        title="系统设置"
        aria-label="系统设置"
      >
        <Icon.settings size={16} />
      </Link>
      <LanguageSwitcher />
      <NotificationBell count={notifCount} items={notifItems} />
    </div>
  );
}

export default Topbar;
