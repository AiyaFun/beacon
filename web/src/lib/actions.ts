import { api } from './api';

export async function actSwitchAccount(accountId: string) {
  const res = await api.post('/api/app/accounts/switch', { accountId });
  if (res.ok) {
    window.location.reload();
  }
  return res;
}

export async function actCreateAccount(name: string, platform: string, handle?: string) {
  return await api.post('/api/app/accounts/create', { name, platform, handle });
}

export async function actUpdateAccount(
  accountId: string,
  data: { name?: string; platform?: string; handle?: string }
) {
  return await api.post('/api/app/accounts/update', { accountId, ...data });
}

export async function actArchiveAccount(accountId: string) {
  return await api.post('/api/app/accounts/archive', { accountId });
}

export async function actRestoreAccount(accountId: string) {
  return await api.post('/api/app/accounts/restore', { accountId });
}

export async function actAccountInventory(accountId: string) {
  return await api.post('/api/app/accounts/inventory', { accountId });
}

export async function actMergeAccounts(sourceId: string, targetId: string) {
  return await api.post('/api/app/accounts/merge', { sourceId, targetId });
}

export async function actDeleteAccount(accountId: string, confirmName: string) {
  return await api.post('/api/app/accounts/delete', { accountId, confirmName });
}

export async function actAnalyzeHotFit(params: {
  hotId: string;
  sourceUrl?: string;
  title: string;
  heat?: string;
}) {
  return await api.post('/api/app/hotlists/analyze', params);
}

export async function actAdoptHotAngleAsTopic(params: {
  title: string;
  reason: string;
  angle: string;
  targetPlatform: string;
  hotTitle: string;
  hotFitToken: string;
}) {
  return await api.post('/api/app/hotlists/adopt', params);
}

export async function actIngestHot() {
  return await api.post('/api/app/hotlists/ingest', {});
}

export async function actCrawlCompetitors() {
  return await api.post('/api/app/competitors/crawl', {});
}

export async function actGenerateRecommendations() {
  return await api.post('/api/app/topics/generate', {});
}

export async function actAddTask(title: string) {
  return await api.post('/api/app/home/tasks/add', { title });
}

export async function actToggleTask(id: string, done: boolean) {
  return await api.post('/api/app/home/tasks/toggle', { id, done });
}

function clearLocalAuthArtifacts() {
  if (typeof window === 'undefined') return;
  try {
    localStorage.removeItem('beacon_platform_token');
    localStorage.removeItem('beacon_push_registered_token');
  } catch {}
}

export async function actLogout() {
  try {
    const { unregisterPushDevice } = await import('@/lib/push');
    await unregisterPushDevice();
  } catch {}
  clearLocalAuthArtifacts();
  await api.post('/api/app/auth/logout', {});
  window.location.href = '/login';
}

export async function actDemoExit(nextPath: string = '/login') {
  clearLocalAuthArtifacts();
  await api.post('/api/app/auth/logout', {});
  window.location.href = nextPath;
}
