import { api } from '@/lib/api';

export type PersonaInput = {
  id?: string;
  name: string;
  role: string;
  bias: string;
  systemPrompt?: string;
  enabled?: boolean;
};

export async function actConvene(seed?: string) {
  return await api.post('/api/app/advisor/convene', { seed });
}

export async function actConveneDraft(draftId: string, seed?: string) {
  return await api.post('/api/app/advisor/convene-draft', { draftId, seed });
}

export async function actVerdict(opinionId: string, adopted: boolean) {
  return await api.post('/api/app/advisor/verdict', { opinionId, adopted });
}

export async function actUpsertAdvisorPersona(input: PersonaInput) {
  return await api.post('/api/app/advisor/persona/upsert', input);
}

export async function actToggleAdvisorPersona(id: string, enabled: boolean) {
  return await api.post('/api/app/advisor/persona/toggle', { id, enabled });
}

export async function actDeleteAdvisorPersona(id: string) {
  return await api.post('/api/app/advisor/persona/delete', { id });
}
