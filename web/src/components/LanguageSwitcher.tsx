'use client';

import React from 'react';
import { useI18n } from '@/lib/i18n';

interface LanguageSwitcherProps {
  compact?: boolean;
  className?: string;
}

export function LanguageSwitcher({ compact = false, className = '' }: LanguageSwitcherProps) {
  const { lang, setLang } = useI18n();

  return (
    <div
      className={`lang-switch${className ? ` ${className}` : ''}`}
      role="group"
      aria-label="Switch Language"
    >
      <button
        type="button"
        className={`lang-switch-btn${lang === 'zh' ? ' active' : ''}`}
        style={compact ? { padding: '0 7px' } : undefined}
        onClick={() => setLang('zh')}
        title="切换为简体中文"
      >
        中文
      </button>
      <button
        type="button"
        className={`lang-switch-btn${lang === 'en' ? ' active' : ''}`}
        style={compact ? { padding: '0 7px' } : undefined}
        onClick={() => setLang('en')}
        title="Switch to English"
      >
        EN
      </button>
    </div>
  );
}
