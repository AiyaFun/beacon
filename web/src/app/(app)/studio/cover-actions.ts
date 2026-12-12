import { api } from '@/lib/api';

export type CoverLibraryResult = { ok: boolean; assets?: any[]; error?: string };
export type CoverHistoryResult = { ok: boolean; covers?: any[]; currentCoverId?: string | null; error?: string };
export type StylePresetResult = { ok: boolean; presets?: any[]; error?: string };

export async function actSaveLibraryAsset(
  dataUrl: string,
  kind: string,
  opts?: { label?: string; consented?: boolean }
): Promise<CoverLibraryResult> {
  return await api.post('/api/app/studio/covers/library/save', {
    dataUrl,
    kind,
    ...opts,
  });
}

export async function actDeleteAsset(id: string): Promise<CoverLibraryResult> {
  return await api.post('/api/app/studio/covers/library/delete', { id });
}

export async function actDraftCovers(draftId: string): Promise<CoverHistoryResult> {
  return await api.post('/api/app/studio/covers/draft', { draftId });
}

export async function actSetDraftCover(draftId: string, assetId: string | null): Promise<CoverHistoryResult> {
  return await api.post('/api/app/studio/covers/set', { draftId, assetId });
}

export async function actListStylePresets(): Promise<StylePresetResult> {
  return await api.post('/api/app/studio/covers/style/list', {});
}

export async function actSaveStylePreset(name: string, description: string): Promise<StylePresetResult> {
  return await api.post('/api/app/studio/covers/style/save', { name, description });
}

export async function actDeleteStylePreset(id: string): Promise<StylePresetResult> {
  return await api.post('/api/app/studio/covers/style/delete', { id });
}

export async function actPinAsset(id: string, pinned: boolean) {
  return await api.post('/api/app/images/pin', { id, pinned });
}
