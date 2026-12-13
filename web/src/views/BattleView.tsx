'use client';

import React, { useState, useEffect } from 'react';
import { useSession } from '@/lib/session';
import { useI18n } from '@/lib/i18n';
import { HubHeader } from '@/components/HubHeader';
import { BattleReport } from '@/components/BattleReport';
import { ShareCard } from '@/components/ShareCard';
import { siteUrl } from '@/lib/brand';
import { api } from '@/lib/api';

export function BattleView() {
  const { session } = useSession();
  const { lang } = useI18n();
  const isEn = lang === 'en';

  const [report, setReport] = useState<any>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    if (session) {
      api
        .get('/api/app/battle/overview')
        .then((res) => {
          if (res?.ok) setReport(res);
        })
        .finally(() => setLoading(false));
    } else {
      setLoading(false);
    }
  }, [session]);

  const accountName = session?.memberName || (isEn ? 'My Account' : '我的账号');

  return (
    <div className="page-shell">
      <HubHeader
        title={isEn ? 'Weekly Battle' : '本周作战'}
        meta={<span className="badge badge-brand">{isEn ? 'Weekly Brief' : '核心战报'}</span>}
        hint={
          isEn
            ? 'Prioritize this week tasks with direct execution entries'
            : '把这周该做什么排成优先级，每条后面就是执行入口'
        }
      />
      {loading ? (
        <div className="card loading-card">
          <span className="loading-spinner" />
          <span>{isEn ? 'Loading battle report…' : '正在加载作战报告…'}</span>
        </div>
      ) : report ? (
        <>
          <BattleReport report={report} personaBlank={false} />
          <ShareCard report={report} accountName={accountName} site={siteUrl()} lang={lang} />
        </>
      ) : (
        <div className="card" style={{ textAlign: 'center', padding: 32 }}>
          <span className="muted small">{isEn ? 'No battle report available.' : '暂无作战报告数据。'}</span>
        </div>
      )}
    </div>
  );
}

export default BattleView;
