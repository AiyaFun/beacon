import { api } from '@/lib/api';

export type PresetResult = { ok: boolean; error?: string; turn?: any; id?: string };

export async function actSavePreset(input: {
  id?: string;
  title: string;
  goal: string;
  agentTemplateId?: string | null;
  authMode: string;
  preauthorizedTools: string[];
  providerId?: string | null;
}): Promise<PresetResult> {
  return await api.post('/api/app/workflows/presets/upsert', input);
}

export async function actTogglePreset(id: string, enabled: boolean): Promise<PresetResult> {
  return await api.post('/api/app/workflows/presets/toggle', { id, enabled });
}

export async function actDeletePreset(id: string): Promise<PresetResult> {
  return await api.post('/api/app/workflows/presets/delete', { id });
}

export async function actDispatchPreset(id: string, goalOverride?: string): Promise<PresetResult> {
  return await api.post('/api/app/workflows/presets/dispatch', { id, goalOverride });
}
