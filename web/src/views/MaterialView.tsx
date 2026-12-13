'use client';

import React, { useState, useEffect } from 'react';
import { useSession } from '@/lib/session';
import { useI18n } from '@/lib/i18n';
import { Card, Stat } from '@/components/ui';
import { HubHeader } from '@/components/HubHeader';
import { AssetTabs } from '@/components/AssetTabs';
import { MaterialEditor } from '@/app/(app)/material/MaterialEditor';
import type { MaterialItem, MaterialType } from '@/app/(app)/material/types';
import { parseJson } from '@/lib/json';
import { api } from '@/lib/api';
import { useRefreshVersion } from '@/lib/compat/next-navigation';

export function MaterialView() {
  const { session } = useSession();
  const { lang, dict } = useI18n();
  const isEn = lang === 'en';
  const refreshVer = useRefreshVersion();

  const [data, setData] = useState<any>(null);

  useEffect(() => {
    let cancelled = false;
    api
      .get('/api/app/material/overview')
      .then((res) => {
        if (!cancelled && res && res.ok !== false) {
          setData(res);
        }
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [session?.accountId, refreshVer]);

  const rawList: any[] = data?.materials || data?.items || [];
  const items: MaterialItem[] = rawList.map((m: any) => ({
    id: m.id,
    type: (m.type || 'experience') as MaterialType,
    content: m.content || '',
    tags: Array.isArray(m.tags) ? m.tags : parseJson<string[]>(m.tags, []),
    createdAt: m.createdAt ? String(m.createdAt) : new Date().toISOString(),
  }));

  const byType = (t: string) => items.filter((m) => m.type === t).length;

  return (
    <div className="page-shell">
      <HubHeader
        title={isEn ? 'Memory & Materials' : '记忆与素材'}
        hint={
          isEn
            ? 'Input personal stories, cases, opinions & writing samples · Ground AI in your lived experience'
            : '录入个人经历、案例、观点、口头禅与文风样本——热点人人可抄，经历与语感不可复制'
        }
        tabs={<AssetTabs active="material" inline />}
      />

      <div className="grid-stats">
        <Stat
          label={isEn ? 'Stories' : '经历'}
          value={byType('experience')}
          foot={isEn ? 'Personal anecdotes' : '个人真实故事'}
        />
        <Stat
          label={isEn ? 'Cases' : '案例'}
          value={byType('case')}
          foot={isEn ? 'Project takeaways' : '客户/项目经验'}
        />
        <Stat
          label={isEn ? 'Perspectives' : '观点'}
          value={byType('opinion')}
          foot={isEn ? 'Unique stances' : '独到见解立场'}
        />
        <Stat
          label={isEn ? 'Catchphrases' : '口头禅'}
          value={byType('catchphrase')}
          foot={isEn ? 'Signature style' : '标志性表达'}
        />
        <Stat
          label={isEn ? 'Style Samples' : '文风样本'}
          value={byType('sample')}
          foot={isEn ? 'AI tone benchmark' : 'AI 照着它写'}
        />
      </div>

      <Card
        title={dict.assets.materialTitle}
        sub={
          isEn
            ? 'Differentiated raw material: injected during generation, matched during topic recommendations'
            : '差异化生成原料：生成时可指定注入，推荐选题时自动匹配'
        }
      >
        <MaterialEditor items={items} />
      </Card>
    </div>
  );
}

export default MaterialView;
