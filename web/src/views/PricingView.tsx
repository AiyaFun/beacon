import React from 'react';
import Link from 'next/link';
import { useI18n } from '@/lib/i18n';
import { Card } from '@/components/ui';

export default function PricingView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  const plans = [
    {
      key: 'free',
      name: isEn ? 'Free' : '免费版',
      price: '¥0',
      unit: '',
      sub: isEn ? 'Everything, with a daily AI cap' : '功能全开，AI 每天 30 次',
      note: isEn ? 'No expiry. Enough to run one topic brief a day.' : '无到期日。够每天跑一份选题推荐。',
      featured: false,
    },
    {
      key: 'personal',
      name: isEn ? 'Pro Plan' : '标准版',
      price: '¥99',
      unit: isEn ? '/ mo' : '/ 月',
      sub: isEn ? 'AI provided by platform, ready to use' : 'AI 由平台提供，即开即用',
      note: isEn ? 'Annual ¥990 (pay 10 months, get 12)' : '年付 ¥990（付 10 个月用 12 个月）',
      featured: true,
    },
    {
      key: 'byok',
      name: isEn ? 'BYOK Edition' : '自带 Key 版',
      price: '¥69',
      unit: isEn ? '/ mo' : '/ 月',
      sub: isEn ? 'Bring your own model key; platform charges tooling only' : '自带模型 Key，平台只收工具费',
      note: isEn ? 'Annual ¥690 · Lifetime ¥2,999 one-time' : '年付 ¥690 · 永久买断 ¥2,999 一次付清',
      featured: false,
    },
  ];

  return (
    <div style={{ maxWidth: 1000, margin: '40px auto', padding: '0 20px' }}>
      <div style={{ textAlign: 'center', marginBottom: 40 }}>
        <h1 style={{ fontSize: 32, fontWeight: 800, margin: '0 0 12px' }}>
          {isEn ? 'Simple, Transparent Pricing' : '透明合理的价格，按你的创作节奏选'}
        </h1>
        <p className="muted" style={{ fontSize: 16 }}>
          {isEn
            ? 'Start free with 30-day trial. Upgrade anytime.'
            : '免费开始送 30 天试用。支持微信扫码支付，随时随地开启创作。'}
        </p>
      </div>

      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(280px, 1fr))', gap: 20, marginBottom: 40 }}>
        {plans.map((p) => (
          <div
            key={p.key}
            className="card"
            style={{
              padding: 24,
              border: p.featured ? '2px solid var(--brand)' : '1px solid var(--border)',
              display: 'flex',
              flexDirection: 'column',
              position: 'relative',
            }}
          >
            {p.featured && (
              <span
                className="badge badge-brand"
                style={{ position: 'absolute', top: -12, right: 20, padding: '2px 10px' }}
              >
                {isEn ? 'Popular' : '最推荐'}
              </span>
            )}
            <h3 style={{ fontSize: 20, margin: '0 0 8px' }}>{p.name}</h3>
            <p className="small muted" style={{ minHeight: 36, margin: '0 0 16px' }}>{p.sub}</p>
            <div style={{ margin: '0 0 16px', display: 'flex', alignItems: 'baseline', gap: 4 }}>
              <span style={{ fontSize: 36, fontWeight: 800 }}>{p.price}</span>
              <span className="small muted">{p.unit}</span>
            </div>
            <p className="small muted" style={{ minHeight: 40, marginBottom: 20 }}>{p.note}</p>
            <Link
              href="/billing"
              className={`btn ${p.featured ? 'btn-primary' : ''}`}
              style={{ marginTop: 'auto', textAlign: 'center' }}
            >
              {isEn ? 'Choose Plan' : '选择此套餐'}
            </Link>
          </div>
        ))}
      </div>
    </div>
  );
}
