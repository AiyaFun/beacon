'use client';

import React, { useEffect, useMemo, useState } from 'react';
import { usePathname, useSearchParams } from 'next/navigation';
import { Topbar } from '@/components/Topbar';
import { TaskSidebar } from '@/components/TaskSidebar';
import { SidebarUser } from '@/components/SidebarUser';
import { DemoBanner } from '@/components/DemoBanner';
import { NextSteps } from '@/components/NextSteps';
import { GlobalAIAssistant } from '@/components/GlobalAIAssistant';
import { BrowserOpRelay } from '@/components/BrowserOpRelay';
import { TASK_NAV, type NavGroup } from '@/lib/nav';
import { useSession } from '@/lib/session';
import { actLogout } from '@/lib/actions';
import { I18nProvider, useI18n } from '@/lib/i18n';
import { api } from '@/lib/api';
import {
  NavigationProvider,
  clientNavigate,
  isSpaManagedUrl,
  useRefreshVersion,
} from '@/lib/compat/next-navigation';
import type { RunEntry, RunStatus } from '@/lib/runs/badge';

import HomeView from '@/views/HomeView';
const TopicsView = React.lazy(() => import('@/views/TopicsView'));
const StudioView = React.lazy(() => import('@/views/StudioView'));
const ToolkitView = React.lazy(() => import('@/views/ToolkitView'));
const ImagesView = React.lazy(() => import('@/views/ImagesView'));
const ComplianceView = React.lazy(() => import('@/views/ComplianceView'));
const PublishView = React.lazy(() => import('@/views/PublishView'));
const CompetitorsView = React.lazy(() => import('@/views/CompetitorsView'));
const LibraryView = React.lazy(() => import('@/views/LibraryView'));
const HotlistsView = React.lazy(() => import('@/views/HotlistsView'));
const DataView = React.lazy(() => import('@/views/DataView'));
const PersonaView = React.lazy(() => import('@/views/PersonaView'));
const MaterialView = React.lazy(() => import('@/views/MaterialView'));
const SkillsView = React.lazy(() => import('@/views/SkillsView'));
const WorkflowsView = React.lazy(() => import('@/views/WorkflowsView'));
const RunsView = React.lazy(() => import('@/views/RunsView'));
const AssistantView = React.lazy(() => import('@/views/AssistantView'));
const BattleView = React.lazy(() => import('@/views/BattleView'));
const OnboardingView = React.lazy(() => import('@/views/OnboardingView'));
const SettingsView = React.lazy(() => import('@/views/SettingsView'));
const SettingsKeysView = React.lazy(() => import('@/views/SettingsKeysView'));
const SettingsAccountView = React.lazy(() => import('@/views/SettingsAccountView'));
const NotificationsView = React.lazy(() => import('@/views/NotificationsView'));
const MembersView = React.lazy(() => import('@/views/MembersView'));
const BillingView = React.lazy(() => import('@/views/BillingView'));
const ExtensionView = React.lazy(() => import('@/views/ExtensionView'));
const HelpView = React.lazy(() => import('@/views/HelpView'));
const FeedbackView = React.lazy(() => import('@/views/FeedbackView'));
const DesktopView = React.lazy(() => import('@/views/DesktopView'));
const TopicsTodayView = React.lazy(() => import('@/views/TopicsTodayView'));

class ViewErrorBoundary extends React.Component<
  { resetKey: string; children: React.ReactNode },
  { error: Error | null }
> {
  state: { error: Error | null } = { error: null };

  static getDerivedStateFromError(error: Error) {
    return { error };
  }

  componentDidUpdate(prevProps: { resetKey: string }) {
    if (prevProps.resetKey !== this.props.resetKey && this.state.error) {
      this.setState({ error: null });
    }
  }

  render() {
    if (this.state.error) {
      return (
        <div className="card" style={{ padding: 24, margin: '16px 0' }}>
          <b className="small">页面加载遇到小问题，请点击重试</b>
          <div className="small muted" style={{ marginTop: 6 }}>
            {this.state.error.message}
          </div>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            style={{ marginTop: 12 }}
            onClick={() => this.setState({ error: null })}
          >
            重新加载此视图
          </button>
        </div>
      );
    }
    return this.props.children;
  }
}

function normalizePath(p: string): string {
  if (!p || p === '/') return '/';
  return p.endsWith('/') ? p.slice(0, -1) : p;
}

function getPlanLabelClient(plan?: string, lang: string = 'zh'): string {
  const isEn = lang === 'en';
  switch (plan) {
    case 'personal':
    case 'pro':
      return isEn ? 'Pro Plan' : '标准版';
    case 'byok':
      return isEn ? 'BYOK Plan' : '自带 Key 版';
    case 'team':
      return isEn ? 'Team Plan' : '团队版';
    case 'enterprise':
      return isEn ? 'Enterprise' : '企业版';
    case 'trial':
      return isEn ? 'Trial' : '试用版';
    default:
      return isEn ? 'Free Plan' : '免费版';
  }
}

export function TenantShell({ children }: { children: React.ReactNode }) {
  const { session } = useSession();
  const { lang } = useI18n();
  const rawPathname = usePathname();
  const pathname = normalizePath(rawPathname);
  const searchParams = useSearchParams();
  const refreshVer = useRefreshVersion();

  const [recentRuns, setRecentRuns] = useState<RunEntry[]>([]);
  const [runCounts, setRunCounts] = useState<{ waiting: number; running: number }>({ waiting: 0, running: 0 });

  useEffect(() => {
    let cancelled = false;
    api
      .get('/api/app/runs/overview')
      .then((res) => {
        if (cancelled || !res || !Array.isArray(res.runs)) return;
        const mapped: RunEntry[] = res.runs.slice(0, 8).map((r: any) => {
          let status: RunStatus = 'done';
          if (r.status === 'running') status = 'running';
          else if (r.status === 'waiting' || r.status === 'waiting_approval') status = 'waiting';
          else if (r.status === 'failed' || r.status === 'error') status = 'failed';
          return {
            id: r.id,
            kind: (r.kind || 'agent') as any,
            title: r.goal || r.title || 'AI 执行任务',
            status,
            detail: r.error || r.detail || '',
            href: (r.kind || 'agent') === 'workflow' ? '/workflows' : `/assistant?run=${encodeURIComponent(r.id)}`,
            at: r.createdAt || new Date().toISOString(),
            startedAt: r.createdAt,
            accountName: r.accountName || '',
          };
        });
        setRecentRuns(mapped.slice(0, 6));
        const c = res.counts || {};
        setRunCounts({
          waiting: Number(c.waiting ?? mapped.filter((x) => x.status === 'waiting').length) || 0,
          running: Number(c.running ?? mapped.filter((x) => x.status === 'running').length) || 0,
        });
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [session?.accountId, refreshVer]);

  const shellNav: NavGroup[] = useMemo(() => {
    return TASK_NAV.map((g) => ({
      ...g,
      items: g.items.map((it) => {
        if (it.href !== '/runs') return it;
        if (runCounts.waiting > 0) {
          return {
            ...it,
            badge: String(runCounts.waiting),
          };
        }
        if (runCounts.running > 0) {
          return {
            ...it,
            badge: String(runCounts.running),
          };
        }
        return it;
      }),
    }));
  }, [runCounts.waiting, runCounts.running]);

  const settingsGroup = shellNav.find((g) => g.pinBottom) ?? null;
  const demo = Boolean(session?.tenantId && session.tenantId.startsWith('demo'));

  const currentAccount = useMemo(() => {
    const list = session?.accounts || [];
    return list.find((a) => a.id === session?.accountId) || list[0] || null;
  }, [session?.accounts, session?.accountId]);

  const accountName =
    lang === 'en' && (!currentAccount?.name || currentAccount.name === '我的账号')
      ? 'My Account'
      : currentAccount?.name || '我的账号';

  const activeView = useMemo(() => {
    switch (pathname) {
      case '/':
      case '/overview':
        return <HomeView />;
      case '/topics':
      case '/inspiration':
      case '/advisor':
        return <TopicsView />;
      case '/studio':
        return <StudioView />;
      case '/toolkit':
        return <ToolkitView />;
      case '/images':
        return <ImagesView />;
      case '/compliance':
        return <ComplianceView />;
      case '/publish':
        return <PublishView />;
      case '/competitors':
        return <CompetitorsView />;
      case '/library':
        return <LibraryView />;
      case '/hotlists':
        return <HotlistsView />;
      case '/data':
      case '/genes':
      case '/algorithm':
        return <DataView />;
      case '/persona':
        return <PersonaView />;
      case '/material':
        return <MaterialView />;
      case '/skills':
        return <SkillsView />;
      case '/workflows':
        return <WorkflowsView />;
      case '/runs':
        return <RunsView />;
      case '/assistant':
        return <AssistantView />;
      case '/battle':
        return <BattleView />;
      case '/onboarding':
        return <OnboardingView />;
      case '/settings':
        return <SettingsView />;
      case '/settings/keys':
        return <SettingsKeysView />;
      case '/settings/account':
        return <SettingsAccountView />;
      case '/notifications':
        return <NotificationsView />;
      case '/members':
        return <MembersView />;
      case '/billing':
        return <BillingView />;
      case '/extension':
        return <ExtensionView />;
      case '/help':
        return <HelpView />;
      case '/feedback':
        return <FeedbackView />;
      case '/desktop':
        return <DesktopView />;
      case '/topics-today':
        return <TopicsTodayView />;
      default:
        return children;
    }
  }, [pathname, children]);

  // Intercept clicks on raw <a href="/..."> inside the shell so all internal navigation stays in-memory SPA
  const handleShellClick = (e: React.MouseEvent<HTMLDivElement>) => {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    const target = e.target as HTMLElement | null;
    const anchor = target?.closest('a');
    if (!anchor) return;
    if (anchor.target && anchor.target !== '_self') return;
    if (anchor.hasAttribute('download')) return;
    const href = anchor.getAttribute('href');
    if (!href || href.startsWith('#') || href.startsWith('javascript:') || href.startsWith('mailto:')) return;
    if (isSpaManagedUrl(href)) {
      e.preventDefault();
      clientNavigate(href);
    }
  };

  useEffect(() => {
    if (typeof window === 'undefined') return;
    (window as any).__BEACON_APP_SHELL_MOUNTED__ = true;
    return () => {
      (window as any).__BEACON_APP_SHELL_MOUNTED__ = false;
    };
  }, []);

  const userFooter = (
    <SidebarUser
      memberName={session?.memberName || (lang === 'en' ? 'Creator' : '创作者')}
      planLabel={getPlanLabelClient(session?.plan, lang)}
      isPlatformAdmin={Boolean((session as any)?.platformAdmin)}
      settings={settingsGroup}
      logout={actLogout}
      version="1.3.85"
    />
  );

  return (
    <div className="app-shell shell-taskdeck" onClick={handleShellClick}>
      <TaskSidebar
        nav={shellNav}
        recent={recentRuns}
        footer={userFooter}
        desktop={{ version: '1.3.85', platforms: 'macOS · Windows' }}
      />
      <div className="main">
        <Topbar />
        {demo && <DemoBanner />}
        <div className="content">
          <div key={pathname} className="spa-view-transition">
            <ViewErrorBoundary resetKey={`${pathname}?${searchParams.toString()}`}>
              <React.Suspense
                fallback={
                  <div className="card loading-card">
                    <span className="loading-spinner" />
                    <span>{lang === 'en' ? 'Loading view…' : '页面加载中…'}</span>
                  </div>
                }
              >
                {activeView}
              </React.Suspense>
            </ViewErrorBoundary>
          </div>
          <NextSteps nav={shellNav} />
        </div>
      </div>
      <BrowserOpRelay />
      <GlobalAIAssistant accountName={accountName} />
    </div>
  );
}

export function AppShell({
  initialPath = '/',
  children,
}: {
  initialPath?: string;
  children?: React.ReactNode;
}) {
  return (
    <NavigationProvider initialPath={initialPath}>
      <I18nProvider>
        <TenantShell>{children}</TenantShell>
      </I18nProvider>
    </NavigationProvider>
  );
}

export default TenantShell;
