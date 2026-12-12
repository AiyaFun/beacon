import { api } from '@/lib/api';

export async function actProbeCapability(id: string) {
  return await api.post('/api/app/skills/capability/probe', { id });
}
