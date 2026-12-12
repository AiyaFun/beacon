import React, { useState, useEffect } from 'react';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { Card, Stat } from '@/components/ui';
import { HubHeader } from '@/components/HubHeader';
import { BotIntegrationCard, type BotRow } from '../app/(app)/settings/BotIntegrationCard';

export default function NotificationsView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  const [loading, setLoading] = useState(true);
  const [channels, setChannels] = useState<BotRow[]>([]);
  const [agentOptions, setAgentOptions] = useState<any[]>([]);
  const [error, setError] = useState('');

  const loadData = async () => {
    try {
      setLoading(true);
      const res = await api.get('/api/app/notifications/channels');
      if (res && res.channels) {
        setChannels(res.channels);
      }
      if (res && res.agentOptions) {
        setAgentOptions(res.agentOptions);
      }
    } catch (err: any) {
      setError(err?.message || '加载消息渠道失败');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadData();
  }, []);

  const activeCount = channels.filter((r) => r.enabled).length;

  return (
    <div style={{ maxWidth: 1000, margin: '0 auto', paddingBottom: 40 }}>
      <HubHeader
        title={isEn ? 'Notification Channels' : '消息渠道'}
        hint={
          isEn
            ? 'Connect Feishu, DingTalk, WeCom, and WeChat iLink bots for inbound/outbound push.'
            : '配置飞书 / 钉钉 / 企业微信 / 个人微信 (iLink) 机器人，支持双向交互与每日定时播报。'
        }
      />

      {error && <div className="banner error" style={{ marginBottom: 16 }}>{error}</div>}

      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(200px, 1fr))', gap: 16, marginBottom: 24 }}>
        <Stat label={isEn ? 'Configured Bots' : '已配置渠道'} value={String(channels.length)} hint={isEn ? 'Total integrations' : '个机器人'} />
        <Stat label={isEn ? 'Active Bots' : '已启用渠道'} value={String(activeCount)} hint={isEn ? 'Ready for push & commands' : '正常推送与应答'} />
      </div>

      <div style={{ marginBottom: 24 }}>
        <BotIntegrationCard
          integrations={channels}
          callbackBase={typeof window !== 'undefined' ? window.location.origin : ''}
          agentOptions={agentOptions}
          lang={lang}
        />
      </div>
    </div>
  );
}
