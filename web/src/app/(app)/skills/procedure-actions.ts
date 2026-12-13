import { api } from '@/lib/api';

export async function actRunProcedure(input: string | { id?: string; steps?: string[]; input?: string }) {
  const payload = typeof input === 'string' ? { id: input } : input;
  return await api.post('/api/app/skills/procedures/run', payload);
}

export async function actDeleteProcedure(id: string) {
  return await api.post('/api/app/skills/procedures/delete', { id });
}

export async function actDistillProcedure(input: { runId: string; name: string; description?: string }) {
  return await api.post('/api/app/skills/procedures/distill', input);
}
