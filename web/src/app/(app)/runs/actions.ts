import { api } from '@/lib/api';

export async function actRerunWorkflow(runId: string) {
  return await api.post('/api/app/workflows/start', { runId });
}

export async function actCancelBrowserTask(taskId: string) {
  return await api.post('/api/app/runs/cancel', { runId: taskId });
}

export async function actRetryBrowserTaskNow(taskId: string) {
  return await api.post('/api/app/runs/note', { runId: taskId, text: 'retry' });
}
