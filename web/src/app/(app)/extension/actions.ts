import { api } from '@/lib/api';

export async function actToggleAgentTool(name: string, enabled: boolean) {
  return await api.post('/api/app/extension/tools/toggle', { name, enabled });
}

export async function actCancelBrowserTask(taskId: string) {
  return await api.post('/api/app/extension/tasks/cancel', { taskId });
}

export async function actSetBrowserReadEnabled(enabled: boolean) {
  return await api.post('/api/app/extension/browser-read', { enabled });
}

export async function actSetBrowserRead(enabled: boolean) {
  return await api.post('/api/app/extension/browser-read', { enabled });
}
