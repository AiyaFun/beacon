import React, { useState, useEffect } from 'react';
import Link from 'next/link';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { PageHead, Card, Empty } from '@/components/ui';
import { OpsNav } from '../../app/(ops)/OpsNav';
import { actActivateRule, actRollbackRule, actIgnoreIncident } from '../../app/(ops)/ops/parser/actions';
import NotFound from '@/components/NotFound';

export default function OpsParserView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  const [loading, setLoading] = useState(true);
  const [notFound, setNotFound] = useState(false);
  const [rules, setRules] = useState<any[]>([]);
  const [incidents, setIncidents] = useState<any[]>([]);
  const [error, setError] = useState('');

  const loadData = async () => {
    try {
      setLoading(true);
      const res = await api.get('/api/app/ops/parser');
      if (res && res.ok !== false) {
        setRules(res.rules || []);
        setIncidents(res.incidents || []);
      } else if (res?.status === 404 || res?.error === 'not found') {
        setNotFound(true);
      } else {
        setError(res?.error || '加载自愈规则失败');
      }
    } catch (err: any) {
      if (err?.status === 404 || err?.message === 'not found') {
        setNotFound(true);
      } else {
        setError(err?.message || '加载自愈规则失败');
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

  if (loading && rules.length === 0 && incidents.length === 0 && !error) {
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
        title={isEn ? 'Parser Self-Healing' : '解析器自愈'}
        desc={isEn ? 'Dynamic DOM selector updates across supported platforms' : '当目标平台前端 DOM 改版时，AI 提议修复选择器并在人审后全网热更新'}
      />

      <Card title={isEn ? 'Active Parser Rules' : '已生效选择器规则'}>
        {rules.length === 0 ? (
          <Empty text={isEn ? 'No rules registered.' : '暂无自愈规则'} />
        ) : (
          <div className="table-wrap">
            <table className="table">
              <thead>
                <tr>
                  <th>{isEn ? 'Platform' : '平台'}</th>
                  <th>{isEn ? 'Field' : '字段'}</th>
                  <th>{isEn ? 'Version' : '版本'}</th>
                  <th>{isEn ? 'Selector' : '选择器'}</th>
                  <th>{isEn ? 'Action' : '操作'}</th>
                </tr>
              </thead>
              <tbody>
                {rules.map((r: any) => (
                  <tr key={r.id}>
                    <td><strong>{r.platform}</strong></td>
                    <td><code>{r.field}</code></td>
                    <td>v{r.version}</td>
                    <td><code>{r.selectors}</code></td>
                    <td>
                      <button
                        type="button"
                        className="btn btn-sm"
                        onClick={async () => {
                          await actRollbackRule(r.platform, r.field);
                          loadData();
                        }}
                      >
                        {isEn ? 'Rollback' : '回滚'}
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
