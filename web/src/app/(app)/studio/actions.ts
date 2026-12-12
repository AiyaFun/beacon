import { api } from '@/lib/api';

export type DeflavorResult = {
  ok: boolean;
  text?: string;
  originalText?: string;
  diffSummary?: string;
  tokensUsed?: number;
  error?: string;
};

export type TitleMatrixResult = {
  ok: boolean;
  titles?: Array<{ title: string; hook: string; score: number }>;
  error?: string;
};

export async function actRegisterPublish(params: {
  draftId: string;
  publishedUrl?: string;
  platform?: string;
}) {
  return await api.post('/api/app/studio/register-publish', params);
}

export async function actExportDeliverable(params: {
  draftId: string;
  format: string;
}) {
  return await api.post('/api/app/studio/export-deliverable', params);
}

export async function actExportCards(draftId: string) {
  return await api.post('/api/app/studio/export-cards', { draftId });
}

export async function actCoachDiagnose(params: {
  draftId: string;
  content: string;
  platform?: string;
}) {
  return await api.post('/api/app/studio/coach/diagnose', params);
}

export async function actCoachOptimize(params: {
  draftId: string;
  content: string;
  instruction: string;
}) {
  return await api.post('/api/app/studio/coach/optimize', params);
}

export async function actRewrite(params: {
  draftId: string;
  content: string;
  style?: string;
}) {
  return await api.post('/api/app/studio/rewrite', params);
}

export async function actDraft(params: {
  draftId?: string;
  topic?: string;
  angle?: string;
  platform?: string;
}) {
  return await api.post('/api/app/studio/draft', params);
}

export async function actSaveHumanVersion(draftId: string, content: string) {
  return await api.post('/api/app/studio/human-version', { draftId, content });
}

export async function actRunSkill(params: {
  draftId: string;
  skillId: string;
  content: string;
}) {
  return await api.post('/api/app/studio/run-skill', params);
}

export async function actSkillSaveAsSibling(params: {
  parentDraftId: string;
  content: string;
  title: string;
  platform: string;
}) {
  return await api.post('/api/app/studio/save-as-sibling', params);
}

export async function actRestoreDraftVersion(params: {
  draftId: string;
  seq: number;
}) {
  return await api.post('/api/app/studio/restore-version', params);
}

export async function actSkillSaveVersion(params: {
  draftId: string;
  content: string;
  skillName: string;
}) {
  return await api.post('/api/app/studio/skill-version', params);
}

export async function actReviseByAdvice(params: {
  draftId: string;
  advice: string;
}) {
  return await api.post('/api/app/studio/revise-by-advice', params);
}

export async function actCreateDraft(input: {
  title: string;
  platform: string;
  content?: string;
  topicId?: string;
}) {
  return await api.post('/api/app/studio/create-draft', input);
}

export async function actDeflavor(text: string, platform: string): Promise<DeflavorResult> {
  return await api.post('/api/app/studio/deflavor', { text, platform });
}

export async function actTitleMatrix(draftId: string): Promise<TitleMatrixResult> {
  return await api.post('/api/app/studio/title-matrix', { draftId });
}

export async function actAdoptTitle(draftId: string, title: string) {
  return await api.post('/api/app/studio/adopt-title', { draftId, title });
}

export async function actDeleteDraft(draftId: string) {
  return await api.post('/api/app/studio/delete-draft', { draftId });
}

export async function actDeriveToPlatform(params: {
  draftId: string;
  targetPlatform: string;
}) {
  return await api.post('/api/app/studio/derive', params);
}
