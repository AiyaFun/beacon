import { api } from '@/lib/api';

export async function actRunProcedure(input: { steps: string[]; input?: string }) {
  return await api.post('/api/app/skills/procedures/run', input);
}

export async function actDeleteProcedure(id: string) {
  return await api.post('/api/app/skills/procedures/delete', { id });
}

export async function actDistillProcedure(input: { runId: string; name: string; description?: string }) {
  return await api.post('/api/app/skills/procedures/distill', input);
}
