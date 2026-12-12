import { api } from '@/lib/api';

export async function actInstallSkill(skillId: string) {
  return await api.post('/api/app/skills/install', { skillId });
}

export async function actUninstallSkill(skillId: string) {
  return await api.post('/api/app/skills/uninstall', { skillId });
}

export async function actCreateSkill(input: {
  name: string;
  description: string;
  promptTemplate: string;
  outputKind?: string;
  category?: string;
  inputSchema?: unknown;
}) {
  return await api.post('/api/app/skills/create', input);
}

export async function actExportSkill(skillId: string) {
  return await api.post('/api/app/skills/export', { skillId });
}

export async function actImportSkillUrl(url: string) {
  return await api.post('/api/app/skills/import-url', { url });
}

export const actImportSkillFromUrl = actImportSkillUrl;


export async function actFetchRemoteMarket() {
  return await api.post('/api/app/skills/market/fetch', {});
}

export const actFetchMarket = actFetchRemoteMarket;

export async function actInstallFromMarket(slug: string) {
  return await api.post('/api/app/skills/market/install', { slug });
}

export async function actCheckMarketUpdates() {
  return await api.post('/api/app/skills/market/check-updates', {});
}

export const actCheckSkillUpdates = actCheckMarketUpdates;

