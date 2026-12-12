import { api } from '@/lib/api';

export type GalleryItem = {
  id: string;
  url: string;
  kind: string;
  label: string | null;
  pinned: boolean;
  draftId: string | null;
  scene: string;
  createdAt: string;
};

export type FreeImageResult = {
  ok: boolean;
  images?: { id?: string; url: string; scene: string; aigcEmbedded: boolean }[];
  error?: string;
};

export async function actRunFreeImages(input: {
  scenes: string[];
  styleKey?: string;
  specKey?: string;
  extra?: string;
  referenceAssetIds?: string[];
}): Promise<FreeImageResult> {
  return await api.post('/api/app/images/generate', input);
}

export async function actListGenerated(): Promise<GalleryItem[]> {
  const res = await api.get('/api/app/images/overview');
  return res.ok && res.gallery ? res.gallery : [];
}

export async function actDeleteGenerated(id: string) {
  return await api.post('/api/app/images/delete', { id });
}

export async function actPinGenerated(id: string, pinned: boolean) {
  return await api.post('/api/app/images/pin', { id, pinned });
}
