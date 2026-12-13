'use client';

import React, { useState, useEffect } from 'react';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { Card, Empty } from '@/components/ui';
import { Overlay, DialogCard } from '@/components/Overlay';
import { OpsShell } from '@/components/OpsShell';
import { fmtDateTime } from '@/lib/format';
import { actSetTenantPlan, actSuspendTenant, actResumeTenant } from '../../app/(ops)/ops/tenants/actions';
import NotFound from '@/components/NotFound';

export default function OpsTenantsView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  const [loading, setLoading] = useState(true);
  const [notFound, setNotFound] = useState(false);
  const [tenants, setTenants] = useState<any[]>([]);
  const [error, setError] = useState('');
  const [suspendTarget, setSuspendTarget] = useState<{ id: string; name: string } | null>(null);
  const [suspendReason, setSuspendReason] = useState('');
  const [submitting, setSubmitting] = useState(false);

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

  const handleResume = async (tenantId: string) => {
    await actResumeTenant(tenantId);
    loadData();
  };

  const confirmSuspend = async () => {
    if (!suspendTarget) return;
    setSubmitting(true);
    try {
      await actSuspendTenant(suspendTarget.id, suspendReason.trim() || '违规操作');
      setSuspendTarget(null);
      setSuspendReason('');
      await loadData();
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <OpsShell
      title={isEn ? 'Tenant Management' : '租户管理'}
      hint={isEn ? 'All tenants across platforms' : '查看工作区租户、改写付费档位与封禁状态'}
      error={error}
    >
      <Card title={isEn ? 'Tenants' : '租户列表'} sub={isEn ? `${tenants.length} workspaces` : `共 ${tenants.length} 个工作区`}>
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
                    <td>
                      <strong>{t.name}</strong>
                    </td>
                    <td>
                      <select
                        value={t.plan}
                        onChange={(e) => handlePlanChange(t.id, e.target.value)}
                        className="select input-sm"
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
                      {t.status === 'active' ? (
                        <button
                          type="button"
                          className="btn btn-sm btn-danger"
                          onClick={() => {
                            setSuspendReason('');
                            setSuspendTarget({ id: t.id, name: t.name });
                          }}
                        >
                          {isEn ? 'Suspend' : '封禁'}
                        </button>
                      ) : (
                        <button type="button" className="btn btn-sm btn-primary" onClick={() => handleResume(t.id)}>
                          {isEn ? 'Resume' : '解封'}
                        </button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      {suspendTarget && (
        <Overlay
          label={isEn ? 'Suspend Workspace' : '封禁工作区'}
          onClose={() => setSuspendTarget(null)}
          closable={!submitting}
        >
          <DialogCard
            size="sm"
            title={isEn ? `Suspend "${suspendTarget.name}"` : `封禁「${suspendTarget.name}」`}
            subtitle={
              isEn
                ? 'Members will lose login access immediately until resumed. All workspace data is preserved.'
                : '封禁后该工作区所有成员立即无法登录，数据完整保留，解封后即刻恢复。'
            }
            onClose={() => setSuspendTarget(null)}
            closeDisabled={submitting}
            closeLabel={isEn ? 'Close' : '关闭'}
            footer={
              <>
                <button type="button" className="btn btn-sm" disabled={submitting} onClick={() => setSuspendTarget(null)}>
                  {isEn ? 'Cancel' : '取消'}
                </button>
                <button
                  type="button"
                  className="btn btn-sm btn-danger"
                  disabled={submitting || !suspendReason.trim()}
                  onClick={confirmSuspend}
                >
                  {submitting ? (isEn ? 'Suspending…' : '封禁中…') : (isEn ? 'Confirm Suspension' : '确认封禁')}
                </button>
              </>
            }
          >
            <div>
              <label className="field-label">{isEn ? 'Suspension Reason' : '封禁原因'}</label>
              <textarea
                className="textarea"
                rows={3}
                value={suspendReason}
                onChange={(e) => setSuspendReason(e.target.value)}
                placeholder={isEn ? 'Reason displayed to workspace members…' : '请输入封禁原因（将原样展示给该工作区成员）…'}
              />
            </div>
          </DialogCard>
        </Overlay>
      )}
    </OpsShell>
  );
}
