import React, { useState, useEffect } from 'react';
import { useRefreshVersion } from '@/lib/compat/next-navigation';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { Card, Fold } from '@/components/ui';
import { HubHeader } from '@/components/HubHeader';
import { RoleTabs } from '@/components/RoleTabs';
import { WorkflowsTwoPanel, type RoutineItem, type AgentItem } from '../app/(app)/workflows/WorkflowsTwoPanel';
import { AgentCreateActions } from '@/components/AgentCreateActions';
import { PresetManager } from '../app/(app)/workflows/PresetManager';
import { WorkflowMarket } from '../app/(app)/workflows/WorkflowMarket';
import { Schedules } from '../app/(app)/workflows/Schedules';
import { AutomationCard } from '../app/(app)/settings/AutomationCard';
import { HealthInbox } from '../app/(app)/workflows/HealthInbox';

export default function WorkflowsView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';
  const refreshVersion = useRefreshVersion();

  const [loading, setLoading] = useState(true);
  const [data, setData] = useState<any>(null);
  const [sysAuto, setSysAuto] = useState<any>(null);
  const [error, setError] = useState('');

  const loadData = async () => {
    try {
      setLoading(true);
      const [res, sysRes] = await Promise.all([
        api.get('/api/app/workflows/overview'),
        api.get('/api/app/settings').catch(() => null),
      ]);
      if (res && res.ok !== false) {
        setData(res);
      }
      if (sysRes && sysRes.ok !== false) {
        setSysAuto(sysRes);
      }
    } catch (err: any) {
      setError(err?.message || '加载工作流失败');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadData();
  }, [refreshVersion]);

  const rawTemplates = Array.isArray(data?.templates) ? data.templates : [];
  const templates = rawTemplates.map((t: any) => {
    let parsedSteps: any[] = [];
    if (Array.isArray(t.steps)) parsedSteps = t.steps;
    else if (typeof t.steps === 'string') {
      try {
        const p = JSON.parse(t.steps);
        if (Array.isArray(p)) parsedSteps = p;
      } catch {
        parsedSteps = [];
      }
    }
    const stepLabels = Array.isArray(t.stepLabels)
      ? t.stepLabels
      : parsedSteps.map((s: any, idx: number) => s?.label || s?.title || s?.type || `步骤 ${idx + 1}`);
    return {
      ...t,
      id: t.id || t.slug || '',
      slug: t.slug || t.id || '',
      name: t.name || '',
      description: t.description || '',
      persona: t.persona || '',
      requires: t.requires || '',
      emoji: t.emoji || '🤖',
      category: t.category || 'general',
      installed: t.installed !== false,
      isBuiltin: Boolean(t.isBuiltin),
      costlySteps: typeof t.costlySteps === 'number' ? t.costlySteps : stepLabels.length,
      stepLabels,
    };
  });
  const rawPresets = Array.isArray(data?.presets) ? data.presets : [];
  const presets = rawPresets.map((p: any) => ({
    ...p,
    id: p.id || '',
    title: p.title || '',
    goal: p.goal || '',
    agentTemplateId: p.agentTemplateId || null,
    authMode: p.authMode || 'unattended',
    preauthorizedTools: Array.isArray(p.preauthorizedTools) ? p.preauthorizedTools : [],
    enabled: p.enabled !== false,
    providerId: p.providerId || null,
  }));
  const rawSchedules = Array.isArray(data?.schedules) ? data.schedules : [];
  const schedules = rawSchedules.map((r: any) => ({
    ...r,
    id: r.id || '',
    templateName: r.templateName || r.template?.name || r.title || '定时任务',
    atHour: Number(r.atHour ?? 9),
    atMinute: Number(r.atMinute ?? 0),
    weekdays: Array.isArray(r.weekdays) ? r.weekdays : [],
    enabled: Boolean(r.enabled),
    failStreak: Number(r.failStreak ?? 0),
    lastRunAt: r.lastRunAt || null,
    lastStatus: r.lastStatus || null,
    lastError: r.lastError || null,
    providerId: r.providerId || null,
    modelLabel: r.modelLabel || '自动',
  }));
  const health = Array.isArray(data?.health) ? data.health : [];
  const models = Array.isArray(data?.models) ? data.models : [];

  const installed = templates.filter((t: any) => t.installed !== false);

  const routineItems: RoutineItem[] = schedules.map((r: any) => ({
    id: r.id,
    label: r.templateName || '定时任务',
    when: `${String(r.atHour || 0).padStart(2, '0')}:${String(r.atMinute || 0).padStart(2, '0')}`,
    enabled: !!r.enabled,
    autoPaused: !r.enabled && (r.failStreak || 0) >= 3,
    lastStatus: r.lastStatus || null,
    lastError: r.lastError || null,
  }));

  const agentItems: AgentItem[] = installed.map((t: any) => ({
    id: t.id,
    emoji: t.emoji || '🤖',
    name: t.name,
    meta: t.persona || t.description || '',
    state: (t.enabled !== false ? 'available' : 'disabled') as any,
    stateReason: '',
  }));

  const agentOptions = templates.map((t: any) => ({
    id: t.id,
    name: t.name,
    label: `${t.emoji || '🤖'} ${t.name}`,
    autonomous: t.mode === 'autonomous',
    emoji: t.emoji || '🤖',
    defaultGoal: t.defaultGoal || t.description || '',
  }));

  return (
    <div className="page-shell">
      <HubHeader
        title={isEn ? 'Skills & Connectors' : '技能 · 连接器'}
        hint={
          isEn
            ? 'Workflows & scheduled tasks · Steps and actions execute deterministically'
            : '工作流与定时任务 · 步骤化执行'
        }
        tabs={<RoleTabs active="agent" inline />}
        meta={
          <span className="small muted hide-mobile">
            {isEn ? `Installed ${installed.length} / Market ${templates.length}` : `已装 ${installed.length} / 市场 ${templates.length}`}
          </span>
        }
        action={<AgentCreateActions />}
      />

      {error && <div className="banner error">{error}</div>}

      <Card
        title={isEn ? 'Health & exceptions' : '健康与异常'}
        sub={
          isEn
            ? 'Model · channels · executor · knowledge · scheduler checks'
            : '模型 · 渠道 · 执行器 · 知识 · 定时器 — 只读诊断'
        }
      >
        <HealthInbox items={health} />
      </Card>

      <WorkflowsTwoPanel
        routines={routineItems}
        agents={agentItems}
        readOnly={false}
        scheduleWorks={true}
      />

      <Fold
        title={isEn ? 'Pipeline Market & Advanced Schedules' : '流水线模板市场与高级排程'}
          sub={isEn ? 'Browse workflow templates, reusable presets, and cron schedules' : '浏览自动化模板、常用任务预设与定时排程'}
          defaultOpen={true}
          note={
            <span className="badge badge-gray">
              {isEn
                ? `${templates.length} templates · ${schedules.length} schedules`
                : `${templates.length} 套模板 · ${schedules.length} 条排程`}
            </span>
          }
        >
          <div className="workflows-cols">
            <div className="workflows-col-main">
              <WorkflowMarket
                templates={templates}
                readOnly={false}
                activeRun={data?.activeRun || null}
                lang={lang}
                routineState={data?.routineState || {}}
                canSchedule={true}
                ledgerState={data?.ledgerState || {}}
              />
            </div>
            <div className="workflows-col-side">
              <Card
                title={isEn ? 'Recurring Tasks & Presets' : '反复要做的事'}
                sub={isEn ? 'Save common tasks as presets or run them on schedule' : '把高频任务存为预设，或按日/周自动定时执行'}
              >
                <PresetManager
                  presets={presets}
                  models={models}
                  agents={agentOptions}
                  tools={Array.isArray(data?.tools) ? data.tools : []}
                />
                <div id="schedules" style={{ marginTop: 16 }}>
                  <Schedules
                    scheduleWorks={true}
                    rows={schedules}
                    models={models}
                    agents={agentOptions}
                    maxSchedules={10}
                    maxRunsPerDay={10}
                    autoPauseFails={3}
                    readOnly={false}
                  />
                </div>
              </Card>
              {sysAuto && (
                <div style={{ marginTop: 14 }}>
                  <Card
                    title={isEn ? 'System Automation Switches' : '系统自动运转开关'}
                    sub={isEn ? 'Built-in workspace automation toggles' : '工作区内置自动化开关（与运行设置页同步）'}
                  >
                    <AutomationCard
                      config={sysAuto?.automation?.config || sysAuto?.automationConfig || {}}
                      lastRuns={sysAuto?.automation?.lastRuns || sysAuto?.lastRuns || {}}
                      canEdit={true}
                    />
                  </Card>
                </div>
              )}
            </div>
          </div>
        </Fold>
    </div>
  );
}
