import React, { useState, useEffect } from 'react';
import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import { useRefreshVersion } from '@/lib/compat/next-navigation';
import { api } from '@/lib/api';
import { useSession } from '@/lib/session';
import { useI18n } from '@/lib/i18n';
import { Card } from '@/components/ui';
import { HubHeader } from '@/components/HubHeader';
import { RunsClientView } from '../app/(app)/runs/RunsClientView';
import { WorkBoard } from '../app/(app)/runs/WorkBoard';
import type { RunEntry, RunStatus } from '@/lib/runs/badge';

export default function RunsView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';
  const { session } = useSession();
  const searchParams = useSearchParams();
  const refreshVersion = useRefreshVersion();
  const view = searchParams.get('view') || '';

  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [runs, setRuns] = useState<RunEntry[]>([]);
  const [workItems, setWorkItems] = useState<any[]>([]);
  const [workOptions, setWorkOptions] = useState<{ agents: any[]; drafts: any[]; publishRecords: any[] }>({
    agents: [],
    drafts: [],
    publishRecords: [],
  });
  const [counts, setCounts] = useState({ waiting: 0, running: 0, failed: 0, done: 0 });
  const showClosed = searchParams.get('closed') === '1';

  const fetchRuns = async () => {
    try {
      setLoading(true);
      const res = await api.get('/api/app/runs/overview');
      if (res) {
        const mapped: RunEntry[] = (res.runs || []).map((r: any) => {
          let status: RunStatus = 'done';
          if (r.status === 'running' || r.status === 'queued') status = 'running';
          else if (
            r.status === 'waiting' ||
            r.status === 'waiting_approval' ||
            r.status === 'awaiting_confirm' ||
            r.status === 'waiting_confirm' ||
            r.status === 'waiting_browser' ||
            r.status === 'waiting_quota'
          ) status = 'waiting';
          else if (r.status === 'failed' || r.status === 'error' || r.status === 'cancelled') status = 'failed';

          return {
            id: r.id,
            kind: (r.kind || 'agent') as any,
            title: r.goal || r.title || 'AI 执行任务',
            status,
            detail: r.error || r.detail || (r.steps ? `${r.steps} 个步骤` : ''),
            href: (r.kind || 'agent') === 'workflow' ? '/workflows' : `/assistant?run=${encodeURIComponent(r.id)}`,
            at: r.createdAt || new Date().toISOString(),
            startedAt: r.createdAt,
            accountName: r.accountName || '',
          };
        });
        setRuns(mapped);
        if (Array.isArray(res.workItems)) {
          setWorkItems(res.workItems);
        }

        const c = res.counts || {};
        setCounts({
          waiting: c.waiting || mapped.filter((r) => r.status === 'waiting').length,
          running: c.running || mapped.filter((r) => r.status === 'running').length,
          failed: c.failed || mapped.filter((r) => r.status === 'failed').length,
          done: c.done || mapped.filter((r) => r.status === 'done').length,
        });
      }
    } catch (err: any) {
      setError(err?.message || '加载运行记录失败');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    fetchRuns();
  }, [refreshVersion]);

  useEffect(() => {
    if (view !== 'work') return;
    Promise.all([
      api.get('/api/app/workflows/overview').catch(() => null),
      api.get('/api/app/studio/overview').catch(() => null),
      api.get('/api/app/data/overview').catch(() => null),
    ]).then(([wfRes, stRes, dtRes]) => {
      const agents = Array.isArray(wfRes?.templates)
        ? wfRes.templates.map((t: any) => ({ id: t.id, name: t.name, emoji: t.emoji || '🤖' }))
        : [];
      const drafts = Array.isArray(stRes?.drafts)
        ? stRes.drafts.map((d: any) => ({ id: d.id, title: d.title, platform: d.platform }))
        : [];
      const publishRecords = Array.isArray(dtRes?.records)
        ? dtRes.records.map((r: any) => ({ id: r.id, title: r.title || r.platform, platform: r.platform }))
        : [];
      setWorkOptions({ agents, drafts, publishRecords });
    });
  }, [view, refreshVersion]);

  const tabs = (
    <div className="tabs tabs-inline">
      <Link href="/runs" className={`tab${view !== 'work' ? ' active' : ''}`}>
        {isEn ? 'Task Runs' : '任务记录'}
      </Link>
      <Link href="/runs?view=work" className={`tab${view === 'work' ? ' active' : ''}`}>
        {isEn ? 'Work Orders' : '内容工单'}
      </Link>
    </div>
  );

  return (
    <div className="page-shell">
      <HubHeader
        title={isEn ? 'Execution Log' : '执行记录'}
        hint={
          isEn
            ? 'All agent runs, skill executions, and content work orders in one place.'
            : '集中查看所有智能体运行、技能执行与内容工单进度'
        }
        tabs={tabs}
      />

      {error && <div className="banner error">{error}</div>}

      {view === 'work' ? (
        <Card
          title={isEn ? 'Work Order Board' : '看板'}
          sub={isEn ? 'Track content tasks from topic to publish' : '从选题立项到成稿发布的全流程内容工单'}
        >
          <WorkBoard
            items={workItems}
            options={{
              accounts: (session?.accounts || []).map((a: any) => ({
                id: a.id,
                name: a.displayName || a.name || a.platform,
                platform: a.platform,
              })),
              agents: workOptions.agents,
              drafts: workOptions.drafts,
              publishRecords: workOptions.publishRecords,
            }}
            readOnly={false}
            showClosed={showClosed}
          />
        </Card>
      ) : (
        <RunsClientView rows={runs} n={counts} />
      )}
    </div>
  );
}
