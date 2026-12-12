import { api } from '@/lib/api';

export async function actIssueApiToken(name: string) {
  return await api.post('/api/app/settings/api-tokens', { name });
}

export async function actRevokeApiToken(id: string) {
  return await api.post('/api/app/settings/api-tokens/revoke', { id });
}

export async function actIssueIngestToken(name: string) {
  return await api.post('/api/app/settings/ingest/issue', { name });
}

export async function actRevokeIngestToken(id: string) {
  return await api.post('/api/app/settings/ingest/revoke', { id });
}

export async function actRevokeLegacyIngestTokens() {
  return await api.post('/api/app/settings/ingest/revoke-legacy', {});
}

export async function actDisableIngestTokens() {
  return await api.post('/api/app/settings/ingest/disable', {});
}
