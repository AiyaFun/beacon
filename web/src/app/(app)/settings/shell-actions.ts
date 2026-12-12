import { api } from '@/lib/api';

export async function actSaveShellPolicy(data: any) {
  return await api.post('/api/app/settings/shell/save', data);
}

export async function actDetectCdp() {
  return await api.post('/api/app/settings/shell/detect-cdp', {});
}

export async function actToggleLocalBrowser(enabled: boolean) {
  return await api.post('/api/app/settings/shell/toggle-browser', { on: enabled });
}

export const actSaveLocalShell = actSaveShellPolicy;
export const actToggleBrowserExtension = actToggleLocalBrowser;
