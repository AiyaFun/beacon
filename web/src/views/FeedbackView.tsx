'use client';

import React from 'react';
import { useI18n } from '@/lib/i18n';
import { HubHeader } from '@/components/HubHeader';
import { SupportTabs } from '@/components/MergedGroupTabs';
import { FeedbackCard } from '../app/(app)/settings/FeedbackCard';

export default function FeedbackView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  return (
    <div className="page-shell">
      <HubHeader
        title={isEn ? 'Help & Feedback' : '帮助与反馈'}
        hint={
          isEn
            ? 'Scan the Feishu QR code to join our community and communicate directly with the team'
            : '扫描飞书二维码加入官方交流群，与团队直接沟通'
        }
        tabs={<SupportTabs active="feedback" inline />}
      />
      <FeedbackCard />
    </div>
  );
}
