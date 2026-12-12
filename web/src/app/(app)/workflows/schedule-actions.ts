import { api } from '@/lib/api';

export type ScheduleInput = {
  templateId: string;
  atHour: number;
  atMinute: number;
  weekdays: number[];
  providerId?: string | null;
};

export async function actCreateSchedule(input: ScheduleInput) {
  return await api.post('/api/app/workflows/schedules/create', input);
}

export async function actSetScheduleModel(id: string, providerId: string | null) {
  return await api.post('/api/app/workflows/schedules/set-model', { id, providerId });
}

export async function actToggleSchedule(id: string, enabled: boolean) {
  return await api.post('/api/app/workflows/schedules/toggle', { id, enabled });
}

export async function actDeleteSchedule(id: string) {
  return await api.post('/api/app/workflows/schedules/delete', { id });
}

export async function actRunScheduleNow(id: string) {
  return await api.post('/api/app/workflows/schedules/run-now', { id });
}

export async function actSkipToday(id: string) {
  return await api.post('/api/app/workflows/schedules/skip-today', { id });
}
