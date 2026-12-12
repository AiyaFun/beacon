import React, { useState, useEffect } from 'react';
import Link from 'next/link';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { PageHead, Card, Empty } from '@/components/ui';
import { OpsNav } from '../../app/(ops)/OpsNav';
import { actCreatePlatformProvider, actDeletePlatformProvider, actTogglePlatformProvider } from '../../app/(ops)/ops/ai/actions';
import NotFound from '@/components/NotFound';

export default function OpsAiView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  const [loading, setLoading] = useState(true);
  const [notFound, setNotFound] = useState(false);
  const [providers, setProviders] = useState<any[]>([]);
  const [error, setError] = useState('');

  const loadData = async () => {
    try {
      setLoading(true);
      const res = await api.get('/api/app/ops/ai');
      if (res && res.providers) {
        setProviders(res.providers);
      } else if (res?.status === 404 || res?.error === 'not found') {
        setNotFound(true);
      } else {
        setError(res?.error || '加载平台 AI 渠道失败');
      }
    } catch (err: any) {
      if (err?.status === 404 || err?.message === 'not found') {
        setNotFound(true);
      } else {
        setError(err?.message || '加载平台 AI 渠道失败');
      }
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadData();
  }, []);

  if (notFound) {
    return <NotFound />;
  }

  if (loading && providers.length === 0 && !error) {
    return null;
  }

  const handleDelete = async (id: string) => {
    if (confirm('确认删除此平台级渠道？')) {
      await actDeletePlatformProvider(id);
      loadData();
    }
  };

  const handleToggle = async (id: string, enabled: boolean) => {
    await actTogglePlatformProvider(id, !enabled);
    loadData();
  };

  return (
    <div className="ops-shell" style={{ padding: '24px 32px', maxWidth: 1200, margin: '0 auto' }}>
      <header className="ops-header" style={{ marginBottom: 24, display: 'flex', alignItems: 'center', gap: 16 }}>
        <strong style={{ fontSize: 16 }}>{isEn ? 'Beacon · Ops Console' : '烽火台 · 平台运维台'}</strong>
        <span className="badge badge-red">{isEn ? 'Cross-Tenant' : '跨租户 · 平台级'}</span>
        <OpsNav />
        <Link className="btn btn-sm btn-ghost" href="/" style={{ marginLeft: 'auto' }}>
          {isEn ? 'Back to App' : '返回前台'}
        </Link>
      </header>

      {error && <div className="banner error" style={{ marginBottom: 16 }}>{error}</div>}

      <PageHead
        title={isEn ? 'Global AI Providers' : '全域 AI 模型配置'}
        desc={isEn ? 'Platform-level model providers & default routing' : '平台内置的大模型默认渠道池'}
      />

      <Card title={isEn ? 'Platform Providers' : '平台渠道列表'}>
        {providers.length === 0 ? (
          <Empty text={isEn ? 'No platform providers configured.' : '暂无平台级模型渠道'} />
        ) : (
          <div className="table-wrap">
            <table className="table">
              <thead>
                <tr>
                  <th>{isEn ? 'Label' : '渠道名称'}</th>
                  <th>{isEn ? 'Vendor' : '厂商'}</th>
                  <th>{isEn ? 'Model' : '模型标识'}</th>
                  <th>{isEn ? 'Region' : '地域'}</th>
                  <th>{isEn ? 'Status' : '状态'}</th>
                  <th>{isEn ? 'Actions' : '操作'}</th>
                </tr>
              </thead>
              <tbody>
                {providers.map((p: any) => (
                  <tr key={p.id}>
                    <td><strong>{p.label}</strong></td>
                    <td>{p.vendor}</td>
                    <td><code>{p.model}</code></td>
                    <td><span className="badge badge-gray">{p.region || 'cn'}</span></td>
                    <td>
                      <span className={`badge ${p.enabled ? 'badge-green' : 'badge-gray'}`}>
                        {p.enabled ? (isEn ? 'Enabled' : '启用') : (isEn ? 'Disabled' : '禁用')}
                      </span>
                    </td>
                    <td>
                      <button
                        type="button"
                        className="btn btn-sm"
                        style={{ marginRight: 8 }}
                        onClick={() => handleToggle(p.id, p.enabled)}
                      >
                        {p.enabled ? (isEn ? 'Disable' : '停用') : (isEn ? 'Enable' : '启用')}
                      </button>
                      <button
                        type="button"
                        className="btn btn-sm btn-danger"
                        onClick={() => handleDelete(p.id)}
                      >
                        {isEn ? 'Delete' : '删除'}
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>
    </div>
  );
}
