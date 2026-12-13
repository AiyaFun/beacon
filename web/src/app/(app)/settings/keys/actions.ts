import { api } from '@/lib/api';

export type CheckRow = {
  name: string;
  state: 'ok' | 'warn' | 'fail' | 'idle';
  detail: string;
  fix?: string;
};

export type CheckReport = {
  ranAt: string;
  rows: CheckRow[];
};

export async function actCheckAllConnections(): Promise<{ ok: boolean; report?: CheckReport; error?: string }> {
  try {
    const res = await api.post('/api/app/settings/keys/check-all', {});
    if (res && res.ok !== false) {
      return { ok: true, report: res.report || res };
    }
    return { ok: false, error: res?.error || '检测失败' };
  } catch (e: any) {
    return { ok: false, error: String(e?.message || '检测失败').slice(0, 200) };
  }
}
