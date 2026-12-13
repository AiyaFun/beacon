'use client';

import React, { useState, useEffect } from 'react';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { PublicHeader } from '@/components/PublicHeader';
import { SetupWizard } from '../app/setup/SetupWizard';

export default function SetupView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  const [data, setData] = useState<any>(null);

  useEffect(() => {
    api
      .get('/api/app/setup/status')
      .then((res) => {
        if (res) setData(res);
      })
      .catch(() => {});
  }, []);

  const vendors = data?.vendors || [
    { key: 'deepseek', name: 'DeepSeek', model: 'deepseek-chat' },
    { key: 'qwen', name: '通义千问', model: 'qwen-max' },
    { key: 'kimi', name: 'Kimi (Moonshot)', model: 'moonshot-v1-8k' },
    { key: 'glm', name: '智谱 GLM', model: 'glm-4-plus' },
  ];

  return (
    <div className="public-page">
      <PublicHeader />
      <main className="public-content" style={{ maxWidth: 680 }}>
        <div style={{ textAlign: 'center', marginBottom: 28 }}>
          <span className="badge badge-brand" style={{ marginBottom: 10 }}>
            {isEn ? 'Appliance Edition' : '私有化整机装机'}
          </span>
          <h1 style={{ fontSize: 24, fontWeight: 750, letterSpacing: '-0.02em', margin: '0 0 8px' }}>
            {isEn ? 'Beacon Appliance Setup' : '烽火台 · 首启装机向导'}
          </h1>
          <p className="small muted" style={{ margin: 0 }}>
            {isEn
              ? 'Initialize your workspace, admin credentials, and model key.'
              : '四步完成整机初始化：口令、所有者、大模型 Key 与企业协同。'}
          </p>
        </div>

        <SetupWizard
          vendors={vendors}
          tokenConfigured={Boolean(data?.tokenRequired ?? data?.tokenConfigured)}
          edition={data?.edition || 'appliance'}
        />
      </main>
    </div>
  );
}
