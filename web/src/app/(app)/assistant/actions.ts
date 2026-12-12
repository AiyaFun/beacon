import { api } from '@/lib/api';

export async function actAskAssistant(question: string) {
  return await api.post('/api/app/assistant/start', { goal: question });
}
