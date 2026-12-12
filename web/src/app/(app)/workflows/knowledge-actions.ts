import { api } from '@/lib/api';

export async function actBindKnowledge(input: {
  templateId: string;
  sourceType: string;
  sourceId: string;
  label?: string;
  comment?: string;
}) {
  return await api.post('/api/app/workflows/knowledge/bind', input);
}

export async function actSetKnowledgeEnabled(id: string, enabled: boolean) {
  return await api.post('/api/app/workflows/knowledge/set-enabled', { id, enabled });
}

export async function actRemoveKnowledge(id: string) {
  return await api.post('/api/app/workflows/knowledge/remove', { id });
}
