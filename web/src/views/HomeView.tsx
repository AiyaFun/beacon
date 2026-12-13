'use client';

import React, { useEffect, useState } from 'react';
import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import { useSession } from '@/lib/session';
import { TaskDeckHome } from '@/components/TaskDeckHome';
import { HotTopicBoard } from '@/components/HotTopicBoard';
import { WorkflowGuideMap } from '@/components/WorkflowGuideMap';
import { PresetCards } from '@/components/PresetCards';
import { TrialProgressCard } from '@/components/TrialProgressCard';
import { PersonaGuideBanner } from '@/components/PersonaGuideBanner';
import { WeekBattleHeader } from '@/components/WeekBattleHeader';
import { BattleReport } from '@/components/BattleReport';
import { TaskList } from '@/components/TaskList';
import { Fold } from '@/components/ui';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { useRefreshVersion } from '@/lib/compat/next-navigation';

export function HomeView() {
  const { session } = useSession();
  const { lang } = useI18n();
  const searchParams = useSearchParams();
  const initialGoal = searchParams.get('goal');
  const refreshVersion = useRefreshVersion();
  const isEn = lang === 'en';

  const [data, setData] = useState<any>(null);
  const [battle, setBattle] = useState<any>(null);
  const [mode, setMode] = useState<'simple' | 'classic'>(() => {
    if (initialGoal) return 'classic';
    if (typeof window !== 'undefined') {
      try {
        return localStorage.getItem('beacon_home_mode') === 'classic' ? 'classic' : 'simple';
      } catch {}
    }
    return 'simple';
  });

  useEffect(() => {
    if (initialGoal) setMode('classic');
  }, [initialGoal]);

  const switchMode = (next: 'simple' | 'classic') => {
    setMode(next);
    try { localStorage.setItem('beacon_home_mode', next); } catch {}
  };

  useEffect(() => {
    let unmounted = false;

    async function loadData() {
      try {
        let [homeRes, battleRes] = await Promise.all([
          api.get('/api/app/home/overview'),
          api.get('/api/app/battle/overview'),
        ]);

        // 如果未登录，自动触发访客体验会话以拉取完整演示工作台
        if (!homeRes.ok && (homeRes.error === '未登录' || homeRes.status === 401)) {
          const guestRes = await api.post('/api/app/auth/guest');
          if (guestRes && guestRes.ok) {
            [homeRes, battleRes] = await Promise.all([
              api.get('/api/app/home/overview'),
              api.get('/api/app/battle/overview'),
            ]);
          }
        }

        if (!unmounted) {
          if (homeRes && homeRes.ok) setData(homeRes);
          if (battleRes && battleRes.ok) setBattle(battleRes);
        }
      } catch {
        // 失败降级使用默认展示数据
      }
    }

    loadData();
    return () => {
      unmounted = true;
    };
  }, [session, refreshVersion]);

  const memberName = data?.memberName || session?.memberName || (isEn ? 'Creator' : '创作者');
  const activeRuns = data?.activeRuns || [];
  const authorizableTools = data?.authorizableTools || [];
  const models = data?.models && data.models.length > 0 ? data.models : [
    { id: 'auto', label: isEn ? 'Auto' : '自动', note: isEn ? 'Smart Routing' : '按功能路由挑模型' },
    { id: 'platform', label: isEn ? 'Platform Model' : '平台调度模型', note: isEn ? 'Platform quota' : '平台渠道 · 按套餐额度' },
  ];
  const presetCards = data?.presetCards || [];
  const trial = data?.trial || null;
  const personaBlank = Boolean(data?.personaBlank);
  const competitors = data?.competitors ?? 3;
  const tasks = data?.tasks || [];
  const taskCount = data?.taskOpenCount ?? 0;

  const currentBattleReport = battle?.metrics
    ? battle
    : {
        ok: true,
        metrics: battle?.metrics || [
          { label: isEn ? '7-Day Views' : '近7天播放', value: null, sub: isEn ? 'Published works' : '仅统计能拿到播放量的作品' },
          { label: isEn ? 'Posts' : '更新条数', value: 0, sub: isEn ? 'Last 7 days' : '近 7 天已发布' },
          { label: isEn ? 'Completion' : '平均完播率', value: null, sub: isEn ? 'Benchmark ~40%' : '健康线约 40%' },
          { label: isEn ? 'Interaction' : '互动率', value: null, sub: isEn ? 'Likes + comments / views' : '赞藏评转/播放' },
        ],
        ideas: Array.isArray(battle?.ideas) ? battle.ideas : [],
        fixes: battle?.fixes || [],
        rivals: battle?.rivals || [],
        recentWorks: battle?.recentWorks || [],
      };

  if (mode === 'simple') {
    return (
      <div className="page-shell">
        <WorkflowGuideMap compact />
        <HotTopicBoard onSwitchClassic={() => switchMode('classic')} />
      </div>
    );
  }

  return (
    <div className="page-shell">
      <WorkflowGuideMap compact hideInput />
      <div
        className="row-between wrap"
        style={{
          padding: '10px 16px',
          borderRadius: 12,
          background: 'var(--surface)',
          border: '1px solid var(--border)',
        }}
      >
        <div className="row" style={{ gap: 8 }}>
          <span className="badge badge-brand">{isEn ? 'Full Mode' : '完整工作台'}</span>
          <span className="small muted">{isEn ? 'AI dispatch, weekly battle report & to-do checklist' : '指令派活 · 本周作战报告 · 待办清单'}</span>
        </div>
        <button type="button" className="btn btn-sm" onClick={() => switchMode('simple')}>
          {isEn ? 'Switch to Viral Topic Board' : '切回极简「今日爆款选题」一屏'}
        </button>
      </div>
      <TaskDeckHome
        memberName={memberName}
        initialActive={activeRuns}
        authorizableTools={authorizableTools}
        initialGoal={initialGoal}
        models={models}
      />

      {presetCards.length > 0 && (
        <div style={{ marginBottom: 16 }}>
          <PresetCards presets={presetCards} />
        </div>
      )}

      {trial && <TrialProgressCard trial={trial} />}
      {personaBlank && <PersonaGuideBanner />}

      <section className="card" style={{ padding: 16 }}>
        <div className="row-between wrap" style={{ gap: 8, marginBottom: 12 }}>
          <div>
            <h3 style={{ margin: 0, fontSize: 15 }}>{isEn ? 'Weekly Performance Snapshot' : '本周表现速览'}</h3>
            <p className="small muted" style={{ margin: '2px 0 0' }}>
              {isEn ? 'Key metrics this week · Full diagnostics & rival moves in Weekly Battle' : '核心指标一览，完整诊断、高潜选题与同行动态在「本周作战」查看'}
            </p>
          </div>
          <Link href="/battle" className="btn btn-sm btn-primary">
            {isEn ? 'Open Full Weekly Battle →' : '查看完整本周作战报告 →'}
          </Link>
        </div>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(150px, 1fr))', gap: 10 }}>
          {(currentBattleReport.metrics || []).slice(0, 4).map((m: any, i: number) => (
            <div key={i} className="surface" style={{ padding: 12, borderRadius: 10 }}>
              <div className="small muted">{m.label}</div>
              <div style={{ fontSize: 20, fontWeight: 700, marginTop: 4 }}>{m.value ?? '—'}</div>
              {m.sub && <div className="small muted" style={{ fontSize: 11.5, marginTop: 2 }}>{m.sub}</div>}
            </div>
          ))}
        </div>
      </section>

      <Fold
        title={isEn ? 'To-Do List' : '待办清单'}
        sub={isEn ? 'Add items, check when done' : '自己加，做完打勾'}
        note={
          <span className="small muted">
            {taskCount} {isEn ? 'unfinished' : '条未完成'}
          </span>
        }
      >
        <TaskList tasks={tasks} />
      </Fold>
    </div>
  );
}

export default HomeView;
