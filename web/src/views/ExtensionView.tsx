import React, { useState, useEffect } from 'react';
import Link from 'next/link';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { Card, Stat } from '@/components/ui';
import { Icon } from '@/components/icons';
import { HubHeader } from '@/components/HubHeader';
import { DesktopExecutorCard } from '@/components/DesktopExecutorCard';
import { ExtAutoConfig } from '../app/(app)/extension/ExtAutoConfig';
import { BROWSER_CARDS, CHROME_STORE_URL } from '@/lib/downloads';

export default function ExtensionView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  const [loading, setLoading] = useState(true);
  const [tokens, setTokens] = useState<any[]>([]);

  useEffect(() => {
    api.get('/api/app/settings/keys').then((res) => {
      if (res && res.ingestTokens) {
        setTokens(res.ingestTokens);
      }
    }).catch(() => {}).finally(() => setLoading(false));
  }, []);

  return (
    <div style={{ maxWidth: 1000, margin: '0 auto', paddingBottom: 40 }}>
      <HubHeader
        title={isEn ? 'Browser Extension & Collector' : '采集助手与浏览器插件'}
        hint={
          isEn
            ? 'Install the Beacon browser extension to capture inspiration, competitor posts, and public data.'
            : '安装烽火台采集助手插件，一键剪藏高热作品、监控同行爆款与公开数据。'
        }
      />

      <div style={{ marginBottom: 24 }}>
        <DesktopExecutorCard isEn={isEn} />
      </div>

      <div style={{ marginBottom: 24 }}>
        <Card
          title={isEn ? 'Offline Package & Direct Install' : '📦 离线安装包与一键下载'}
          sub={isEn ? 'Direct zip download · No VPN or web store required · Works across all Chromium browsers' : '离线 zip 安装包 · 无需翻墙访问应用商店 · 支持所有 Chromium 内核浏览器'}
        >
          <div className="card" style={{ padding: '16px 20px', background: 'var(--surface-2)', marginBottom: 16 }}>
            <div className="row wrap" style={{ justifyContent: 'space-between', alignItems: 'center', gap: 16 }}>
              <div>
                <div className="row" style={{ gap: 8, alignItems: 'center' }}>
                  <strong style={{ fontSize: 16 }}>{isEn ? 'Beacon Ingest Assistant v1.2.21 (Zip)' : '烽火台采集助手 v1.2.21 (离线包)'}</strong>
                  <span className="badge badge-green">{isEn ? 'Latest Build' : '最新直载'}</span>
                </div>
                <div className="small muted" style={{ marginTop: 4 }}>
                  {isEn ? 'Format: .zip (1.1 MB) · For Chrome, Edge, 360, Brave, etc.' : '文件：beacon-collector-latest.zip (1.1 MB) · 适用于 Chrome / Edge / 360 / Brave 等'}
                </div>
              </div>
              <a
                href="/downloads/beacon-collector-latest.zip"
                download="beacon-collector-latest.zip"
                className="btn btn-primary"
                style={{ padding: '8px 18px', fontWeight: 600 }}
              >
                <Icon.download size={15} /> {isEn ? 'Download Offline Zip (1.1 MB)' : '下载采集助手离线包 (1.1 MB)'}
              </a>
            </div>
          </div>

          <div style={{ background: 'var(--surface)', padding: '14px 18px', borderRadius: 8, border: '1px solid var(--border)' }}>
            <strong className="small" style={{ display: 'block', marginBottom: 10, color: 'var(--brand)' }}>
              {isEn ? '🛠 Quick 4-Step Installation Guide:' : '🛠 4 步极速安装指南：'}
            </strong>
            <ol className="small" style={{ margin: 0, paddingLeft: 20, lineHeight: 1.8, color: 'var(--text-secondary)' }}>
              <li>
                {isEn ? 'Download and extract ' : '点击上方按钮下载 '}
                <code>beacon-collector-latest.zip</code>
                {isEn ? ' to any local folder (e.g., Desktop or Documents).' : '，解压到一个固定文件夹（如桌面或文稿）。'}
              </li>
              <li>
                {isEn ? 'Open extension manager in your browser: ' : '在浏览器地址栏输入扩展管理地址：'}
                <code>chrome://extensions/</code>
                {isEn ? ' (or Edge: ' : '（Edge 用户输入 '}
                <code>edge://extensions/</code>
                {isEn ? ').' : '）。'}
              </li>
              <li>
                {isEn ? 'Toggle on "Developer mode" in the top-right corner.' : '打开扩展页面右上角的「开发者模式 (Developer mode)」开关。'}
              </li>
              <li>
                {isEn ? 'Click "Load unpacked" on the top left, and select the unzipped folder.' : '点击页面左上角的「加载已解压的扩展程序」，选择刚刚解压出来的文件夹即可安装成功！'}
              </li>
            </ol>
          </div>

          <div className="small muted" style={{ marginTop: 12, padding: '10px 14px', background: 'var(--surface-2)', borderRadius: 6 }}>
            {isEn
              ? '💡 Note: If you do not have the extension installed or uninstall it, Beacon now supports seamless direct server-side scraping for public competitor data and page text. You can still collect data without the extension!'
              : '💡 提示：如果您未安装或卸载了插件，烽火台现已支持「服务端直接抓取与采集」。无需强制安装插件，在页面点击采集或由 AI 助手抓取时，系统会自动直接在服务端完成数据获取！'}
          </div>
        </Card>
      </div>

      <div style={{ marginBottom: 24 }}>
        <Card
          title={isEn ? 'Supported Browsers' : '支持的浏览器'}
          sub={isEn ? 'Chrome, Edge, Brave, 360, and Chromium-based browsers' : '推荐直接在 Chrome 应用商店安装，或下载离线包加载'}
        >
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(280px, 1fr))', gap: 16 }}>
            {BROWSER_CARDS.map((b) => (
              <div key={b.id} className="card" style={{ padding: 16, background: 'var(--surface-2)' }}>
                <div className="row" style={{ gap: 10, alignItems: 'center', marginBottom: 8 }}>
                  <span style={{ fontSize: 24 }}>{b.emoji}</span>
                  <div>
                    <strong>{b.name}</strong>
                    <div className="small muted">{b.engine} 内核</div>
                  </div>
                </div>
                <p className="small muted" style={{ minHeight: 40, marginBottom: 12 }}>{b.note}</p>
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
      </div>

      {tokens.length > 0 && (
        <div style={{ marginBottom: 24 }}>
          <ExtAutoConfig token={tokens[0].token || tokens[0].prefix} />
        </div>
      )}
    </div>
  );
}
