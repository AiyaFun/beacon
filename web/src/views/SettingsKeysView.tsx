import React, { useState, useEffect } from 'react';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { useRefreshVersion } from '@/lib/compat/next-navigation';
import { Card, Stat, Empty } from '@/components/ui';
import { HubHeader } from '@/components/HubHeader';
import { ProviderForm } from '../app/(app)/settings/ProviderForm';
import { ProviderRow } from '../app/(app)/settings/ProviderRow';
import { FunctionRouting } from '../app/(app)/settings/FunctionRouting';
import { IngestTokenCard } from '../app/(app)/settings/IngestTokenCard';
import { PublishChannelCard } from '../app/(app)/settings/PublishChannelCard';

export default function SettingsKeysView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  const [loading, setLoading] = useState(true);
  const [data, setData] = useState<any>(null);
  const [error, setError] = useState('');

  const refreshVersion = useRefreshVersion();
  const loadData = async () => {
    try {
      setLoading(true);
      const res = await api.get('/api/app/settings/keys');
      if (res && res.ok !== false) {
        setData(res);
      }
    } catch (err: any) {
      setError(err?.message || '加载密钥与渠道失败');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadData();
  }, [refreshVersion]);

  const providers = data?.providers || [];
  const routing = data?.routing || {};
  const ingestTokens = Array.isArray(data?.ingestTokens)
    ? data.ingestTokens
    : Array.isArray(data?.ingest?.active)
      ? data.ingest.active
      : [];
  const publishCredentials = Array.isArray(data?.publishCredentials)
    ? data.publishCredentials
    : data?.publishCreds
      ? Object.entries(data.publishCreds)
          .filter(([, v]: [string, any]) => v && v.configured)
          .map(([platform, v]: [string, any]) => ({ platform, ...v }))
      : [];
  const canManage = data?.canManage !== false;

  return (
    <div style={{ maxWidth: 1000, margin: '0 auto', paddingBottom: 40 }}>
      <HubHeader
        title={isEn ? 'API Keys & Channels' : '接入与密钥'}
        hint={
          isEn
            ? 'BYOK model providers, function routing, publisher tokens, and ingest webhooks.'
            : '配置各大模型厂商 API Key、按功能路由模型、内容发布凭证与内容收集采集令牌。'
        }
      />

      {error && <div className="banner error" style={{ marginBottom: 16 }}>{error}</div>}

      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(200px, 1fr))', gap: 16, marginBottom: 24 }}>
        <Stat label={isEn ? 'Configured Providers' : '已配置渠道'} value={String(providers.length)} hint={isEn ? 'Active LLM channels' : '个大模型供应商'} />
        <Stat label={isEn ? 'Ingest Tokens' : '采集令牌'} value={String(ingestTokens.length)} hint={isEn ? 'Active plugin tokens' : '个可用令牌'} />
      </div>

      {canManage && (
        <div style={{ marginBottom: 24 }}>
          <Card title={isEn ? 'Add Model Provider (BYOK)' : '添加大模型渠道 (BYOK)'} sub={isEn ? 'Connect DeepSeek, Qwen, Kimi, OpenAI, Claude, etc.' : '支持通义千问、DeepSeek、智谱、Kimi、OpenAI 等各大厂商'}>
            <ProviderForm lang={lang} />
          </Card>
        </div>
      )}

      <div style={{ marginBottom: 24 }}>
        <Card title={isEn ? 'Configured Channels' : '已配置的模型渠道'} sub={isEn ? 'Test connectivity or delete channel' : '测试连通性、设为默认或删除'}>
          {providers.length === 0 ? (
            <Empty text={isEn ? 'No model providers configured yet.' : '尚未配置任何大模型渠道'} />
          ) : (
            <div className="plain-list">
              {providers.map((p: any) => (
                <ProviderRow key={p.id} provider={p} canManage={canManage} lang={lang} />
              ))}
            </div>
          )}
        </Card>
      </div>

      {providers.length > 0 && (
        <div style={{ marginBottom: 24 }}>
          <Card title={isEn ? 'Function Routing' : '按功能指定模型'} sub={isEn ? 'Assign different models for scoring, generation, and advisor' : '选题打分、内容生成与智囊团会诊可使用不同的模型以优化成本和效果'}>
            <FunctionRouting providers={providers} routing={routing} canManage={canManage} lang={lang} />
          </Card>
        </div>
      )}

      <div style={{ marginBottom: 24 }}>
        <IngestTokenCard tokens={ingestTokens} canManage={canManage} lang={lang} />
      </div>

      <div style={{ marginBottom: 24 }}>
        <PublishChannelCard credentials={publishCredentials} canManage={canManage} lang={lang} />
      </div>
    </div>
  );
}
