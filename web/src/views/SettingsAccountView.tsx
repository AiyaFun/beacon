'use client';

import React, { useState, useEffect } from 'react';
import { useSearchParams } from 'next/navigation';
import { api } from '@/lib/api';
import { useSession } from '@/lib/session';
import { useRefreshVersion } from '@/lib/compat/next-navigation';
import { useI18n } from '@/lib/i18n';
import { HubHeader } from '@/components/HubHeader';
import { SettingsTabs } from '@/components/SettingsTabs';
import { AccountSecurityCard } from '../app/(app)/settings/AccountSecurityCard';
import { PasswordCard } from '../app/(app)/settings/PasswordCard';
import { AccountDataCard } from '../app/(app)/settings/AccountDataCard';
import { PrivacyCard } from '../app/(app)/settings/PrivacyCard';
import { CustomerSupportCard } from '../app/(app)/settings/CustomerSupportCard';

export default function SettingsAccountView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';
  const { session } = useSession();
  const searchParams = useSearchParams();
  const refreshVersion = useRefreshVersion();

  const [data, setData] = useState<any>(null);
  const [error, setError] = useState('');

  useEffect(() => {
    let cancelled = false;
    api
      .get('/api/app/settings/account')
      .then((res) => {
        if (!cancelled && res && res.ok !== false) {
          setData(res);
          setError('');
        }
      })
      .catch((err: any) => {
        if (!cancelled) setError(err?.message || '加载账号信息失败');
      });
    return () => {
      cancelled = true;
    };
  }, [refreshVersion]);

  const maskedPhone =
    data?.maskedPhone ||
    (data?.phone ? String(data.phone).replace(/^(\d{3})\d{4}(\d{4})$/, '$1****$2') : null);
  const wechatBound = Boolean(data?.wechatBound ?? data?.wechatOpenId);
  const wechatEnabled = Boolean(data?.wechatEnabled ?? true);
  const hasPassword = Boolean(data?.hasPassword);
  const showPasswordCard = Boolean(data?.passwordLoginEnabled || hasPassword);
  const isDemo = Boolean(data?.isDemo ?? (session?.tenantId && session.tenantId.startsWith('demo')));
  const role = data?.role || session?.role || 'member';
  const isOwner = Boolean(data?.isOwner ?? role === 'owner');
  const canExport = Boolean(data?.canExport ?? (role === 'owner' || role === 'admin'));

  return (
    <div className="page-shell">
      <HubHeader
        title={isEn ? 'Settings' : '系统设置'}
        hint={
          isEn
            ? 'Manage login credentials, linked phone / WeChat, privacy policy, and workspace data'
            : '管理手机与微信登录方式绑定、客户支持、隐私安全声明与工作区数据导出/注销'
        }
        tabs={<SettingsTabs active="account" inline />}
      />

      {error && <div className="banner error">{error}</div>}

      {showPasswordCard ? (
        <div className="grid grid-2">
          <AccountSecurityCard
            maskedPhone={maskedPhone}
            wechatBound={wechatBound}
            wechatEnabled={wechatEnabled}
            isDemo={isDemo}
            wxBindOk={searchParams.get('wx_bind') === 'ok'}
            wxBindError={searchParams.get('wx_bind_error') || undefined}
          />
          <PasswordCard hasPassword={hasPassword} />
        </div>
      ) : (
        <AccountSecurityCard
          maskedPhone={maskedPhone}
          wechatBound={wechatBound}
          wechatEnabled={wechatEnabled}
          isDemo={isDemo}
          wxBindOk={searchParams.get('wx_bind') === 'ok'}
          wxBindError={searchParams.get('wx_bind_error') || undefined}
        />
      )}

      <CustomerSupportCard lang={lang} />

      <PrivacyCard />

      <AccountDataCard
        isDemo={isDemo}
        isOwner={isOwner}
        canExport={canExport}
      />
    </div>
  );
}
