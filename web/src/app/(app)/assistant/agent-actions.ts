import { api } from '@/lib/api';
import type { DispatchAuthValue } from '@/components/DispatchAuth';

export type AgentResult = { ok: boolean; turn?: any; error?: string };

export async function actStartAgent(goal: string, auth?: DispatchAuthValue, modelId?: string): Promise<AgentResult> {
  const mode = auth?.authMode === 'preauthorized' || auth?.authMode === 'confirm_each' ? auth.authMode : 'unattended';
  const res = await api.post('/api/app/assistant/start', {
    goal,
    authMode: mode,
    preauthorizedTools: mode === 'preauthorized' ? (auth?.preauthorizedTools ?? []) : [],
    modelId,
  });
  return res?.ok ? { ok: true, turn: res } : { ok: false, error: res?.error || '启动失败' };
}

export async function actAppendNote(runId: string, text: string): Promise<AgentResult> {
  const res = await api.post('/api/app/runs/note', { runId, text });
  return res?.ok ? { ok: true, turn: res } : { ok: false, error: res?.error || '发送失败' };
}

export async function actDecideAgentStep(runId: string, approve: boolean): Promise<AgentResult> {
  const res = await api.post('/api/app/runs/decide', { runId, approve });
  return res?.ok ? { ok: true, turn: res } : { ok: false, error: res?.error || '操作失败' };
}

export async function actCancelAgent(runId: string): Promise<AgentResult> {
  const res = await api.post('/api/app/runs/cancel', { runId });
  return res?.ok ? { ok: true, turn: res } : { ok: false, error: res?.error || '取消失败' };
}

export async function actGetAgentRun(runId: string): Promise<AgentResult> {
  const res = await api.get(`/api/app/assistant/overview?run=${encodeURIComponent(runId)}`);
  if (!res || res.ok === false) return { ok: false, error: res?.error || '获取失败' };
  return { ok: true, turn: res.detail || res.run || res };
}

export async function actRetryBrowserTaskNow(taskId: string): Promise<{ ok: boolean; error?: string }> {
  const res = await api.post('/api/app/runs/note', { runId: taskId, text: 'retry' });
  return res?.ok ? { ok: true } : { ok: false, error: res?.error || '重试失败' };
}
