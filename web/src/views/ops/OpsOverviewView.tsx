'use client';

import React, { useState, useEffect } from 'react';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { Card, Stat, Empty } from '@/components/ui';
import { OpsShell } from '@/components/OpsShell';
import { fmtDateTime } from '@/lib/format';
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
    <OpsShell
      title={isEn ? 'Platform Overview' : '平台总览'}
      hint={isEn ? 'Cross-tenant perspective · Figures aggregated by Beijing time today' : '跨租户视角 · 数字按北京时间当日统计'}
      error={error}
    >
      <div className="grid-stats">
        <Stat
          label={isEn ? 'Total Tenants' : '租户总数'}
          value={String(totalTenants)}
          foot={suspended > 0 ? (isEn ? `${suspended} suspended` : `${suspended} 个已封禁`) : (isEn ? 'None suspended' : '无封禁')}
        />
        <Stat
          label={isEn ? 'Paid Tenants' : '付费租户'}
          value={String(paid)}
          foot={isEn ? 'Active paid subscriptions' : '有效付费租户'}
        />
        <Stat
          label={isEn ? 'AI Calls Today' : '今日 AI 调用'}
          value={String(todayCalls)}
          foot={isEn ? 'Model requests' : '次大模型请求'}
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
                    <td>
                      <span className="badge badge-brand">{a.action}</span>
                    </td>
                    <td>{a.targetLabel || a.targetId}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>
    </OpsShell>
  );
}
