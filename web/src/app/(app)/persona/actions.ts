import { api } from '@/lib/api';

export async function actSavePersona(cardJson: string | Record<string, any>) {
  let card: any = cardJson;
  if (typeof cardJson === 'string') {
    try { card = JSON.parse(cardJson); } catch { card = {}; }
  }
  return await api.post('/api/app/persona/save', { card });
}

export async function actAskPersonaQuestions(sentence: string, answers?: any) {
  return await api.post('/api/app/persona/ask-questions', { sentence, answers });
}

export async function actExpandPersona(sentence: any, answers?: any) {
  if (typeof sentence === 'string') {
    return await api.post('/api/app/persona/expand', { sentence, answers });
  }
  return await api.post('/api/app/persona/expand', { answers: sentence });
}

export async function actAnalyzeStyle(): Promise<{ ok: boolean; error?: string; mocked?: boolean }> {
  return await api.post('/api/app/persona/analyze-style', {});
}

export async function actDeleteMemory(id: string) {
  return await api.post('/api/app/persona/memory/delete', { id });
}

export async function actRollbackPersona(versionId: string) {
  return await api.post('/api/app/persona/rollback', { versionId });
}

export async function actUpdateMemory(id: string, content: string, active?: boolean) {
  return await api.post('/api/app/persona/memory/update', { id, content, active });
}

export async function actAddMemory(type: string, content: string): Promise<{ ok: boolean; error?: string }> {
  return await api.post('/api/app/persona/memory/add', { type, content });
}

export async function actOptimizeMemory() {
  return await api.post('/api/app/persona/optimize', {});
}

export async function actColdStartSeed(input: any) {
  return await api.post('/api/app/persona/coldstart-seed', input);
}
