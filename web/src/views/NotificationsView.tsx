'use client';

import React, { useState, useEffect } from 'react';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { useRefreshVersion } from '@/lib/compat/next-navigation';
import { Card, Stat } from '@/components/ui';
import { HubHeader } from '@/components/HubHeader';
import { SettingsTabs } from '@/components/SettingsTabs';
import { BotIntegrationCard, type BotRow } from '../app/(app)/settings/BotIntegrationCard';

export default function NotificationsView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';
  const refreshVersion = useRefreshVersion();

  const [channels, setChannels] = useState<BotRow[]>([]);
  const [agentOptions, setAgentOptions] = useState<any[]>([]);
  const [error, setError] = useState('');

  useEffect(() => {
    let cancelled = false;
    api
      .get('/api/app/notifications/channels')
      .then((res) => {
        if (cancelled) return;
        if (res && Array.isArray(res.channels)) setChannels(res.channels);
        if (res && Array.isArray(res.agentOptions)) setAgentOptions(res.agentOptions);
        setError('');
      })
      .catch((err: any) => {
        if (!cancelled) setError(err?.message || '加载消息渠道失败');
      });
    return () => {
      cancelled = true;
    };
  }, [refreshVersion]);

  const activeCount = channels.filter((r) => r.enabled).length;
  const erringCount = channels.filter((r) => r.lastError).length;

  return (
    <div className="page-shell">
      <HubHeader
        title={isEn ? 'Settings' : '系统设置'}
        hint={
          isEn
            ? 'Connect Feishu, DingTalk, WeCom, and WeChat iLink bots for inbound ChatOps and scheduled push.'
            : '配置飞书 / 钉钉 / 企业微信 / 个人微信 (iLink) 机器人，支持群内双向交互与每日定时播报'
        }
        tabs={<SettingsTabs active="notifications" inline />}
      />

      {error && <div className="banner error">{error}</div>}

      <div className="grid-stats">
        <Stat label={isEn ? 'Configured Bots' : '已配置机器人'} value={String(channels.length)} foot={isEn ? 'Total integrations' : '个已接入机器人'} />
        <Stat label={isEn ? 'Active Bots' : '启用中渠道'} value={String(activeCount)} foot={isEn ? 'Ready for push & commands' : '正常推送与应答'} />
        <Stat label={isEn ? 'Channel Health' : '链路状态'} value={erringCount > 0 ? String(erringCount) : (isEn ? 'Healthy' : '全部正常')} foot={erringCount > 0 ? (isEn ? 'Bots with recent errors' : '个机器人最近报错') : (isEn ? 'Zero delivery errors' : '无异常告警')} />
      </div>

      <Card
        title={isEn ? 'Messaging & Bot Integrations' : '消息机器人接入'}
        sub={isEn ? 'Supports custom apps (bidirectional dialog + push) and group Webhooks (outbound push)' : '支持自建应用（群聊问答 + 定时推送）与群 Webhook（仅出站推送）'}
      >
        <BotIntegrationCard
          integrations={channels}
          callbackBase={typeof window !== 'undefined' ? window.location.origin : ''}
          agentOptions={agentOptions}
        />
      </Card>
    </div>
  );
}
