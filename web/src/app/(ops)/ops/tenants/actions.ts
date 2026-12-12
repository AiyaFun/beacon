import { api } from '@/lib/api';

export async function actSetTenantPlan(tenantId: string, plan: string, expiresAt: string | null) {
  return await api.post('/api/app/ops/tenant/plan', { tenantId, plan, expiresAt });
}

export async function actSuspendTenant(tenantId: string, reason: string) {
  return await api.post('/api/app/ops/tenant/suspend', { tenantId, reason });
}

export async function actResumeTenant(tenantId: string) {
  return await api.post('/api/app/ops/tenant/resume', { tenantId });
}

export async function actSetPlatformAdmin(memberId: string, enabled: boolean) {
  return await api.post('/api/app/ops/member/platform-admin', { memberId, value: enabled });
}
