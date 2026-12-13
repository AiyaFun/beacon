import { api } from '@/lib/api';

export type InventoryRow = { label: string; count: number; hint?: string };

export type DeletionPreview = {
  scope: 'tenant' | 'member';
  inventory: InventoryRow[];
  otherMembers: { id: string; name: string; role: string }[];
  blocked: string | null;
  plan: string;
  paidUntil: string | null;
};

export async function actRequestBindCode(phone: string) {
  return await api.post('/api/app/settings/account/request-bind-code', { phone });
}

export async function actBindPhone(phone: string, code: string) {
  return await api.post('/api/app/settings/account/bind-phone', { phone, code });
}

export async function actUnbindPhone() {
  return await api.post('/api/app/settings/account/unbind-phone', {});
}

export async function actUnbindWechat() {
  return await api.post('/api/app/settings/account/unbind-wechat', {});
}

export async function actOaBindCode() {
  return await api.post('/api/app/settings/account/oa-bind-code', {});
}

export async function actDeletionPreview(): Promise<DeletionPreview> {
  const res = await api.post('/api/app/settings/account/deletion-preview', {});
  return res as unknown as DeletionPreview;
}

export async function actDeleteAccount(confirmation: string) {
  return await api.post('/api/app/settings/account/delete', { confirmation });
}

export const actPreviewDeletion = actDeletionPreview;
export const actIssueOaBindCode = actOaBindCode;
