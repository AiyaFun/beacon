import { api } from '@/lib/api';

export async function actCheckToken(token: string) {
  return await api.post('/api/app/setup/check-token', { token });
}

export const actCheckSetupToken = actCheckToken;

export async function actCompleteSetup(input: any) {
  return await api.post('/api/app/setup/complete', input);
}
