'use client';

import React, { useState, useEffect } from 'react';
import Link from 'next/link';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { useRefreshVersion } from '@/lib/compat/next-navigation';
import { Card } from '@/components/ui';
import { Icon } from '@/components/icons';
import { HubHeader } from '@/components/HubHeader';
import { ClientTabs } from '@/components/MergedGroupTabs';
import { DesktopExecutorCard } from '@/components/DesktopExecutorCard';
import { ExtAutoConfig } from '../app/(app)/extension/ExtAutoConfig';
import { IngestTokenCard, type TokenRow } from '../app/(app)/settings/IngestTokenCard';
import { BrowserReadSwitch } from '../app/(app)/extension/BrowserReadSwitch';
import { BROWSER_CARDS, CHROME_STORE_URL } from '@/lib/downloads';

export default function ExtensionView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';
  const refreshVer = useRefreshVersion();

  const [activeTokens, setActiveTokens] = useState<TokenRow[]>([]);
  const [revokedTokens, setRevokedTokens] = useState<TokenRow[]>([]);
  const [legacyToken, setLegacyToken] = useState<string | null>(null);
  const [canManage, setCanManage] = useState(true);
  const [browserReadOn, setBrowserReadOn] = useState(false);
  const [allowlist, setAllowlist] = useState<string[]>([]);

  useEffect(() => {
    let cancelled = false;
    Promise.all([
      api.get('/api/app/settings/keys').catch(() => null),
      api.get('/api/app/skills/abilities').catch(() => null),
    ]).then(([keysRes, abRes]: any[]) => {
      if (cancelled) return;
      if (keysRes?.ingest) {
        setActiveTokens(Array.isArray(keysRes.ingest.active) ? keysRes.ingest.active : []);
        setRevokedTokens(Array.isArray(keysRes.ingest.revoked) ? keysRes.ingest.revoked : []);
        setLegacyToken(keysRes.ingest.legacyToken || null);
      } else if (Array.isArray(keysRes?.ingestTokens)) {
        setActiveTokens(keysRes.ingestTokens);
      }
      if (keysRes?.canManage !== undefined) setCanManage(Boolean(keysRes.canManage));
      if (abRes?.browserReadEnabled !== undefined) setBrowserReadOn(Boolean(abRes.browserReadEnabled));
      if (Array.isArray(abRes?.allowlist)) setAllowlist(abRes.allowlist);
    });
    return () => {
      cancelled = true;
    };
  }, [refreshVer]);

  const currentHost = typeof window !== 'undefined' ? window.location.origin : 'https://beacon.iyunci.cn';

  return (
    <div className="page-shell">
      <HubHeader
        title={isEn ? 'Apps & Extension' : '插件与客户端'}
        hint={
          isEn
            ? 'Install the Beacon browser extension to capture inspiration, competitor posts, and public data.'
            : '安装烽火台采集助手插件，一键剪藏高热作品、监控同行爆款与公开数据'
        }
        tabs={<ClientTabs active="extension" inline />}
        action={
          <Link href="/help" className="btn btn-sm">
            <Icon.help size={13} /> {isEn ? 'Help Guide' : '使用帮助'}
          </Link>
        }
      />

      <DesktopExecutorCard isEn={isEn} />

      <Card
        title={isEn ? 'Offline Package & Direct Install' : '离线安装包与一键下载'}
        sub={
          isEn
            ? 'Direct zip download · No web store required · Works across all Chromium browsers'
            : '离线 zip 安装包 · 无需访问应用商店 · 支持所有 Chromium 内核浏览器'
        }
      >
        <div className="install-hero">
          <div>
            <div className="row" style={{ gap: 8, alignItems: 'center' }}>
              <strong style={{ fontSize: 16 }}>
                {isEn ? 'Beacon Ingest Assistant v1.2.21 (Zip)' : '烽火台采集助手 v1.2.21（离线包）'}
              </strong>
              <span className="badge badge-green">{isEn ? 'Latest Build' : '最新直载'}</span>
            </div>
            <div className="small muted" style={{ marginTop: 4 }}>
              {isEn
                ? 'Format: .zip (1.1 MB) · For Chrome, Edge, 360, Brave, etc.'
                : '文件：beacon-collector-latest.zip (1.1 MB) · 适用于 Chrome / Edge / 360 / Brave 等'}
            </div>
          </div>
          <a
            href="/downloads/beacon-collector-latest.zip"
            download="beacon-collector-latest.zip"
            className="btn btn-primary"
          >
            <Icon.download size={15} /> {isEn ? 'Download Offline Zip (1.1 MB)' : '下载采集助手离线包 (1.1 MB)'}
          </a>
        </div>

        <div className="section-label">{isEn ? 'Quick 4-Step Installation Guide' : '4 步极速安装指南'}</div>
        <div className="install-steps">
          <div className="install-step-card">
            <span className="install-step-num">1</span>
            <div className="small" style={{ lineHeight: 1.6 }}>
              {isEn ? 'Download and extract ' : '点击上方按钮下载 '}
              <code>beacon-collector-latest.zip</code>
              {isEn ? ' to a local folder.' : '，解压到固定文件夹。'}
            </div>
          </div>
          <div className="install-step-card">
            <span className="install-step-num">2</span>
            <div className="small" style={{ lineHeight: 1.6 }}>
              {isEn ? 'Open ' : '地址栏输入 '}
              <code>chrome://extensions/</code>
              {isEn ? ' or ' : ' 或 '}
              <code>edge://extensions/</code>
            </div>
          </div>
          <div className="install-step-card">
            <span className="install-step-num">3</span>
            <div className="small" style={{ lineHeight: 1.6 }}>
              {isEn ? 'Toggle on "Developer mode" in the top-right corner.' : '打开扩展页右上角「开发者模式」开关。'}
            </div>
          </div>
          <div className="install-step-card">
            <span className="install-step-num">4</span>
            <div className="small" style={{ lineHeight: 1.6 }}>
              {isEn
                ? 'Click "Load unpacked" and select the extracted folder.'
                : '点击左上角「加载已解压的扩展程序」，选择解压目录即可。'}
            </div>
          </div>
        </div>

        <div
          className="small muted"
          style={{
            marginTop: 14,
            padding: '10px 14px',
            background: 'var(--surface-2)',
            borderRadius: 8,
            lineHeight: 1.6,
          }}
        >
          {isEn
            ? 'Note: If you do not install the extension, Beacon also supports direct server-side collection for public competitor data and page text.'
            : '提示：如果暂未安装插件，烽火台已支持「服务端直接抓取与采集」，点击采集或由 AI 助手抓取时会自动在服务端完成数据获取。'}
        </div>
      </Card>

      <Card
        title={isEn ? 'Supported Browsers' : '支持的浏览器'}
        sub={
          isEn
            ? 'Chrome, Edge, Brave, 360, and Chromium-based browsers'
            : '推荐直接在 Chrome 应用商店安装，或下载离线包加载'
        }
      >
        <div className="grid grid-3" style={{ gap: 14 }}>
          {BROWSER_CARDS.map((b) => (
            <div key={b.key || b.name} className="card" style={{ padding: 16, background: 'var(--surface-2)', boxShadow: 'none' }}>
              <div className="row" style={{ gap: 10, alignItems: 'center', marginBottom: 8 }}>
                <span style={{ fontSize: 22 }}>{b.emoji}</span>
                <div>
                  <strong style={{ fontSize: 14 }}>{b.name}</strong>
                  <div className="small muted">{b.engine} 内核</div>
                </div>
              </div>
              <p className="small muted" style={{ minHeight: 38, marginBottom: 12, lineHeight: 1.55 }}>
                {b.note}
              </p>
              {b.install === 'store' ? (
                <a href={CHROME_STORE_URL} target="_blank" rel="noreferrer" className="btn btn-sm btn-primary">
                  <Icon.arrow size={13} /> {isEn ? 'Add to Chrome' : 'Chrome 商店一键安装'}
                </a>
              ) : (
                <span className="badge badge-gray">{isEn ? 'Manual Load' : '开发者模式加载'}</span>
              )}
            </div>
          ))}
        </div>
      </Card>

      <Card
        title={isEn ? 'Extension Ingest Tokens' : '插件采集令牌'}
        sub={
          isEn
            ? 'Issue a dedicated token per device to authorize data reporting into this workspace'
            : '为每台设备签发独立采集令牌，授权浏览器插件将公开数据回传至当前工作区'
        }
      >
        <IngestTokenCard active={activeTokens} revoked={revokedTokens} legacyToken={legacyToken} />
        <ExtAutoConfig host={currentHost} />
      </Card>

      <BrowserReadSwitch enabled={browserReadOn} allowlist={allowlist} readOnly={!canManage} />
    </div>
  );
}
