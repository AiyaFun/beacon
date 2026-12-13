'use client';

import { useEffect, useState, useTransition } from 'react';
import Link from 'next/link';
import { Overlay, DialogCard } from '@/components/Overlay';
import { actLatestPlanForDraft } from '../publish/actions';
import { PlanCreator, PlanTasks, CHANNEL_INTRO, type PlanView } from '../publish/PlanTasks';
import { useI18n } from '@/lib/i18n';

// 创作工坊里的「写完就发」抽屉。
export function PublishPlanPanel({ draftId }: { draftId: string }) {
  const { lang } = useI18n();
  const [pending, start] = useTransition();
  const [open, setOpen] = useState(false);
  const [plan, setPlan] = useState<PlanView | null>(null);

  useEffect(() => {
    if (!open) return;
    start(async () => {
      const r = await actLatestPlanForDraft(draftId);
      if (r.ok && r.plan) setPlan(r.plan as PlanView);
    });
  }, [open, draftId]);

  if (!open) {
    return (
      <button className="btn btn-sm btn-primary" onClick={() => setOpen(true)}>
        {lang === 'en' ? 'Publish Plan' : '一键发布'}
      </button>
    );
  }

  const title = lang === 'en' ? 'Publish Plan' : '一键发布';

  return (
    <Overlay label={title} onClose={() => setOpen(false)} closable={!pending}>
      <DialogCard
        size="lg"
        title={title}
        subtitle={CHANNEL_INTRO}
        onClose={() => setOpen(false)}
        closeDisabled={pending}
        closeLabel={lang === 'en' ? 'Close' : '关闭'}
        headerActions={
          <Link href="/publish" className="btn btn-sm btn-ghost">
            {lang === 'en' ? 'Publishing Hub →' : '发布中心 →'}
          </Link>
        }
        footer={
          <button type="button" className="btn btn-sm" disabled={pending} onClick={() => setOpen(false)}>
            {lang === 'en' ? 'Close' : '关闭'}
          </button>
        }
      >
        {!plan && <PlanCreator draftId={draftId} onCreated={setPlan} />}
        {plan && <PlanTasks plan={plan} onChanged={setPlan} />}
      </DialogCard>
    </Overlay>
  );
}
