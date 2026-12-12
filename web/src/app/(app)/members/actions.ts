import { api } from '@/lib/api';

export async function actCreateInvite(data: { phone?: string; role: string }) {
  return await api.post('/api/app/members/invites', data);
}

export async function actRevokeInvite(id: string) {
  return await api.post('/api/app/members/invites/revoke', { id });
}

export async function actChangeRole(memberId: string, role: string) {
  return await api.post('/api/app/members/role', { memberId, role });
}

export async function actSetMemberStatus(memberId: string, status: string) {
  return await api.post('/api/app/members/status', { memberId, status });
}

export async function actRemoveMember(memberId: string) {
  return await api.post('/api/app/members/remove', { memberId });
}

export async function actIssueLoginLink(memberId: string) {
  return await api.post('/api/app/members/login-link', { memberId });
}
