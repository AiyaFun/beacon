import { api } from '@/lib/api';

export async function actProposeSelectors(incidentId: string) {
  return await api.post('/api/app/ops/parser/propose-diagnose', { incidentId });
}

export async function actActivateRule(ruleId: string) {
  return await api.post('/api/app/ops/rule/activate', { ruleId });
}

export async function actRollbackRule(platform: string, field: string) {
  return await api.post('/api/app/ops/rule/rollback', { platform, field });
}

export async function actIgnoreIncident(incidentId: string) {
  return await api.post('/api/app/ops/incident/ignore', { incidentId });
}
