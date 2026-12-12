import { api } from '@/lib/api';

export async function actAddProvider(data: {
  label: string;
  vendor: string;
  baseUrl: string;
  apiKey: string;
  model: string;
}) {
  return await api.post('/api/app/settings/keys/providers/add', data);
}

export async function actDeleteProvider(id: string) {
  return await api.post('/api/app/settings/keys/providers/delete', { id });
}

export async function actSetDefaultProvider(id: string) {
  return await api.post('/api/app/settings/keys/providers/set-default', { id });
}

export async function actSetFunctionRouting(routing: Record<string, string>) {
  return await api.post('/api/app/settings/keys/providers/set-routing', { routing });
}

export async function actTestProvider(id: string) {
  return await api.post('/api/app/settings/keys/providers/test', { id });
}

export async function actSavePublishCredential(data: { platform: string; [key: string]: unknown }) {
  return await api.post('/api/app/settings/keys/publish-credential/save', data);
}

export async function actDeletePublishCredential(platform: string) {
  return await api.post('/api/app/settings/keys/publish-credential/delete', { platform });
}

export async function actTestPublishCredential(platform: string) {
  return await api.post('/api/app/settings/keys/publish-credential/test', { platform });
}

export async function actCheckAllProviders() {
  return await api.post('/api/app/settings/keys/check-all', {});
}

export async function actIssueIngestToken(force = false, opts: { agent?: 'desktop'; host?: string } = {}) {
  const res = await api.post('/api/app/settings/ingest/issue', {
    force,
    agent: opts.agent,
    host: opts.host,
  });
  return res || { ok: false };
}

export async function actRevokeIngestToken(id: string) {
  const res = await api.post('/api/app/settings/ingest/revoke', { id });
  return res || { ok: false };
}

export async function actRevokeLegacyIngestToken() {
  const res = await api.post('/api/app/settings/ingest/revoke-legacy', {});
  return res || { ok: false };
}

export async function actDisableIngestToken() {
  const res = await api.post('/api/app/settings/ingest/disable', {});
  return res || { ok: false };
}

export async function actRequestBindPhoneCode(phone: string) {
  const res = await api.post('/api/app/settings/account/request-bind-code', { phone });
  return res || { ok: false };
}

export async function actBindPhone(phone: string, code: string) {
  const res = await api.post('/api/app/settings/account/bind-phone', { phone, code });
  return res || { ok: false };
}

export async function actUnbindPhone() {
  const res = await api.post('/api/app/settings/account/unbind-phone', {});
  return res || { ok: false };
}

export async function actUnbindWechat() {
  const res = await api.post('/api/app/settings/account/unbind-wechat', {});
  return res || { ok: false };
}

export const actSetRouting = actSetFunctionRouting;
export const actSetDefault = actSetDefaultProvider;
