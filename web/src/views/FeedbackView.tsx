import React from 'react';
import { useI18n } from '@/lib/i18n';
import { HubHeader } from '@/components/HubHeader';
import { FeedbackCard } from '../app/(app)/settings/FeedbackCard';

export default function FeedbackView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  return (
    <div style={{ maxWidth: 800, margin: '0 auto', paddingBottom: 40 }}>
      <HubHeader
        title={isEn ? 'Feedback & Support' : '问题反馈与社群支持'}
        hint={
          isEn
            ? 'Scan the Feishu QR code to join our community and communicate directly with the team'
            : '扫描飞书二维码加入官方交流群，与团队直接沟通'
        }
      />
      <FeedbackCard />
    </div>
  );
}
