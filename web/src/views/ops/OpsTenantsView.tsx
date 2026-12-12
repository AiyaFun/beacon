import React, { useState, useEffect } from 'react';
import Link from 'next/link';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { PageHead, Card, Empty } from '@/components/ui';
import { fmtDateTime } from '@/lib/format';
import { OpsNav } from '../../app/(ops)/OpsNav';
import { actSetTenantPlan, actSuspendTenant, actResumeTenant } from '../../app/(ops)/ops/tenants/actions';
import NotFound from '@/components/NotFound';

export default function OpsTenantsView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  const [loading, setLoading] = useState(true);
  const [notFound, setNotFound] = useState(false);
  const [tenants, setTenants] = useState<any[]>([]);
  const [error, setError] = useState('');

  const loadData = async () => {
    try {
      setLoading(true);
      const res = await api.get('/api/app/ops/tenants');
      if (res && res.tenants) {
        setTenants(res.tenants);
      } else if (res?.status === 404 || res?.error === 'not found') {
        setNotFound(true);
      } else {
        setError(res?.error || '加载租户列表失败');
      }
    } catch (err: any) {
      if (err?.status === 404 || err?.message === 'not found') {
        setNotFound(true);
      } else {
        setError(err?.message || '加载租户列表失败');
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

  if (loading && tenants.length === 0 && !error) {
    return null;
  }

  const handlePlanChange = async (tenantId: string, plan: string) => {
    await actSetTenantPlan(tenantId, plan, null);
    loadData();
  };

  const handleToggleSuspend = async (tenantId: string, isSuspended: boolean) => {
    if (isSuspended) {
      await actResumeTenant(tenantId);
    } else {
      const reason = prompt('请输入封禁原因：') || '违规操作';
      await actSuspendTenant(tenantId, reason);
    }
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
        title={isEn ? 'Tenant Management' : '租户管理'}
        desc={isEn ? 'All tenants across platforms' : '查看工作区租户、改写付费档位与封禁状态'}
      />

      <Card title={isEn ? 'Tenants' : '租户列表'}>
        {tenants.length === 0 ? (
          <Empty text={isEn ? 'No tenants found.' : '暂无租户'} />
        ) : (
          <div className="table-wrap">
            <table className="table">
              <thead>
                <tr>
                  <th>{isEn ? 'Name' : '租户名称'}</th>
                  <th>{isEn ? 'Plan' : '当前套餐'}</th>
                  <th>{isEn ? 'Status' : '状态'}</th>
                  <th>{isEn ? 'Expires At' : '到期时间'}</th>
                  <th>{isEn ? 'Created At' : '创建时间'}</th>
                  <th>{isEn ? 'Actions' : '操作'}</th>
                </tr>
              </thead>
              <tbody>
                {tenants.map((t: any) => (
                  <tr key={t.id}>
                    <td><strong>{t.name}</strong></td>
                    <td>
                      <select
                        value={t.plan}
                        onChange={(e) => handlePlanChange(t.id, e.target.value)}
                        className="input input-sm"
                      >
                        <option value="free">免费版 (free)</option>
                        <option value="personal">标准版 (personal)</option>
                        <option value="byok">自带 Key (byok)</option>
                        <option value="team">团队版 (team)</option>
                        <option value="enterprise">企业版 (enterprise)</option>
                      </select>
                    </td>
                    <td>
                      <span className={`badge ${t.status === 'active' ? 'badge-green' : 'badge-red'}`}>
                        {t.status === 'active' ? (isEn ? 'Active' : '正常') : (isEn ? 'Suspended' : '封禁')}
                      </span>
                    </td>
                    <td>{t.planExpiresAt ? fmtDateTime(t.planExpiresAt) : (isEn ? 'Permanent' : '长期')}</td>
                    <td>{fmtDateTime(t.createdAt)}</td>
                    <td>
                      <button
                        type="button"
                        className={`btn btn-sm ${t.status === 'active' ? 'btn-danger' : 'btn-primary'}`}
                        onClick={() => handleToggleSuspend(t.id, t.status !== 'active')}
                      >
                        {t.status === 'active' ? (isEn ? 'Suspend' : '封禁') : (isEn ? 'Resume' : '解封')}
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
