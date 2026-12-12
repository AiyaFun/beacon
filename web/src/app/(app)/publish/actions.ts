import { api } from '@/lib/api';

export async function actCreatePublishPlan(input: {
  draftId: string;
  targets: Array<{ platform: string; scheduledAt?: string }>;
}) {
  return await api.post('/api/app/publish/plans/create', input);
}

export async function actReadPublishPlan(planId: string) {
  return await api.post('/api/app/publish/plans/read', { planId });
}

export async function actLatestPlanForDraft(draftId: string) {
  return await api.post('/api/app/publish/plans/read', { draftId });
}

export async function actRunApiPublish(params: any, taskIndex?: number) {
  if (typeof params === 'string') {
    return await api.post('/api/app/publish/api-run', { planId: params, taskIndex });
  }
  return await api.post('/api/app/publish/api-run', params);
}

export async function actMarkPublishTask(params: any, taskIndex?: number, status?: string, url?: string) {
  if (typeof params === 'string') {
    return await api.post('/api/app/publish/task-receipt', { planId: params, taskIndex, status, url });
  }
  return await api.post('/api/app/publish/task-receipt', params);
}
