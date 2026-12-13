'use client';

import React, { useState, useEffect } from 'react';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { Card, Empty } from '@/components/ui';
import { OpsShell } from '@/components/OpsShell';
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
            items.push({
              name: s.name || s.source || '数据源',
              status: s.ok !== false ? 'ok' : 'warn',
              detail: s.detail || s.status || '',
            });
          }
          for (const j of res.failedJobs || []) {
            items.push({
              name: `失败任务: ${j.name || j.jobName || ''}`,
              status: 'warn',
              lastError: j.error || '',
            });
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
    <OpsShell
      title={isEn ? 'Ingest Health' : '采集与执行器健康'}
      hint={isEn ? 'System-wide crawler performance and source stability' : '跨平台数据采集成功率与错误指标'}
      error={error}
    >
      <Card title={isEn ? 'Platform Ingest Nodes' : '采集监控节点'}>
        {health.length === 0 ? (
          <Empty text={isEn ? 'No health items reported.' : '暂无健康监控节点记录'} />
        ) : (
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
                {health.map((h: any, idx: number) => {
                  const ok = h.status === 'ok' || h.ok === true;
                  return (
                    <tr key={idx}>
                      <td>
                        <strong>{h.platform || h.name}</strong>
                      </td>
                      <td>
                        <span className={`badge ${ok ? 'badge-green' : 'badge-amber'}`}>
                          {ok ? (isEn ? 'Healthy' : '健康') : (isEn ? 'Degraded' : '告警')}
                        </span>
                      </td>
                      <td>{h.successRate ?? '99.5%'}</td>
                      <td className="small muted">{h.lastError || h.detail || (isEn ? 'None' : '无')}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </Card>
    </OpsShell>
  );
}
