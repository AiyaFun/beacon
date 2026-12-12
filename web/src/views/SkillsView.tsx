import React, { useState, useEffect } from 'react';
import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import { useRefreshVersion } from '@/lib/compat/next-navigation';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { Card, Stat } from '@/components/ui';
import { HubHeader } from '@/components/HubHeader';
import { RoleTabs } from '@/components/RoleTabs';
import { SkillCenter } from '../app/(app)/skills/SkillCenter';
import { Market } from '../app/(app)/skills/Market';
import { AiToolList } from '../app/(app)/skills/AiToolList';
import { ProcedureList } from '../app/(app)/skills/ProcedureList';
import { RecipeList } from '../app/(app)/skills/RecipeList';
import { CapabilityTable } from '../app/(app)/skills/CapabilityTable';
import { AgentTools } from '../app/(app)/extension/AgentTools';
import { BrowserReadSwitch } from '../app/(app)/extension/BrowserReadSwitch';

export default function SkillsView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';
  const searchParams = useSearchParams();
  const refreshVersion = useRefreshVersion();
  const view = searchParams.get('view') || '';

  const [loading, setLoading] = useState(true);
  const [data, setData] = useState<any>(null);
  const [abilities, setAbilities] = useState<any>(null);
  const [error, setError] = useState('');

  const loadData = async () => {
    try {
      setLoading(true);
      const [skillsRes, abilitiesRes] = await Promise.all([
        api.get('/api/app/skills/overview').catch(() => null),
        api.get('/api/app/skills/abilities').catch(() => null),
      ]);
      if (skillsRes) setData(skillsRes);
      if (abilitiesRes) setAbilities(abilitiesRes);
    } catch (err: any) {
      setError(err?.message || '加载技能中心失败');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadData();
  }, [refreshVersion]);

  const skills = data?.skills || [];
  const market = data?.market || [];
  const aiTools = data?.aiTools || [];
  const procedures = data?.procedures || [];
  const recipes = data?.recipes || [];
  const marketHasEntries = Array.isArray(market) && market.length > 0;

  if (view === 'abilities') {
    const tools = abilities?.tools || [];
    const registry = abilities?.registry || abilities?.items || abilities?.capabilities || [];
    const summary = abilities?.summary || {
      total: registry.length,
      usable: registry.filter((r: any) => r.usable !== false).length,
      blocked: registry.filter((r: any) => r.usable === false).length,
      write: registry.filter((r: any) => r.kind === 'write' || r.write).length,
      costly: registry.filter((r: any) => r.costly).length,
    };

    return (
      <>
        <HubHeader
          title={isEn ? 'Skills & Connectors' : '技能 · 连接器'}
          hint={
            isEn
              ? 'Toggle agent tools, browser reading allowlist, and inspect all capabilities.'
              : '管理 AI 动作工具开关、网页阅读白名单与全量能力注册表'
          }
          tabs={<RoleTabs active="ability" inline />}
        />

        {error && <div className="banner error" style={{ marginBottom: 16 }}>{error}</div>}

        <Card
          id="abilities"
          title={isEn ? 'AI Action Tools' : 'AI 动作工具'}
          sub={
            isEn
              ? 'Control which action tools AI agents can call automatically.'
              : '控制智能体可自动调用的底层动作工具与网页直读能力'
          }
        >
          <AgentTools tools={tools} readOnly={false} />
          <div style={{ marginTop: 16 }}>
            <BrowserReadSwitch
              enabled={Boolean(abilities?.browserReadEnabled)}
              allowlist={abilities?.allowlist || []}
              readOnly={false}
            />
          </div>
        </Card>

        <Card
          title={isEn ? 'Capability Registry' : '能力注册表'}
          sub={
            isEn
              ? 'Full inventory of skills, actions, and connectors registered in this workspace.'
              : '当前工作区已注册的全部技能、动作与连接器状态总览'
          }
        >
          <CapabilityTable rows={registry} summary={summary} />
        </Card>
      </>
    );
  }

  return (
    <>
      <HubHeader
        title={isEn ? 'Skills & Connectors' : '技能 · 连接器'}
        hint={
          isEn
            ? 'A skill is a single step; a workflow chains them. Install, manage and craft custom skills.'
            : '技能是一步，模板是一串 · 安装、管理与自制技能'
        }
        tabs={<RoleTabs active="skill" inline />}
        action={
          <Link href="/skills?view=abilities" className="btn">
            {isEn ? 'Manage connectors' : '管理连接器'}
          </Link>
        }
      />

      {error && <div className="banner error" style={{ marginBottom: 16 }}>{error}</div>}

      <SkillCenter skills={skills} readOnly={false} />

      {marketHasEntries && (
        <Card
          id="market"
          title={isEn ? 'Skill Market' : '技能市场'}
          sub={isEn ? 'Install community and official skill packages' : '一键安装官方与社区技能包'}
        >
          <Market readOnly={false} />
        </Card>
      )}

      <details className="surface" style={{ padding: '14px 18px', marginTop: 16 }}>
        <summary style={{ cursor: 'pointer', fontWeight: 600, fontSize: 13 }}>
          {isEn
            ? `Custom Procedures / Recipes / AI Tools (${procedures.length + recipes.length + aiTools.length})`
            : `自制流程 · 配方 · AI 工具（${procedures.length + recipes.length + aiTools.length} 项）`}
        </summary>
        <div style={{ marginTop: 14, display: 'flex', flexDirection: 'column', gap: 16 }}>
          <div className="grid-stats">
            <Stat label={isEn ? 'Installed Skills' : '已启用技能'} value={skills.filter((s: any) => s.enabled !== false).length} />
            <Stat label={isEn ? 'Procedures' : '操作流程'} value={procedures.length} />
            <Stat label={isEn ? 'Recipes' : '自动化配方'} value={recipes.length} />
            <Stat label={isEn ? 'Custom AI Tools' : '自定义 AI 工具'} value={aiTools.length} />
          </div>
          <ProcedureList items={procedures} readOnly={false} />
          <RecipeList items={recipes} readOnly={false} canRun={true} />
          <AiToolList items={aiTools} readOnly={false} supported={true} />
        </div>
      </details>
    </>
  );
}
