import { api } from '@/lib/api';

export async function actCreatePlatformProvider(data: {
  label: string;
  vendor: string;
  baseUrl: string;
  apiKey: string;
  model: string;
  region: string;
}) {
  return await api.post('/api/app/ops/provider/create', data);
}

export async function actDeletePlatformProvider(id: string) {
  return await api.post('/api/app/ops/provider/delete', { id });
}

export async function actTogglePlatformProvider(id: string, enabled: boolean) {
  return await api.post('/api/app/ops/provider/toggle', { id, enabled });
}

export async function actSetPlatformRouting(routing: Record<string, string>) {
  return await api.post('/api/app/ops/provider/routing', { routing });
}

export async function actTestPlatformProvider(id: string) {
  return await api.post('/api/app/ops/provider/test', { id });
}

export async function actSavePlatformAiConfig(cfg: any) {
  return await api.post('/api/app/ops/ai-config/save', cfg);
}
