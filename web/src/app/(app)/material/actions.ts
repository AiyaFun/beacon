import { api } from '@/lib/api';
import type { MaterialType } from './types';

export async function actCreateMaterial(
  type: MaterialType,
  content: string,
  tags: string[]
) {
  return await api.post('/api/app/material/create', { type, content, tags });
}

export async function actUpdateMaterial(
  id: string,
  content: string,
  tags: string[]
) {
  return await api.post('/api/app/material/update', { id, content, tags });
}

export async function actDeleteMaterial(id: string) {
  return await api.post('/api/app/material/delete', { id });
}
