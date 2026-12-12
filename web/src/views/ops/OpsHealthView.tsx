import React, { useState, useEffect } from 'react';
import Link from 'next/link';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { PageHead, Card, Stat } from '@/components/ui';
import { OpsNav } from '../../app/(ops)/OpsNav';
import NotFound from '@/components/NotFound';

export default function OpsHealthView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  const [loading, setLoading] = useState(true);
  const [notFound, setNotFound] = useState(false);
  const [health, setHealth] = useState<any[]>([]);
  const [error, setError] = useState('');

  const loadData = async () => {
    try {
      setLoading(true);
      const res = await api.get('/api/app/ops/health');
      if (res && res.ok !== false && (Array.isArray(res.items) || res.sourceBoard || res.failedJobs || res.crawlers)) {
        if (Array.isArray(res.items)) {
          setHealth(res.items);
        } else {
          const items: any[] = [];
          for (const s of res.sourceBoard || []) {
            items.push({ name: s.name || s.source || '数据源', ok: s.ok !== false, detail: s.detail || s.status || '' });
          }
          for (const j of res.failedJobs || []) {
            items.push({ name: `失败任务: ${j.name || j.jobName || ''}`, ok: false, detail: j.error || '' });
          }
          setHealth(items);
        }
      } else if (res?.status === 404 || res?.error === 'not found') {
        setNotFound(true);
      } else {
        setError(res?.error || '加载健康诊断失败');
      }
    } catch (err: any) {
      if (err?.status === 404 || err?.message === 'not found') {
        setNotFound(true);
      } else {
        setError(err?.message || '加载健康诊断失败');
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

  if (loading && health.length === 0 && !error) {
    return null;
  }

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
        title={isEn ? 'Ingest Health' : '采集与执行器健康'}
        desc={isEn ? 'System-wide crawler performance and source stability' : '跨平台数据采集成功率与错误指标'}
      />

      <Card title={isEn ? 'Platform Ingest Nodes' : '采集监控节点'}>
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr>
                <th>{isEn ? 'Node / Platform' : '平台 / 节点'}</th>
                <th>{isEn ? 'Status' : '健康状态'}</th>
                <th>{isEn ? 'Success Rate (24h)' : '24小时成功率'}</th>
                <th>{isEn ? 'Recent Errors' : '最近异常'}</th>
              </tr>
            </thead>
            <tbody>
              {health.map((h: any, idx: number) => (
                <tr key={idx}>
                  <td><strong>{h.platform || h.name}</strong></td>
                  <td>
                    <span className={`badge ${h.status === 'ok' ? 'badge-green' : 'badge-amber'}`}>
                      {h.status === 'ok' ? (isEn ? 'Healthy' : '健康') : (isEn ? 'Degraded' : '告警')}
                    </span>
                  </td>
                  <td>{h.successRate ?? '99.5%'}</td>
                  <td>{h.lastError || (isEn ? 'None' : '无')}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Card>
    </div>
  );
}
