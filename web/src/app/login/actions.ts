import { api } from '@/lib/api';

export async function actRequestCode(phone: string) {
  return await api.post('/api/app/auth/request-code', { phone });
}

export async function actPlatformSendCode(account: string) {
  return await api.post('/api/app/auth/platform-send-code', { account });
}

export async function actPlatformVerifyCode(
  account: string,
  code: string,
  consent: boolean,
  next?: string | null
) {
  return await api.post('/api/app/auth/platform-verify-code', {
    account,
    code,
    consent,
    next: next || undefined,
  });
}

export async function actVerifyCode(
  phone: string,
  code: string,
  inviteToken?: string,
  consent?: boolean,
  referralCode?: string | null,
  next?: string | null
) {
  return await api.post('/api/app/auth/verify-code', {
    phone,
    code,
    inviteToken,
    agreedToTerms: Boolean(consent),
    consent: Boolean(consent),
    referralCode: referralCode || undefined,
    next: next || undefined,
  });
}

export async function actGuestLogin() {
  return await api.post('/api/app/auth/guest', {});
}

export async function actLoginWithPassword(identifier: string, password: string, inviteToken?: string, next?: string | null) {
  return await api.post('/api/app/auth/password', {
    name: identifier,
    identifier,
    password,
    inviteToken,
    next: next || undefined,
  });
}

export const actPasswordLogin = actLoginWithPassword;
