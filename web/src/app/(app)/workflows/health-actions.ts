import { api } from '@/lib/api';

export async function actExportSupportBundle() {
  return await api.post('/api/app/workflows/health/export-support', {});
}
