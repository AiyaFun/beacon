import { api } from '@/lib/api';

export async function actSetPassword(password: string) {
  return await api.post('/api/app/settings/password/set', { password });
}
