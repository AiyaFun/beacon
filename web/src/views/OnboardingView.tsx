import React, { useState, useEffect } from 'react';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { HubHeader } from '@/components/HubHeader';
import { OnboardingWizard } from '../app/(app)/onboarding/OnboardingWizard';

export default function OnboardingView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  const [loading, setLoading] = useState(true);
  const [initial, setInitial] = useState({
    niche: '',
    platforms: [] as string[],
    identity: '',
    handle: '',
  });

  useEffect(() => {
    api.get('/api/app/onboarding/overview').then((res) => {
      if (res) {
        setInitial({
          niche: res.niche || '',
          platforms: res.platforms || [],
          identity: res.identity || '',
          handle: res.handle || '',
        });
      }
    }).catch(() => {}).finally(() => setLoading(false));
  }, []);

  return (
    <div style={{ maxWidth: 840, margin: '0 auto', paddingBottom: 40 }}>
      <HubHeader
        title={isEn ? 'Ten-minute start' : '十分钟开场'}
        hint={
          isEn
            ? 'Niche → platforms → one profile link → a few peers → first brief.'
            : '赛道 → 主战平台 → 一个主页链接 → 几个同行 → 当场出第一份推荐，八个来源逐个点亮'
        }
        meta={
          <span className="badge badge-brand" style={{ fontSize: 11, padding: '3px 10px' }}>
            {isEn ? '3-Step Quickstart' : '3步快速建站'}
          </span>
        }
      />
      <div style={{ marginTop: 8 }}>
        <OnboardingWizard initial={initial} lang={lang} />
      </div>
    </div>
  );
}
