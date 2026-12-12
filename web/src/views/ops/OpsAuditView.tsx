import React, { useState, useEffect } from 'react';
import Link from 'next/link';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { PageHead, Card, Empty } from '@/components/ui';
import { fmtDateTime } from '@/lib/format';
import { OpsNav } from '../../app/(ops)/OpsNav';
import NotFound from '@/components/NotFound';

export default function OpsAuditView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  const [loading, setLoading] = useState(true);
  const [notFound, setNotFound] = useState(false);
  const [logs, setLogs] = useState<any[]>([]);
  const [error, setError] = useState('');

  const loadData = async () => {
    try {
      setLoading(true);
      const res = await api.get('/api/app/ops/audit');
      if (res && res.logs) {
        setLogs(res.logs);
      } else if (res?.status === 404 || res?.error === 'not found') {
        setNotFound(true);
      } else {
        setError(res?.error || '加载审计日志失败');
      }
    } catch (err: any) {
      if (err?.status === 404 || err?.message === 'not found') {
        setNotFound(true);
      } else {
        setError(err?.message || '加载审计日志失败');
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

  if (loading && logs.length === 0 && !error) {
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
        title={isEn ? 'Audit Logs' : '平台审计日志'}
        desc={isEn ? 'Immutable trail of administrative actions' : '所有运维人员操作全程记录留痕'}
      />

      <Card title={isEn ? 'Log Entries' : '日志明细'}>
        {logs.length === 0 ? (
          <Empty text={isEn ? 'No logs yet.' : '暂无日志'} />
        ) : (
          <div className="table-wrap">
            <table className="table">
              <thead>
                <tr>
                  <th>{isEn ? 'Time' : '时间'}</th>
                  <th>{isEn ? 'Actor' : '操作人'}</th>
                  <th>{isEn ? 'Action' : '动作'}</th>
                  <th>{isEn ? 'Target' : '目标'}</th>
                  <th>{isEn ? 'Details' : '详情'}</th>
                </tr>
              </thead>
              <tbody>
                {logs.map((l: any) => (
                  <tr key={l.id}>
                    <td>{fmtDateTime(l.createdAt)}</td>
                    <td>{l.actorName || l.actorId}</td>
                    <td><span className="badge badge-brand">{l.action}</span></td>
                    <td>{l.targetLabel || l.targetId}</td>
                    <td><code>{typeof l.detail === 'object' ? JSON.stringify(l.detail) : l.detail}</code></td>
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
