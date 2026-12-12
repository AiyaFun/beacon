import { api } from '@/lib/api';

export async function actCheckUpdate() {
  return await api.post('/api/app/desktop/check-update', {});
}

export async function actStartUpdate() {
  return await api.post('/api/app/desktop/start-update', {});
}
