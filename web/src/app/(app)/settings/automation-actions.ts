import { api } from '@/lib/api';

export async function actSetAutomation(patch: Record<string, boolean>) {
  return await api.post('/api/app/settings/automation/set', { patch });
}

export async function actRunJobNow(job: string) {
  return await api.post('/api/app/settings/automation/run-now', { job, jobId: job });
}

export const actRunAutomationNow = actRunJobNow;
