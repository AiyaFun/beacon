import React, { useState, useEffect } from 'react';
import Link from 'next/link';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { PageHead, Card, Stat, Empty } from '@/components/ui';
import { fmtDateTime } from '@/lib/format';
import { OpsNav } from '../../app/(ops)/OpsNav';
import NotFound from '@/components/NotFound';

export default function OpsOverviewView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  const [loading, setLoading] = useState(true);
  const [notFound, setNotFound] = useState(false);
  const [data, setData] = useState<any>(null);
  const [error, setError] = useState('');

  const loadData = async () => {
    try {
      setLoading(true);
      const res = await api.get('/api/app/ops/overview');
      if (res && res.ok !== false) {
        setData(res);
      } else if (res?.status === 404 || res?.error === 'not found') {
        setNotFound(true);
      } else {
        setError(res?.error || '加载运维数据失败');
      }
    } catch (err: any) {
      if (err?.status === 404 || err?.message === 'not found') {
        setNotFound(true);
      } else {
        setError(err?.message || '加载运维数据失败');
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

  if (loading && !data && !error) {
    return null;
  }

  const tenants = data?.tenants || [];
  const totalTenants = data?.tenantsTotal ?? data?.totalTenants ?? tenants.length;
  const suspended = data?.suspended || 0;
  const todayCalls = data?.todayCalls || 0;
  const paid = data?.paidTenants ?? data?.paid ?? 0;
  const recentAudit = data?.recentAudit || [];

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
        title={isEn ? 'Platform Overview' : '平台总览'}
        desc={isEn ? 'Cross-tenant perspective · Figures aggregated by Beijing time today' : '跨租户视角 · 数字按北京时间当日统计'}
      />

      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(220px, 1fr))', gap: 16, margin: '20px 0' }}>
        <Stat
          label={isEn ? 'Total Tenants' : '租户总数'}
          value={String(totalTenants)}
          hint={suspended > 0 ? (isEn ? `${suspended} suspended` : `${suspended} 个已封禁`) : (isEn ? 'None suspended' : '无封禁')}
        />
        <Stat
          label={isEn ? 'Paid Tenants' : '付费租户'}
          value={String(paid)}
          hint={isEn ? 'Active paid subscriptions' : '有效付费租户'}
        />
        <Stat
          label={isEn ? 'AI Calls Today' : '今日 AI 调用'}
          value={String(todayCalls)}
          hint={isEn ? 'Model requests' : '次大模型请求'}
        />
      </div>

      <Card title={isEn ? 'Recent Admin Actions' : '最近平台操作'} sub={isEn ? 'Latest audit records' : '操作人 · 动作 · 目标'}>
        {recentAudit.length === 0 ? (
          <Empty text={isEn ? 'No admin actions yet.' : '暂无平台操作记录'} />
        ) : (
          <div className="table-wrap">
            <table className="table">
              <thead>
                <tr>
                  <th>{isEn ? 'Time' : '时间'}</th>
                  <th>{isEn ? 'Actor' : '操作人'}</th>
                  <th>{isEn ? 'Action' : '动作'}</th>
                  <th>{isEn ? 'Target' : '目标'}</th>
                </tr>
              </thead>
              <tbody>
                {recentAudit.map((a: any) => (
                  <tr key={a.id}>
                    <td>{fmtDateTime(a.createdAt)}</td>
                    <td>{a.actorName || a.actorId}</td>
                    <td><span className="badge badge-brand">{a.action}</span></td>
                    <td>{a.targetLabel || a.targetId}</td>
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
