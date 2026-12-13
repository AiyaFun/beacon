import { api } from '@/lib/api';

type R = { ok: boolean; error?: string };

export async function actCreateWorkItem(input: {
  title: string;
  accountId: string;
  agentTemplateId?: string | null;
  dueAt?: string | null;
  inputs?: string;
  acceptance?: string;
  draftId?: string | null;
}): Promise<R & { id?: string }> {
  return await api.post('/api/app/runs/note', input);
}

export async function actAdvanceWorkItem(id: string, to: string): Promise<R> {
  return await api.post('/api/app/runs/decide', { runId: id, approve: true, to });
}

export async function actAcceptWorkItem(id: string, note = ''): Promise<R> {
  return await api.post('/api/app/runs/decide', { runId: id, approve: true, note });
}

export async function actRejectWorkItem(id: string, reason: string): Promise<R> {
  return await api.post('/api/app/runs/decide', { runId: id, approve: false, reason });
}

export async function actCancelWorkItem(id: string): Promise<R> {
  return await api.post('/api/app/runs/cancel', { runId: id });
}

export async function actLinkWorkItem(
  id: string,
  kindOrPatch:
    | 'draft'
    | 'publish_record'
    | { draftId?: string | null; publishRecordId?: string | null; agentTemplateId?: string | null },
  targetId?: string
): Promise<R> {
  const patch =
    typeof kindOrPatch === 'string'
      ? kindOrPatch === 'draft'
        ? { draftId: targetId ?? null }
        : { publishRecordId: targetId ?? null }
      : kindOrPatch;
  return await api.post('/api/app/runs/note', { runId: id, ...patch });
}

export async function actSyncWorkItem(id: string): Promise<R> {
  return await api.post('/api/app/runs/note', { runId: id, sync: true });
}

export async function actDispatchWorkItem(id: string): Promise<R & { runId?: string }> {
  return await api.post('/api/app/runs/note', { runId: id, dispatch: true });
}
