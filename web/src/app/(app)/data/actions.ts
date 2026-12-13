import { api } from '@/lib/api';

export async function actBackfill(params: {
  accountId: string;
  since?: string;
  source?: string;
}) {
  return await api.post('/api/app/data/backfill', params);
}

export async function actUpdateMetrics(params: {
  workId: string;
  views?: number;
  likes?: number;
  comments?: number;
  shares?: number;
}) {
  return await api.post('/api/app/data/update-metrics', params);
}

export async function actAttachPublishUrl(params: {
  workId: string;
  publishUrl: string;
}) {
  return await api.post('/api/app/data/attach-url', params);
}

export async function actImportOwnPosts(csvText: string) {
  return await api.post('/api/app/data/import', { csvText });
}

export async function actExportData(format: string) {
  return await api.post('/api/app/data/export', { format });
}

export async function actGenerateReview(publishId: string) {
  return await api.post('/api/app/data/generate-review', { publishId });
}
