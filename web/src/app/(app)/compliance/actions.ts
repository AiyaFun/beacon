import { api } from '@/lib/api';

export type CustomWord = {
  id: string;
  word: string;
  category?: string;
  action: 'block' | 'warn' | 'allow' | 'suggest';
  platform?: string;
  suggestion?: string;
  reason?: string;
  enabled: boolean;
};

export type FeedbackItem = {
  id: string;
  word: string;
  tier?: string;
  context?: string;
  reason?: string;
  status: 'pending' | 'accepted' | 'rejected' | string;
  createdAt: string;
};

export type CheckResult = {
  ok: boolean;
  score?: number;
  passed?: boolean;
  riskLevel?: string;
  hits?: any[];
  issues?: Array<{
    word: string;
    level: string;
    reason: string;
    suggest?: string;
  }>;
  error?: string;
};

export type RewriteResult = {
  ok: boolean;
  text?: string;
  rewritten?: string;
  mocked?: boolean;
  check?: CheckResult;
  changes?: string[];
  error?: string;
};

export async function actCheck(
  text: string,
  platform: string,
  draftId?: string
): Promise<CheckResult> {
  return await api.post('/api/app/compliance/check', { text, platform, draftId });
}

export async function actRewriteSafe(text: string, platform: string): Promise<RewriteResult> {
  return await api.post('/api/app/compliance/rewrite', { text, platform });
}

export async function actAddCustomWord(input: {
  word: string;
  category?: string;
  action: 'block' | 'warn' | 'allow' | 'suggest';
  platform?: string;
  suggestion?: string;
  reason?: string;
}) {
  return await api.post('/api/app/compliance/words/add', input);
}

export async function actRemoveCustomWord(id: string) {
  return await api.post('/api/app/compliance/words/remove', { id });
}

export async function actToggleCustomWord(id: string) {
  return await api.post('/api/app/compliance/words/toggle', { id });
}

export async function actSubmitFeedback(input: {
  word: string;
  tier?: string;
  context?: string;
  reason?: string;
  suggestedAction?: string;
  comment?: string;
}) {
  return await api.post('/api/app/compliance/feedback/submit', input);
}

export async function actResolveFeedback(id: string, resolution: string) {
  return await api.post('/api/app/compliance/feedback/resolve', { id, verdict: resolution, resolution });
}
