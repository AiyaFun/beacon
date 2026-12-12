import React, { useState, useEffect } from 'react';
import Link from 'next/link';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { PageHead, Card, Stat } from '@/components/ui';
import { OpsNav } from '../../app/(ops)/OpsNav';
import NotFound from '@/components/NotFound';

export default function OpsGrowthView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  const [loading, setLoading] = useState(true);
  const [notFound, setNotFound] = useState(false);
  const [funnel, setFunnel] = useState<any>({});
  const [error, setError] = useState('');

  const loadData = async () => {
    try {
      setLoading(true);
      const res = await api.get('/api/app/ops/growth');
      if (res && res.ok !== false && (res.funnel || Array.isArray(res.steps))) {
        if (res.funnel) {
          setFunnel(res.funnel);
        } else {
          const derived: Record<string, any> = {
            days: res.days,
            referralSignups: res.referralSignups ?? 0,
            downloads: res.downloads ?? {},
            steps: res.steps,
          };
          for (const st of res.steps || []) {
            if (st?.key) derived[st.key] = st.count ?? st.value ?? 0;
          }
          setFunnel(derived);
        }
      } else if (res?.status === 404 || res?.error === 'not found') {
        setNotFound(true);
      } else {
        setError(res?.error || '加载增长数据失败');
      }
    } catch (err: any) {
      if (err?.status === 404 || err?.message === 'not found') {
        setNotFound(true);
      } else {
        setError(err?.message || '加载增长数据失败');
      }
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadData();
  }, []);

  if (notFound) {
    return <NotFound />;
  }

  if (loading && Object.keys(funnel).length === 0 && !error) {
    return null;
  }

  return (
    <div className="ops-shell" style={{ padding: '24px 32px', maxWidth: 1200, margin: '0 auto' }}>
      <header className="ops-header" style={{ marginBottom: 24, display: 'flex', alignItems: 'center', gap: 16 }}>
        <strong style={{ fontSize: 16 }}>{isEn ? 'Beacon · Ops Console' : '烽火台 · 平台运维台'}</strong>
        <span className="badge badge-red">{isEn ? 'Cross-Tenant' : '跨租户 · 平台级'}</span>
        <OpsNav />
        <Link className="btn btn-sm btn-ghost" href="/" style={{ marginLeft: 'auto' }}>
          {isEn ? 'Back to App' : '返回前台'}
        </Link>
      </header>

      {error && <div className="banner error" style={{ marginBottom: 16 }}>{error}</div>}

      <PageHead
        title={isEn ? 'Growth Funnel' : '增长漏斗'}
        desc={isEn ? 'User activation & retention metrics' : '注册、人设创建、首次采纳、发布与付费转化全链路'}
      />

      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(200px, 1fr))', gap: 16, margin: '20px 0' }}>
        <Stat label={isEn ? 'Registered' : '注册用户'} value={String(funnel.registered || 0)} hint={isEn ? 'Top of funnel' : '总注册数'} />
        <Stat label={isEn ? 'Persona Created' : '人设创建'} value={String(funnel.personaCreated || 0)} hint={isEn ? 'Setup completed' : '完成冷启动'} />
        <Stat label={isEn ? 'First Draft' : '生成初稿'} value={String(funnel.firstDraft || 0)} hint={isEn ? 'Core activation' : '核心激活'} />
        <Stat label={isEn ? 'Subscribed' : '付费订阅'} value={String(funnel.subscribed || 0)} hint={isEn ? 'Paid conversion' : '付费转化'} />
      </div>
    </div>
  );
}
