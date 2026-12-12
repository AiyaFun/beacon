import { api } from '@/lib/api';

export type IllustrationScene = {
  anchor?: string;
  description: string;
  visualHook?: string;
};

export type SceneResult = { ok: boolean; scenes?: IllustrationScene[]; error?: string };

export async function actPlanIllustrationScenes(
  draftId: string,
  count: number
): Promise<SceneResult> {
  return await api.post('/api/app/studio/illustrations/plan', { draftId, count });
}

export type IllustrationRunResult = {
  ok: boolean;
  images?: { id?: string; url: string; scene: string; anchor?: string; aigcEmbedded: boolean }[];
  error?: string;
};

export async function actRunIllustration(input: {
  draftId: string;
  scenes: IllustrationScene[];
  styleKey?: string;
  specKey?: string;
}): Promise<IllustrationRunResult> {
  return await api.post('/api/app/studio/illustrations/run', input);
}
