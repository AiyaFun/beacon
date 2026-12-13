import React from 'react';
import Link from 'next/link';
import { useI18n } from '@/lib/i18n';
import { Icon } from '@/components/icons';
import { PublicHeader } from '@/components/PublicHeader';

export default function PricingView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  const plans = [
    {
      key: 'free',
      name: isEn ? 'Free' : '免费版',
      price: '¥0',
      unit: '',
      sub: isEn ? 'Full feature access with a daily AI quota' : '核心功能全开，每天 30 次 AI 额度',
      note: isEn ? 'No expiry · Ideal for trying the daily topic workflow' : '永久免费 · 适合体验每日热点雷达与选题推荐',
      features: isEn
        ? ['Multi-platform trending radar', 'Daily AI topic recommendations', 'Basic compliance check', 'Browser collector extension']
        : ['全网多平台热榜监听', '每日 AI 爆款选题推荐', '基础发布前合规红线扫描', '浏览器采集助手插件'],
      featured: false,
    },
    {
      key: 'personal',
      name: isEn ? 'Pro Plan' : '标准版',
      price: '¥99',
      unit: isEn ? '/ mo' : '/ 月',
      sub: isEn ? 'Platform-hosted AI models, ready out of the box' : '平台托管大模型额度，开箱即用无需配 Key',
      note: isEn ? 'Annual ¥990 (2 months free)' : '年付 ¥990（付 10 个月用 12 个月）',
      features: isEn
        ? ['High-quota platform AI models', 'Full drafting, cover & multi-platform rewrite', 'Competitor monitoring & viral genes', 'Feishu / DingTalk / WeChat bot push']
        : ['高额度平台托管大模型', '完整写作台、配图生成与多平台改写', '竞对监控、爆款基因与数据复盘', '飞书 / 钉钉 / 企微 / 微信机器人推送'],
      featured: true,
    },
    {
      key: 'byok',
      name: isEn ? 'BYOK Edition' : '自带 Key 版',
      price: '¥69',
      unit: isEn ? '/ mo' : '/ 月',
      sub: isEn ? 'Bring your own API keys; unmetered AI usage' : '自带模型 API Key，AI 调用不限次数',
      note: isEn ? 'Annual ¥690 · Lifetime ¥2,999 one-time' : '年付 ¥690 · 永久买断 ¥2,999 一次付清',
      features: isEn
        ? ['Connect DeepSeek, Qwen, Kimi, OpenAI, Claude', 'Per-feature model routing & cost control', 'All Pro workspace & automation features', 'Optional one-time lifetime license']
        : ['支持接入 DeepSeek / 通义 / Kimi / OpenAI / Claude', '按功能自由路由不同模型，成本可控', '完整包含标准版全部工作台与自动化能力', '支持永久买断，一次付费长期使用'],
      featured: false,
    },
  ];

  return (
    <div className="public-page">
      <PublicHeader />
      <main className="public-content">
      <div style={{ textAlign: 'center', marginBottom: 44 }}>
        <span className="badge badge-brand" style={{ marginBottom: 12 }}>
          {isEn ? 'Pricing Plans' : '套餐方案'}
        </span>
        <h1 style={{ fontSize: 32, fontWeight: 800, letterSpacing: '-0.03em', margin: '0 0 12px' }}>
          {isEn ? 'Simple, Transparent Pricing' : '透明合理的价格，按你的创作节奏选'}
        </h1>
        <p className="muted" style={{ fontSize: 15, maxWidth: 560, margin: '0 auto', lineHeight: 1.6 }}>
          {isEn
            ? 'Start free with a 30-day Pro trial. Pay via WeChat, manual renewal with no surprise charges.'
            : '新用户注册即送 30 天标准版试用。支持微信扫码支付，手动续费无自动扣费。'}
        </p>
      </div>

      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(290px, 1fr))', gap: 22 }}>
        {plans.map((p) => (
          <div
            key={p.key}
            className="card card-hover"
            style={{
              padding: 28,
              border: p.featured ? '1.5px solid var(--brand)' : '1px solid var(--border)',
              boxShadow: p.featured ? '0 10px 32px rgba(232, 85, 45, 0.10)' : undefined,
              display: 'flex',
              flexDirection: 'column',
              position: 'relative',
            }}
          >
            {p.featured && (
              <span
                className="badge badge-brand"
                style={{ position: 'absolute', top: -11, right: 22, padding: '3px 10px' }}
              >
                {isEn ? 'Most Popular' : '最推荐'}
              </span>
            )}
            <h3 style={{ fontSize: 19, fontWeight: 750, margin: '0 0 6px' }}>{p.name}</h3>
            <p className="small muted" style={{ minHeight: 36, margin: '0 0 18px', lineHeight: 1.5 }}>{p.sub}</p>

            <div style={{ margin: '0 0 8px', display: 'flex', alignItems: 'baseline', gap: 4 }}>
              <span style={{ fontSize: 38, fontWeight: 850, letterSpacing: '-0.03em', fontVariantNumeric: 'tabular-nums' }}>
                {p.price}
              </span>
              {p.unit && <span className="small muted">{p.unit}</span>}
            </div>
            <p className="small muted" style={{ marginBottom: 20, minHeight: 20 }}>{p.note}</p>

            <div style={{ borderTop: '1px solid var(--border)', paddingTop: 18, marginBottom: 24, display: 'flex', flexDirection: 'column', gap: 10 }}>
              {p.features.map((f) => (
                <div key={f} className="row" style={{ gap: 8, alignItems: 'flex-start' }}>
                  <Icon.check size={15} style={{ color: 'var(--brand)', flexShrink: 0, marginTop: 2 }} />
                  <span className="small" style={{ lineHeight: 1.5 }}>{f}</span>
                </div>
              ))}
            </div>

            <Link
              href="/billing"
              className={`btn ${p.featured ? 'btn-primary' : ''}`}
              style={{ marginTop: 'auto', width: '100%' }}
            >
              {isEn ? 'Choose Plan' : '选择此套餐'}
            </Link>
          </div>
        ))}
      </div>
      </main>
    </div>
  );
}
