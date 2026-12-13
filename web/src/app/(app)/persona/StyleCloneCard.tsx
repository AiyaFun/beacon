'use client';

import React, { useState } from 'react';
import { useRouter } from 'next/navigation';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';

export function StyleCloneCard() {
  const router = useRouter();
  const { lang } = useI18n();
  const isEn = lang === 'en';

  const [sample1, setSample1] = useState('');
  const [sample2, setSample2] = useState('');
  const [showSecond, setShowSecond] = useState(false);
  const [applyToCard, setApplyToCard] = useState(true);
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<{ tone?: string; learnedMemories?: string[] } | null>(null);
  const [err, setErr] = useState('');

  async function handleClone() {
    const samples = [sample1.trim(), sample2.trim()].filter((s) => s.length >= 30);
    if (samples.length === 0) {
      setErr(isEn ? 'Please paste at least 1 sample article (≥30 chars)' : '请至少粘贴 1 篇不少于 30 字的既往代表作或你最喜欢的参考范文');
      return;
    }
    setErr('');
    setResult(null);
    setBusy(true);
    try {
      const res: any = await api.post('/api/app/persona/learn-samples', {
        samples,
        applyToCard,
      });
      if (!res?.ok) {
        setErr(res?.error || (isEn ? 'Failed to extract style' : '提炼文风失败'));
        return;
      }
      setResult({ tone: res.tone, learnedMemories: res.learnedMemories || [] });
      router.refresh();
    } catch {
      setErr(isEn ? 'Network error' : '请求失败');
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="card feature-banner-card">
      <div className="row-between wrap" style={{ gap: 8, marginBottom: 8 }}>
        <div>
          <div className="row" style={{ gap: 8, alignItems: 'center' }}>
            <span className="badge badge-brand">🧬 15秒冷启动</span>
            <strong style={{ fontSize: 14.5 }}>
              {isEn ? 'Clone Writing DNA & Memories from Your Past Posts' : '粘贴代表作 · 一键克隆你的文风指纹与长期记忆'}
            </strong>
          </div>
          <p className="small muted" style={{ margin: '4px 0 0' }}>
            {isEn
              ? 'Skip tedious forms: paste 1–2 past posts and AI extracts your tone, formatting habits, and writing preferences directly into Memory.'
              : '不用逐项填复杂表单：把你最满意的 1~2 篇旧文贴进来，AI 自动提取语气味道、排版习惯与口头禅写入长期记忆，写稿与多平台改写立刻像你本人。'}
          </p>
        </div>
        {!showSecond && (
          <button type="button" className="btn btn-sm" onClick={() => setShowSecond(true)}>
            + {isEn ? 'Add 2nd Sample' : '再加第 2 篇样文'}
          </button>
        )}
      </div>

      <textarea
        className="textarea"
        rows={4}
        value={sample1}
        onChange={(e) => setSample1(e.target.value)}
        placeholder={isEn ? 'Paste your representative post or article #1 here (≥30 chars)…' : '在这里粘贴你的代表作 #1（公众号文章、小红书高赞笔记或口播稿均可，不少于 30 字）…'}
        style={{ marginBottom: 8 }}
      />

      {showSecond && (
        <textarea
          className="textarea"
          rows={3}
          value={sample2}
          onChange={(e) => setSample2(e.target.value)}
          placeholder={isEn ? 'Optional sample #2…' : '代表作 #2（可选，两篇对比提炼出的共同习惯更准）…'}
          style={{ marginBottom: 8 }}
        />
      )}

      <div className="row-between wrap" style={{ gap: 10 }}>
        <label className="small" style={{ display: 'flex', gap: 6, alignItems: 'center', cursor: 'pointer' }}>
          <input type="checkbox" checked={applyToCard} onChange={(e) => setApplyToCard(e.target.checked)} />
          <span>{isEn ? 'Also update Persona Card tone & taboos' : '同时将提炼出的语气与雷区同步到人设卡'}</span>
        </label>
        <button type="button" className="btn btn-sm btn-primary" disabled={busy} onClick={handleClone}>
          {busy ? (isEn ? 'Extracting DNA…' : '正在提炼文风 DNA…') : (isEn ? '🧬 Extract Style & Save Memories' : '🧬 一键提取文风并写入长期记忆')}
        </button>
      </div>

      {err && <div className="small" style={{ marginTop: 8, color: 'var(--red)' }}>{err}</div>}
      {result && (
        <div className="surface" style={{ marginTop: 10, padding: 12, borderRadius: 8 }}>
          {result.tone && (
            <div className="small" style={{ marginBottom: 6 }}>
              <b>✨ 识别文风语气：</b>{result.tone}
            </div>
          )}
          {result.learnedMemories && result.learnedMemories.length > 0 && (
            <div className="small">
              <b>🧠 已自动写入 {result.learnedMemories.length} 条长期偏好记忆：</b>
              <ul style={{ margin: '4px 0 0', paddingLeft: 18 }}>
                {result.learnedMemories.map((m, i) => (
                  <li key={i}>{m}</li>
                ))}
              </ul>
            </div>
          )}
        </div>
      )}
    </section>
  );
}
