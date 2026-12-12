import { api } from '@/lib/api';

export async function actSaveBotIntegration(data: any) {
  return await api.post('/api/app/settings/bots/save', data);
}

export async function actToggleBotIntegration(id: string, enabled: boolean) {
  return await api.post('/api/app/settings/bots/toggle', { id, enabled });
}

export async function actDeleteBotIntegration(id: string) {
  return await api.post('/api/app/settings/bots/delete', { id });
}

export async function actSetBotAgent(id: string, agentTemplateId: string | null) {
  return await api.post('/api/app/settings/bots/set-agent', { id, templateId: agentTemplateId });
}

export async function actRevealBotSecrets(id: string) {
  return await api.post('/api/app/settings/bots/reveal', { id });
}

export async function actDiagnoseBot(id: string) {
  return await api.post('/api/app/settings/bots/diagnose', { id });
}

export async function actTestBotSend(id: string, chatId?: string, text?: string) {
  return await api.post('/api/app/settings/bots/test', { id, chatId, text });
}

export async function actSyncBotChats(id: string) {
  return await api.post('/api/app/settings/bots/sync-chats', { id });
}

export async function actIlinkQr(existingId?: string) {
  return await api.post('/api/app/settings/bots/ilink/qr', { existingId });
}

export async function actIlinkStatus(qrcode: string, existingId?: string) {
  return await api.post('/api/app/settings/bots/ilink/status', { qrcode, existingId });
}

export const actWechatIlinkQr = actIlinkQr;
export const actWechatIlinkStatus = actIlinkStatus;

export const actSaveBot = actSaveBotIntegration;
export const actToggleBot = actToggleBotIntegration;
export const actDeleteBot = actDeleteBotIntegration;
export const actTestBot = actTestBotSend;
