import { api } from '@/lib/api';

export type PlatformOverrideInput = {
  title?: string;
  content?: string;
  tags?: string[];
  topics?: string[];
  firstComment?: string;
  style?: string;
  coverUrl?: string;
  coverRatio?: string;
  coverFormat?: string;
};

export async function actCreatePublishPlan(input: {
  draftId: string;
  platforms?: string[];
  aigcConfirmed?: boolean;
  targets?: Array<{ platform: string; scheduledAt?: string }>;
  overrides?: Record<string, PlatformOverrideInput>;
}) {
  return await api.post('/api/app/publish/plans/create', input);
}

export async function actAdaptMultiPlatform(input: {
  draftId?: string;
  title?: string;
  content?: string;
  platforms: string[];
  styleHints?: Record<string, string>;
  baseTags?: string[];
}) {
  return await api.post('/api/app/publish/adapt', input);
}

export async function actReadPublishPlan(planId: string) {
  return await api.post('/api/app/publish/plans/read', { planId });
}

export async function actLatestPlanForDraft(draftId: string) {
  return await api.post('/api/app/publish/plans/read', { draftId });
}

export async function actRunApiPublish(
  taskIdOrParams: string | { taskId: string; submitToPublish?: boolean },
  opts?: { submitToPublish?: boolean } | number,
) {
  if (typeof taskIdOrParams === 'string') {
    const submitToPublish = typeof opts === 'object' && opts !== null ? Boolean(opts.submitToPublish) : false;
    return await api.post('/api/app/publish/api-run', { taskId: taskIdOrParams, submitToPublish });
  }
  return await api.post('/api/app/publish/api-run', taskIdOrParams);
}

export async function actMarkPublishTask(
  taskIdOrParams: string | { taskId: string; status: string; url?: string },
  status?: string,
  url?: string,
) {
  if (typeof taskIdOrParams === 'string') {
    return await api.post('/api/app/publish/task-receipt', {
      taskId: taskIdOrParams,
      status: status || 'published',
      ...(url ? { url } : {}),
    });
  }
  return await api.post('/api/app/publish/task-receipt', taskIdOrParams);
}
