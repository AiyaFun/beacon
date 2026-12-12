import { api } from '@/lib/api';

export async function actAddInspiration(input: {
  title: string;
  note?: string;
  url?: string;
  author?: string;
}) {
  return await api.post('/api/app/library/add', input);
}

export async function actMineQuestions(raw: string, scope: 'own' | 'rival' = 'own') {
  return await api.post('/api/app/library/mine-questions', { raw, scope });
}

export async function actUpdateInspirationState(
  id: string,
  state: 'inbox' | 'adopted' | 'archived'
) {
  if (state === 'archived') return await api.post('/api/app/library/archive', { id });
  if (state === 'inbox') return await api.post('/api/app/library/restore', { id });
  return await api.post('/api/app/library/adopt', { id });
}

export async function actArchiveInspiration(id: string) {
  return await api.post('/api/app/library/archive', { id });
}

export async function actRestoreInspiration(id: string) {
  return await api.post('/api/app/library/restore', { id });
}

export async function actDeleteInspiration(id: string) {
  return await api.post('/api/app/library/delete', { id });
}
