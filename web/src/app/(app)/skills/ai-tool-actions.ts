import { api } from '@/lib/api';

export async function actSetAiToolStatus(id: string, status: string) {
  return await api.post('/api/app/skills/ai-tools/status', { id, status });
}

export const actUpdateAiToolStatus = actSetAiToolStatus;

export async function actDeleteAiTool(id: string) {
  return await api.post('/api/app/skills/ai-tools/delete', { id });
}
