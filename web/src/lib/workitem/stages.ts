export const WORK_STAGES = ['topic', 'drafting', 'review', 'ready', 'published', 'retro'] as const;
export type WorkStage = (typeof WORK_STAGES)[number];

export const STAGE_LABEL: Record<WorkStage, { zh: string; en: string }> = {
  topic: { zh: '候选选题', en: 'Topic' },
  drafting: { zh: '起稿', en: 'Drafting' },
  review: { zh: '审校', en: 'Review' },
  ready: { zh: '待发布', en: 'Ready' },
  published: { zh: '已发布', en: 'Published' },
  retro: { zh: '复盘', en: 'Retro' },
};

export function isWorkStage(v: string): v is WorkStage {
  return (WORK_STAGES as readonly string[]).includes(v);
}

export function nextStage(s: WorkStage): WorkStage | null {
  const i = WORK_STAGES.indexOf(s);
  return i >= 0 && i < WORK_STAGES.length - 1 ? WORK_STAGES[i + 1] : null;
}

export function canAdvance(from: WorkStage, to: WorkStage): boolean {
  return nextStage(from) === to;
}

export function advanceRequirement(to: WorkStage): { field: 'topicId' | 'draftId' | 'publishPlanId' | 'publishRecordId' | null; why: string } {
  switch (to) {
    case 'drafting': return { field: null, why: '' };
    case 'review': return { field: 'draftId', why: '进审校前得先有一篇草稿挂在这单上' };
    case 'ready': return { field: 'draftId', why: '验收的是草稿，没有草稿没法验收' };
    case 'published': return { field: 'publishRecordId', why: '要先登记发布记录（或让发布计划跑完）才算已发布' };
    case 'retro': return { field: 'publishRecordId', why: '没发出去的东西没法复盘' };
    default: return { field: null, why: '' };
  }
}

export function stageIndex(s: WorkStage): number {
  return WORK_STAGES.indexOf(s);
}

export type WorkItemView = {
  id: string;
  title: string;
  stage: WorkStage;
  status: string;
  accountId: string;
  accountName?: string;
  ownerMemberId: string | null;
  ownerName?: string;
  agentTemplateId: string | null;
  agentName?: string;
  dueAt: string | null;
  overdue: boolean;
  inputs: string;
  acceptance: string;
  topicId: string | null;
  draftId: string | null;
  draftTitle?: string;
  draftVersions?: number;
  publishPlanId: string | null;
  publishRecordId: string | null;
  runIds: string[];
  runs: { id: string; status: string; goal: string; href: string }[];
  rejectReason: string | null;
  reworkCount: number;
  acceptedAt: string | null;
  createdAt: string;
  updatedAt: string;
  events: { id: string; kind: string; fromStage: string | null; toStage: string | null; note: string; memberId: string | null; memberName?: string; at: string }[];
};
