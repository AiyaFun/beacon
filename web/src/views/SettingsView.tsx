import React, { useState, useEffect } from 'react';
import Link from 'next/link';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { useRefreshVersion } from '@/lib/compat/next-navigation';
import { Card, Stat } from '@/components/ui';
import { Icon } from '@/components/icons';
import { HubHeader } from '@/components/HubHeader';
import { AutomationCard } from '../app/(app)/settings/AutomationCard';
import { LocalShellCard } from '../app/(app)/settings/LocalShellCard';

export default function SettingsView() {
  const { lang, dict } = useI18n();
  const isEn = lang === 'en';

  const [loading, setLoading] = useState(true);
  const [data, setData] = useState<any>(null);
  const [error, setError] = useState('');

  const loadData = async () => {
    try {
      setLoading(true);
      const res = await api.get('/api/app/settings');
      if (res && res.ok !== false) {
        setData(res);
      }
    } catch (err: any) {
      setError(err?.message || '加载设置失败');
    } finally {
      setLoading(false);
    }
  };

  const refreshVersion = useRefreshVersion();
  useEffect(() => {
    loadData();
  }, [refreshVersion]);

  const automationConfig = data?.automation?.config || data?.automationConfig || {};
  const lastRuns = data?.automation?.lastRuns || data?.lastRuns || {};
  const shellCfg = data?.shell || data?.shellCfg || {
    shellEnabled: false,
    shellAllow: '[]',
    shellRoot: null,
    shellExecMode: 'allowlist',
    shellTimeoutSec: 20,
    browserCdpUrl: null,
  };

  return (
    <div style={{ maxWidth: 1000, margin: '0 auto', paddingBottom: 40 }}>
      <HubHeader
        title={isEn ? 'Settings' : '运行设置'}
        hint={
          isEn
            ? 'Background jobs, data source status & semantic vector status'
            : '后台任务、数据源与语义向量的实况 · 所有要填 Key 的地方都在「接入与密钥」'
        }
        action={
          <Link href="/settings/keys" className="btn btn-sm btn-primary">
            <Icon.cpu size={13} /> {isEn ? 'API Keys & Channels' : '接入与密钥'}
          </Link>
        }
      />

      {error && <div className="banner error" style={{ marginBottom: 16 }}>{error}</div>}

      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(200px, 1fr))', gap: 16, marginBottom: 24 }}>
        <Stat
          label={isEn ? 'Model Providers' : '模型渠道'}
          value={String(data?.stats?.providers ?? data?.providersCount ?? 0)}
          hint={isEn ? 'Configured BYOK providers' : '条已配置渠道'}
        />
        <Stat
          label={isEn ? 'Background Jobs' : '后台自动化任务'}
          value={String(Object.keys(lastRuns).length)}
          hint={isEn ? 'Active scheduled routines' : '个周期性调度作业'}
        />
        <Stat
          label={isEn ? 'Semantic Vector' : '向量引擎'}
          value={data?.embed?.model || data?.embed?.engine || 'Local Embedding'}
          hint={data?.embed?.status || (data?.embed?.mocked ? (isEn ? 'Local fallback' : '本地降级模式') : (isEn ? 'Ready' : '正常就绪'))}
        />
      </div>

      <div style={{ marginBottom: 24 }}>
        <AutomationCard
          config={automationConfig}
          lastRuns={lastRuns}
          canEdit={true}
        />
      </div>

      <div style={{ marginBottom: 24 }}>
        <LocalShellCard
          config={shellCfg}
          canEdit={true}
        />
      </div>
    </div>
  );
}
