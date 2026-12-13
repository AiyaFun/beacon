import { api } from '@/lib/api';

export async function actOnboardingProfile(input: {
  niche: string;
  platforms: string[];
  sentence?: string;
  profileUrl?: string;
}) {
  return await api.post('/api/app/onboarding/profile', input);
}

export async function actOnboardingSuggest(input: string | { niche: string }) {
  const payload = typeof input === 'string' ? { niche: input } : input;
  return await api.post('/api/app/onboarding/suggest', payload);
}

export async function actOnboardingCompetitors(input: { urls: string[]; competitorIds?: string[] }) {
  return await api.post('/api/app/onboarding/competitors', input);
}

export async function actOnboardingGenerate() {
  return await api.post('/api/app/onboarding/generate', {});
}

export async function actOnboardingCollectSelf(input: { platform: string }) {
  return await api.post('/api/app/onboarding/collect-self', input);
}

export async function actOnboardingReadiness() {
  return await api.post('/api/app/onboarding/readiness', {});
}
