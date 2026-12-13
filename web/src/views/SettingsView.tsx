'use client';

import React, { useState, useEffect } from 'react';
import Link from 'next/link';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { useRefreshVersion } from '@/lib/compat/next-navigation';
import { Card, Stat } from '@/components/ui';
import { Icon } from '@/components/icons';
import { HubHeader } from '@/components/HubHeader';
import { SettingsTabs } from '@/components/SettingsTabs';
import { platformName } from '@/lib/constants';
import { AUTOMATION_ITEMS } from '@/lib/jobs/automation';
import { AutomationCard } from '../app/(app)/settings/AutomationCard';
import { LocalShellCard } from '../app/(app)/settings/LocalShellCard';

export default function SettingsView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';
  const refreshVersion = useRefreshVersion();

  const [data, setData] = useState<any>(null);
  const [error, setError] = useState('');

  useEffect(() => {
    let cancelled = false;
    api
      .get('/api/app/settings')
      .then((res) => {
        if (!cancelled && res && res.ok !== false) {
          setData(res);
          setError('');
        }
      })
      .catch((err: any) => {
        if (!cancelled) setError(err?.message || '加载设置失败');
      });
    return () => {
      cancelled = true;
    };
  }, [refreshVersion]);

  const automationConfig = data?.automation?.config || data?.automationConfig || {};
  const lastRuns = data?.automation?.lastRuns || data?.lastRuns || {};
  const competitorBoard: any[] = Array.isArray(data?.competitorBoard) ? data.competitorBoard : [];
  const hotSources: any[] = Array.isArray(data?.hotSources) ? data.hotSources : [];
  const rsshub = data?.rsshub || null;
  const embed = data?.embed || null;
  const shell = data?.shell || null;

  const totalJobs = Number(data?.stats?.totalJobs ?? AUTOMATION_ITEMS.length);
  const enabledJobs =
    data?.stats?.enabledJobs ??
    AUTOMATION_ITEMS.filter((i) => automationConfig[i.key] !== false).length;
  const failedRecently =
    data?.stats?.failedRecently ??
    Object.values(lastRuns).filter((r: any) => r?.status === 'failed').length;
  const hotSourceCount = Number(data?.stats?.hotSourceCount ?? hotSources.length);

  const parsedShellAllow = (() => {
    if (!shell?.shellAllow) return [];
    if (Array.isArray(shell.shellAllow)) return shell.shellAllow;
    try {
      const arr = JSON.parse(shell.shellAllow);
      return Array.isArray(arr) ? arr : [];
    } catch {
      return [];
    }
  })();

  return (
    <div className="page-shell">
      <HubHeader
        title={isEn ? 'Settings' : '系统设置'}
        hint={
          isEn
            ? 'Background jobs, data source health & semantic vector status · Configure keys in API & Keys'
            : '管理后台自动化任务、多平台数据源健康度与语义向量实况 · 所有密钥在「接入与密钥」管理'
        }
        tabs={<SettingsTabs active="settings" inline />}
        action={
          <Link href="/settings/keys" className="btn btn-sm btn-primary">
            <Icon.cpu size={13} /> {isEn ? 'API & Keys' : '接入与密钥'}
          </Link>
        }
      />

      {error && <div className="banner error">{error}</div>}

      <div className="grid-stats">
        <Stat
          label={isEn ? 'Model Providers' : '模型渠道'}
          value={String(data?.stats?.providers ?? 0)}
          foot={isEn ? 'Manage in API & Keys' : '去「接入与密钥」管理'}
          href="/settings/keys"
        />
        <Stat
          label={isEn ? 'Active Jobs' : '启用中的任务'}
          value={String(enabledJobs)}
          foot={isEn ? `${totalJobs} total tasks` : `共 ${totalJobs} 项`}
        />
        <Stat
          label={isEn ? 'Recent Failures' : '最近失败任务'}
          value={String(failedRecently)}
          foot={isEn ? 'See task details below' : '看下方任务卡详情'}
        />
        <Stat
          label={isEn ? 'Hotlist Sources' : '热榜数据源'}
          value={String(hotSourceCount)}
          foot={isEn ? 'Includes fallback routes' : '含冗余降级链路'}
        />
      </div>

      <Card
        title={isEn ? 'Automated Background Tasks' : '自动化后台任务'}
        sub={isEn ? 'Scheduled jobs for daily recommendations, sync & weekly review' : '每日推荐 / 数据同步 / 自动复盘等定时任务的开关 · 可关可调可见'}
      >
        <AutomationCard config={automationConfig} lastRuns={lastRuns} />
      </Card>

      {shell?.editionLocalShell && (
        <LocalShellCard
          enabled={Boolean(shell.shellEnabled)}
          allow={parsedShellAllow}
          root={shell.shellRoot ?? null}
          mode={shell.shellExecMode || 'whitelist'}
          timeoutSec={Number(shell.shellTimeoutSec ?? 20)}
          cdpUrl={shell.browserCdpUrl ?? null}
          canBrowser={Boolean(shell.editionLocalBrowser)}
        />
      )}

      {competitorBoard.length > 0 && (
        <Card
          title={isEn ? 'Competitor Data Sources' : '竞对数据源'}
          sub={isEn ? 'Data retrieval readiness across platforms · Server / Extension / None' : '每个平台当前取数通道状态 · 服务端直采 / 需采集插件 / 暂无通道'}
        >
          <div className="stack" style={{ gap: 8 }}>
            {competitorBoard.map((c: any) => {
              const label =
                c.status === 'server'
                  ? { text: isEn ? 'Server Scraped' : '服务端可取', cls: 'badge-green', foot: isEn ? 'Automatic server collection' : '服务端自动抓取' }
                  : c.status === 'plugin'
                    ? { text: isEn ? 'Extension Needed' : '可由采集助手获取', cls: 'badge-amber', foot: isEn ? 'Collected via browser extension or desktop client' : '安装浏览器插件或桌面客户端后可采' }
                    : { text: isEn ? 'No Data Source' : '暂无数据源', cls: 'badge-gray', foot: isEn ? 'Manual JSON import or unsupported' : '暂无自动采集通道（公众号支持本地导入）' };
              return (
                <div key={c.platform} className="row-between wrap" style={{ gap: 8, padding: '6px 0', borderBottom: '1px solid var(--border)' }}>
                  <span className="row" style={{ gap: 8, alignItems: 'center' }}>
                    <span className={`dot ${c.status === 'server' ? 'dot-green' : c.status === 'plugin' ? 'dot-amber' : 'dot-gray'}`} />
                    <span className="small" style={{ fontWeight: 550 }}>{platformName(c.platform, lang) || c.name}</span>
                    <span className={`badge ${label.cls}`}>{label.text}</span>
                  </span>
                  <span className="small muted">{label.foot}</span>
                </div>
              );
            })}
          </div>

          {rsshub && (
            <div className="row-between wrap" style={{ gap: 8, marginTop: 12, paddingTop: 12, borderTop: '1px dashed var(--border)' }}>
              <span className="row" style={{ gap: 8, alignItems: 'center' }}>
                <span className={`dot ${rsshub.ok ? 'dot-green' : rsshub.configured ? 'dot-red' : 'dot-gray'}`} />
                <span className="small">{isEn ? 'Self-hosted RSSHub (Backup Channel)' : '自建 RSSHub（备用通道）'}</span>
                <span className={`badge ${rsshub.ok ? 'badge-green' : rsshub.configured ? 'badge-red' : 'badge-gray'}`}>
                  {rsshub.ok ? (isEn ? 'Running' : '在跑') : rsshub.configured ? (isEn ? 'Unreachable' : '连不上') : (isEn ? 'Not Configured' : '未配置')}
                </span>
              </span>
              <span className="small muted">{rsshub.detail}</span>
            </div>
          )}
        </Card>
      )}

      {(hotSources.length > 0 || embed) && (
        <Card
          title={isEn ? 'Hotlist Data Sources & Semantic Vectors' : '热榜数据源与语义向量'}
          sub={isEn ? 'Open-source self-hosted primary, commercial API fallback, redundant channels' : '开源自建为主，商业接口兜底，双源冗余'}
        >
          {hotSources.length > 0 && (
            <div className="stack" style={{ gap: 8 }}>
              {hotSources.map((h: any) => (
                <div key={h.name} className="row-between wrap" style={{ gap: 8, padding: '6px 0', borderBottom: '1px solid var(--border)' }}>
                  <span className="row" style={{ gap: 8, alignItems: 'center' }}>
                    <span className={`dot ${h.ok ? 'dot-green' : 'dot-amber'}`} />
                    <span className="small" style={{ fontWeight: 550 }}>{h.name}</span>
                    {h.kind && <span className="badge badge-gray">{h.kind}</span>}
                  </span>
                  <span className="small muted">{h.detail || (h.ok ? (isEn ? 'Normal' : '正常') : (isEn ? 'Degraded' : '降级中'))}</span>
                </div>
              ))}
            </div>
          )}

          {embed && (
            <div className="row-between wrap" style={{ gap: 8, marginTop: hotSources.length > 0 ? 12 : 0 }}>
              <span className="row" style={{ gap: 8, alignItems: 'center' }}>
                <span className={`dot ${embed.mocked ? 'dot-amber' : 'dot-green'}`} />
                <span className="small">{isEn ? 'Semantic Vectors (Memory Recall / Topic Clustering)' : '语义向量（记忆召回 / 话题聚类 / 选题粗排）'}</span>
                <span className="badge badge-gray">{embed.mocked ? (isEn ? 'Hash Approx' : '哈希近似') : (embed.model || 'Embedding')}</span>
              </span>
              <span className="small muted">
                {embed.mocked ? (isEn ? 'No embedding model configured, approx via literal similarity' : '未配嵌入模型，按字面相似度近似') : (isEn ? 'Live embedding model' : '真实嵌入模型')}
              </span>
            </div>
          )}

          <div className="divider" style={{ margin: '14px 0' }} />
          <p className="small muted" style={{ lineHeight: 1.7, margin: 0 }}>
            {isEn ? (
              <>
                <b>Data Source Transparency Disclosure: </b>Competitor tracking only collects publicly available account and post info across platforms; no private data or platform credentials are ever retrieved or stored. If you are the owner of a tracked account, you can{' '}
                <a href="/legal/data-request" target="_blank" rel="noreferrer" style={{ color: 'var(--brand)', fontWeight: 600 }}>request removal from tracking →</a>
              </>
            ) : (
              <>
                <b>数据来源透明披露：</b>竞对监控仅采集各平台已公开发布的账号与作品信息，不获取任何非公开数据、不托管平台凭证。
                若你是被监控账号主体，可{' '}
                <a href="/legal/data-request" target="_blank" rel="noreferrer" style={{ color: 'var(--brand)', fontWeight: 600 }}>申请移除监控 →</a>
              </>
            )}
          </p>
        </Card>
      )}
    </div>
  );
}
