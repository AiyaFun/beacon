import React, { useState, useEffect } from 'react';
import { api } from '@/lib/api';
import { useSession } from '@/lib/session';
import { useRefreshVersion } from '@/lib/compat/next-navigation';
import { useI18n } from '@/lib/i18n';
import { Card } from '@/components/ui';
import { HubHeader } from '@/components/HubHeader';
import { AccountSecurityCard } from '../app/(app)/settings/AccountSecurityCard';
import { PasswordCard } from '../app/(app)/settings/PasswordCard';
import { AccountDataCard } from '../app/(app)/settings/AccountDataCard';
import { PrivacyCard } from '../app/(app)/settings/PrivacyCard';
import { CustomerSupportCard } from '../app/(app)/settings/CustomerSupportCard';

export default function SettingsAccountView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';
  const { session } = useSession();

  const [loading, setLoading] = useState(true);
  const [data, setData] = useState<any>(null);
  const refreshVersion = useRefreshVersion();
  const [error, setError] = useState('');

  const loadData = async () => {
    try {
      setLoading(true);
      const res = await api.get('/api/app/settings/account');
      if (res && res.ok !== false) {
        setData(res);
      }
    } catch (err: any) {
      setError(err?.message || '加载账号信息失败');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadData();
  }, [refreshVersion]);

  const maskedPhone = data?.maskedPhone || (data?.phone ? data.phone.replace(/^(\d{3})\d{4}(\d{4})$/, '$1****$2') : null);
  const hasWechat = Boolean(data?.wechatBound ?? data?.wechatOpenId);
  const hasPassword = Boolean(data?.hasPassword);
  const isOwner = Boolean(data?.isOwner ?? (session?.role === 'owner'));

  return (
    <div style={{ maxWidth: 800, margin: '0 auto', paddingBottom: 40 }}>
      <HubHeader
        title={isEn ? 'Account & Security' : '账号与安全'}
        hint={isEn ? 'Manage login credentials, linked phone / WeChat, and workspace data' : '管理手机与微信绑定、登录密码、个人隐私与工作区数据注销'}
      />

      {error && <div className="banner error" style={{ marginBottom: 16 }}>{error}</div>}

      <div style={{ marginBottom: 24 }}>
        <AccountSecurityCard
          phone={maskedPhone}
          hasWechat={hasWechat}
          canUnbindWechat={Boolean(maskedPhone)}
          canUnbindPhone={hasWechat || hasPassword}
          lang={lang}
        />
      </div>

      <div style={{ marginBottom: 24 }}>
        <PasswordCard
          hasPassword={hasPassword}
          lang={lang}
        />
      </div>

      <div style={{ marginBottom: 24 }}>
        <PrivacyCard lang={lang} />
      </div>

      <div style={{ marginBottom: 24 }}>
        <CustomerSupportCard lang={lang} />
      </div>

      <div style={{ marginBottom: 24 }}>
        <AccountDataCard
          isOwner={isOwner}
          lang={lang}
        />
      </div>
    </div>
  );
}
