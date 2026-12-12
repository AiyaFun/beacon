import { api } from '@/lib/api';

export async function actMarkNotificationsRead(id?: string) {
  return await api.post('/api/app/notifications/read', { id });
}
