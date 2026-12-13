'use client';

import React, { useState, useEffect } from 'react';
import Link from 'next/link';
import { useSession } from '@/lib/session';
import { useI18n } from '@/lib/i18n';
import { Fold } from '@/components/ui';
import { HubHeader } from '@/components/HubHeader';
import { MakeTabs } from '@/components/MakeTabs';
import { ImageStudio } from '@/app/(app)/images/ImageStudio';
import { COVER_SPEC_OPTIONS } from '@/lib/cover/specs';
import { COVER_STYLES } from '@/lib/cover/styles';
import { COVER_RETENTION_DAYS } from '@/lib/cover/rules';
import { api } from '@/lib/api';
import { useRefreshVersion } from '@/lib/compat/next-navigation';

export function ImagesView() {
  const { session } = useSession();
  const { lang, dict } = useI18n();
  const isEn = lang === 'en';
  const refreshVer = useRefreshVersion();

  const [data, setData] = useState<any>(null);

  useEffect(() => {
    let cancelled = false;
    api
      .get('/api/app/images/overview')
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

  const gallery = (data?.gallery || []).map((g: any) => ({
    id: g.id,
    url: g.url,
    kind: g.kind || 'generated',
    label: g.label || '',
    pinned: Boolean(g.pinned),
    draftId: g.draftId || null,
    scene: g.scene || (g.meta && typeof g.meta.scene === 'string' ? g.meta.scene : ''),
    createdAt: g.createdAt ? String(g.createdAt) : new Date().toISOString(),
  }));

  const library = (data?.library || []).map((a: any) => ({
    id: a.id,
    url: a.url,
    kind: a.kind || 'reference',
    label: a.label || '',
  }));

  const configured = Boolean(data?.configured ?? data?.quota?.configured);
  const source = data?.source ?? data?.quota?.source ?? null;
  const quotaObj = data?.quota || {
    configured,
    remaining: configured ? 20 : 0,
    cap: configured ? 20 : 0,
    source,
  };
  const retentionDays = data?.retentionDays ?? COVER_RETENTION_DAYS;

  return (
    <div className="page-shell">
      <HubHeader
        title={dict.tabs.makeTitle}
        hint={
          isEn
            ? 'Generate covers and illustrations matched to your draft and platform aspect ratios'
            : '按平台尺寸与风格一键生成封面与配图，支持垫图参考与收藏复用'
        }
        tabs={<MakeTabs active="images" inline />}
        action={
          <div className="row" style={{ gap: 8 }}>
            <Link href="/publish" className="btn btn-sm btn-primary">
              {isEn ? 'Convert Local Cover →' : '本地封面比例转换 →'}
            </Link>
            <Link href="/material" className="btn btn-sm">
              {isEn ? 'Asset Library' : '查看素材库'}
            </Link>
          </div>
        }
      />

      <ImageStudio
        styles={COVER_STYLES.map((st) => ({ key: st.key, label: st.name, hint: st.hint }))}
        specs={COVER_SPEC_OPTIONS}
        library={library}
        gallery={gallery}
        quota={quotaObj}
        retentionDays={retentionDays}
        canWrite={true}
      />

      <Fold
        title={isEn ? 'What images are generated here' : '这一页出的图是什么'}
        sub={isEn ? 'Division of 3 image generators — covers with overlaid text are elsewhere' : '三处出图的分工，别在这儿找上字的封面'}
        note={<span className="small muted">{isEn ? 'Reference' : '看一次就够'}</span>}
      >
        <ul className="small muted" style={{ margin: 0, paddingLeft: 20, lineHeight: 1.9 }}>
          <li>
            <b>{isEn ? 'This Page' : '这一页'}</b>：
            {isEn
              ? 'Write your own scene prompt → Generate images. Unlinked to drafts, images belong to workspace assets (deleting drafts won’t delete them).'
              : '自己写画面 → 出图。不绑草稿，图属于工作区素材，删草稿不会带走它们。'}
          </li>
          <li>
            <b>{isEn ? 'Studio · Title & Cover' : '创作工坊 · 标题与封面'}</b>：
            {isEn
              ? 'Generate covers for a specific draft, overlaying titles onto images (rendering text is the least predictable part of image models; that pipeline includes regenerate & preview).'
              : '给某一篇稿子出封面，会把标题写在图上（中文上字是生图模型最不稳的部分，那条链路带着重出与预览）。'}
          </li>
          <li>
            <b>{isEn ? 'Studio · Body Illustrations' : '创作工坊 · 正文配图'}</b>：
            {isEn
              ? 'Automatically breaks down a draft into a coherent set of scene images with consistent style.'
              : '按某一篇的正文自动拆成一组画面，风格保持一致。'}
          </li>
          <li>
            {isEn
              ? 'All 3 places embed AI generation marks (implicit metadata + Jimeng visible watermark), sharing the same daily quota and retention window.'
              : '三处都会写入 AI 生成标识（隐式元数据 + 即梦的显式水印），并共用同一份配额与保留期。'}
          </li>
        </ul>
      </Fold>
    </div>
  );
}

export default ImagesView;
