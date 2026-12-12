'use client';

import React from 'react';
import { usePathname } from 'next/navigation';
import { actDemoExit } from '@/app/(app)/actions';
import { useI18n } from '@/lib/i18n';

export function DemoBanner() {
  const { lang } = useI18n();
  const isEn = lang === 'en';
  const pathname = usePathname() || '/';

  const handleExit = async (e: React.FormEvent) => {
    e.preventDefault();
    await actDemoExit(pathname);
    window.location.href = `/login?next=${encodeURIComponent(pathname)}`;
  };

  return (
    <div className="demo-banner">
      <span>
        🎭 <b>{isEn ? 'Demo Mode' : '演示模式'}</b>
        {isEn
          ? ': The following data is for demonstration only. Writes, AI generation, and billing are disabled. Sign up to use real data.'
          : '：以下数据均为示例，写入 / AI 生成 / 购买等操作已禁用。注册后即可用你自己的真实数据。'}
      </span>
      <form onSubmit={handleExit}>
        <button type="submit" className="demo-banner-btn">
          {isEn ? 'Sign up / Log in to open my workspace →' : '注册 / 登录，开启我的工作台 →'}
        </button>
      </form>
    </div>
  );
}
