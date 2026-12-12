import { api } from '@/lib/api';

export async function actGenerate(): Promise<{ created: number } | { ok: false; error: string }> {
  return await api.post('/api/app/topics/generate', {});
}

export async function actReplenishEvergreen(): Promise<
  { created: number; reason?: string } | { ok: false; error: string }
> {
  return await api.post('/api/app/topics/replenish', {});
}

export async function actVoteTopic(topicId: string, value: 'up' | 'down') {
  return await api.post('/api/app/topics/vote', { topicId, value });
}

export async function actAccept(topicId: string) {
  return await api.post('/api/app/topics/accept', { topicId });
}

export async function actReject(topicId: string, reason: string) {
  return await api.post('/api/app/topics/reject', { topicId, reason });
}

export async function actBulkAccept(topicIds: string[]) {
  return await api.post('/api/app/topics/bulk-accept', { topicIds });
}

export async function actBulkReject(topicIds: string[], reason: string) {
  return await api.post('/api/app/topics/bulk-reject', { topicIds, reason });
}

export async function actRescoreTopic(topicId: string) {
  return await api.post('/api/app/topics/rescore', { topicId });
}
