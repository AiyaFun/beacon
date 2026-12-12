import { api } from '@/lib/api';

export async function actStartChatgptLogin() {
  return await api.post('/api/app/settings/chatgpt/start-login', {});
}

export async function actPollChatgptLogin(state: string) {
  return await api.post('/api/app/settings/chatgpt/poll-login', { state });
}

export async function actImportChatgptCli(data: any) {
  return await api.post('/api/app/settings/chatgpt/import-cli', data);
}

export async function actSetChatgptModel(model: string) {
  return await api.post('/api/app/settings/chatgpt/set-model', { model });
}

export async function actDisconnectChatgpt() {
  return await api.post('/api/app/settings/chatgpt/disconnect', {});
}
