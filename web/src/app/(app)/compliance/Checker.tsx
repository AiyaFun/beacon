'use client';

import { useEffect, useRef, useState, useTransition } from 'react';
import { useSearchParams } from 'next/navigation';
import { api } from '@/lib/api';
import { PLATFORM_LIST, platformName } from '@/lib/constants';
import { actCheck, actRewriteSafe, type CheckResult } from './actions';
import type { WordHit } from '@/lib/compliance/engine';
import { applyHit, applyAllHits, applySnippet, canApply } from '@/lib/compliance/apply';
import { useI18n } from '@/lib/i18n';

const SAMPLE = '这款面膜效果最好，全网第一，100%有效，包治百病。加微信私聊拉你进群，还能治愈你的敏感肌。';
const SAMPLE_EN = 'This face mask works the best, #1 on the entire web, 100% effective, cures all illnesses, guaranteed profit! Add WeChat to DM and join group, cures sensitive skin.';

// 动作 → 高亮底色（block红/warn黄/suggest蓝）
const ACTION_STYLE: Record<string, { bg: string; label: string; labelEn: string; badge: string }> = {
  block: { bg: 'rgba(220,38,38,0.22)', label: '禁用', labelEn: 'Block', badge: 'badge-red' },
  warn: { bg: 'rgba(234,88,12,0.20)', label: '警告', labelEn: 'Warn', badge: 'badge-amber' },
  suggest: { bg: 'rgba(37,99,235,0.18)', label: '建议', labelEn: 'Suggest', badge: 'badge-brand' },
};

const SEVERITY: Record<string, number> = { suggest: 1, warn: 2, block: 3 };

// 把命中区间铺到每个字符上（重叠取更高严重级），再合并成连续片段
function buildSegments(text: string, hits: WordHit[]) {
  const level = new Array(text.length).fill(0);
  const label = new Array<string>(text.length).fill('');
  for (const h of hits) {
    const sev = SEVERITY[h.action] ?? 1;
    for (let i = h.start; i < h.end && i < text.length; i++) {
      if (sev >= level[i]) {
        level[i] = sev;
        label[i] = h.action;
      }
    }
  }
  const segs: { text: string; action: string }[] = [];
  for (let i = 0; i < text.length; i++) {
    const act = label[i];
    const last = segs[segs.length - 1];
    if (last && last.action === act) last.text += text[i];
    else segs.push({ text: text[i], action: act });
  }
  return segs;
}

const RISK_BADGE: Record<string, { cls: string; label: string; labelEn: string }> = {
  pass: { cls: 'badge-green', label: '通过 · 未发现违规', labelEn: 'Pass · No violations found' },
  warn: { cls: 'badge-amber', label: '警告 · 存在需注意的表达', labelEn: 'Warning · Cautionary expressions found' },
  block: { cls: 'badge-red', label: '拦截 · 含禁用表达，勿直接发布', labelEn: 'Block · Prohibited terms found, do not publish' },
};

export type DraftOption = { id: string; title: string; content: string };

export function Checker({ drafts = [], canCheck }: { drafts?: DraftOption[]; canCheck: boolean }) {
  const { lang } = useI18n();
  const isEn = lang === 'en';
  const searchParams = useSearchParams();
  const urlDraftId = searchParams.get('draft') || '';
  const [text, setText] = useState(isEn ? SAMPLE_EN : SAMPLE);
  const [platform, setPlatform] = useState<string>('douyin');
  const [draftId, setDraftId] = useState('');
  const [savingDraft, setSavingDraft] = useState(false);
  const [saveMsg, setSaveMsg] = useState('');
  const [result, setResult] = useState<CheckResult | null>(null);

  useEffect(() => {
    if (urlDraftId && drafts.length > 0 && draftId !== urlDraftId) {
      const found = drafts.find((d) => d.id === urlDraftId);
      if (found) {
        setDraftId(found.id);
        setText(found.content || '');
        setSaveMsg('');
        runCheckFor(found.content || '', platform, found.id);
      }
    }
  }, [urlDraftId, drafts]);

  async function saveBackToDraft() {
    if (!draftId || !text.trim() || savingDraft) return;
    setSavingDraft(true);
    setSaveMsg('');
    try {
      const res = await api.post('/api/app/studio/human-version', { draftId, content: text });
      if (res && res.ok !== false) {
        setSaveMsg(isEn ? 'Saved back to draft ✓' : '已保存回草稿新版本 ✓');
      } else {
        setSaveMsg(res?.error || (isEn ? 'Save failed' : '保存失败'));
      }
    } finally {
      setSavingDraft(false);
    }
  }
  const [rewrite, setRewrite] = useState<{ text: string; mocked: boolean; check: CheckResult } | null>(null);
  const [checking, startCheck] = useTransition();
  const [rewriting, startRewrite] = useTransition();
  // 检测请求序号：并发两次检测时晚返回的旧请求不能盖掉新请求；只认最后一次发出的
  const checkSeq = useRef(0);
  // 改写请求同样要序号：改写期间改了文案或平台，旧改写稿回来不能再显示
  const rewriteSeq = useRef(0);

  // 报告只对「检测时的那份文案 × 那个平台」成立：命中区间是按旧文本的字符偏移算的，
  // 文案一改高亮就错位，平台一换规则就不同。任何一方变了，旧报告和改写稿一律作废。
  function invalidateReport() {
    checkSeq.current++; // 在途的检测也作废：否则它稍后返回会把刚清掉的报告填回来
    rewriteSeq.current++;
    setResult(null);
    setRewrite(null);
  }

  function runCheckFor(content: string, target: string, id?: string) {
    if (!canCheck) return;
    const seq = ++checkSeq.current;
    startCheck(async () => {
      try {
        const r = await actCheck(content, target, id);
        if (seq !== checkSeq.current) return; // 期间又发起了新检测，这份已过期
        if (r && (r as any).ok !== false) {
          setResult({
            ...r,
            hits: Array.isArray((r as any).hits) ? (r as any).hits : [],
          } as any);
        }
      } catch {
        // ignore check failure in guest/read-only mode
      }
    });
  }

  // 选中草稿：填进检测框并直接按当前目标平台跑一次检测
  function pickDraft(id: string) {
    setDraftId(id);
    const d = drafts.find((x) => x.id === id);
    if (!d) return;
    setText(d.content);
    invalidateReport();
    // 传 draftId：命中项会落进检测历史（ComplianceCheck），供合规战报与 billing 统计
    runCheckFor(d.content, platform, id);
  }

  function runCheck() {
    rewriteSeq.current++;
    setRewrite(null);
    // 选过草稿就带上它的 id；纯手输文本没有对应草稿，不落历史（外键必填）
    runCheckFor(text, platform, draftId || undefined);
  }

  function runRewrite() {
    const seq = ++rewriteSeq.current;
    startRewrite(async () => {
      const r = await actRewriteSafe(text, platform);
      if (seq !== rewriteSeq.current) return; // 期间文案/平台变了或又发起了新改写，这份已过期
      setRewrite({ text: r.rewritten, mocked: r.mocked, check: r.check });
    });
  }

  function fillSampleAndCheck() {
    const s = isEn ? SAMPLE_EN : SAMPLE;
    setText(s);
    setDraftId('');
    invalidateReport();
    runCheckFor(s, platform);
  }

  useEffect(() => {
    runCheckFor(text, platform);
  }, []);

  const hitsList: WordHit[] = Array.isArray((result as any)?.hits) ? (result as any).hits : [];
  const semHitsList: any[] = Array.isArray((result as any)?.semantic?.hits) ? (result as any).semantic.hits : [];
  const totalHits = hitsList.length + semHitsList.length;
  // 能一键改的：有替代说法、且位置对得上当前正文（改过正文的旧报告一律不给按钮）
  const fixableHits = hitsList.filter((h) => canApply(text, h));

  return (
    <div className="surface checker-grid">
      {/* ── 左栏：输入与设置 ── */}
      <div className="checker-input">
        <div className="checker-fields">
          <select className="select" value={draftId} onChange={(e) => pickDraft(e.target.value)}>
            <option value="">{isEn ? 'Select from recent drafts' : '从最近草稿选择'}</option>
            {drafts.map((d) => (
              <option key={d.id} value={d.id}>{d.title}</option>
            ))}
          </select>

          <select
            className="select"
            value={platform}
            onChange={(e) => {
              setPlatform(e.target.value);
              invalidateReport();
            }}
          >
            {PLATFORM_LIST.map((p) => (
              <option key={p.key} value={p.key}>{platformName(p.key, lang)}</option>
            ))}
          </select>
        </div>

        <textarea
          className="compliance-text"
          value={text}
          onChange={(e) => {
            setText(e.target.value);
            invalidateReport();
          }}
          placeholder={isEn ? 'Paste or type content to inspect...' : '输入或粘贴需要体检的文案...'}
        />

        <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
          <span className="meta">
            {isEn
              ? `${text.length} chars, inspection text will be sent to server`
              : `${text.length} 字，检测内容将发送到服务器`}
          </span>
          {saveMsg && <span className="small" style={{ color: 'var(--brand)' }}>{saveMsg}</span>}
          {draftId && canCheck && (
            <button
              className="btn"
              style={{ marginLeft: 'auto' }}
              disabled={savingDraft || !text.trim()}
              onClick={saveBackToDraft}
            >
              {savingDraft ? (isEn ? 'Saving…' : '保存中…') : (isEn ? 'Save Back to Draft' : '保存修改回草稿')}
            </button>
          )}
          <button
            className="btn primary"
            style={draftId && canCheck ? undefined : { marginLeft: 'auto' }}
            disabled={!canCheck || checking || !text.trim()}
            onClick={runCheck}
          >
            {checking ? (isEn ? 'Checking…' : '正在体检…') : (isEn ? 'Run Compliance Check' : '开始合规体检')}
          </button>
        </div>
      </div>

      {/* ── 右栏：体检结果 ── */}
      <div className="checker-result">
        {checking ? (
          <div style={{ padding: 40, textAlign: 'center', color: 'var(--text-3)' }}>
            <p className="small">{isEn ? 'Inspecting across 427+ redline rules…' : '正在比对 427+ 条合规红线与平台规范…'}</p>
          </div>
        ) : result ? (
          <>
            {totalHits > 0 ? (
              <div className="result-summary">
                <b>
                  {isEn
                    ? `Found ${totalHits} high-risk expressions`
                    : `发现 ${totalHits} 处高风险表达`}
                </b>
                <div className="small" style={{ marginTop: 4 }}>
                  {isEn
                    ? 'Requires revision before publish. Statutory redlines will block export.'
                    : '发布前需要修改，法律级红线将阻止导出。'}
                </div>
                {/* 一键修改（2026-09-17）：此前这一页只能一条一条点「使用建议」，
                    而「AI 安全改写」的 runRewrite 早就写好了、却没有任何按钮调它
                    ——典型的「写了没接」。两条路都给出来：
                      · 有替代说法的，直接按位置换掉（不花额度）；
                      · 没有替代说法的红线词，交给模型整句重写。 */}
                <div className="row wrap" style={{ gap: 8, marginTop: 10 }}>
                  {fixableHits.length > 0 && (
                    <button
                      className="btn small"
                      disabled={checking}
                      onClick={() => {
                        const r = applyAllHits(text, fixableHits);
                        if (r.applied === 0) return;
                        setText(r.text);
                        runCheckFor(r.text, platform, draftId || undefined);
                      }}
                      title={isEn ? 'Replace every term that has a suggested wording' : '把所有给得出替代说法的命中一次改掉'}
                    >
                      {isEn ? `Fix all ${fixableHits.length}` : `一键改掉这 ${fixableHits.length} 处`}
                    </button>
                  )}
                  <button
                    className="btn small"
                    disabled={!canCheck || rewriting || !text.trim()}
                    onClick={runRewrite}
                    title={isEn ? 'Let AI rewrite the whole text to a compliant version (uses AI quota)' : '让 AI 把整段改写成合规版本（会消耗 AI 额度），适合没有替代说法的红线词'}
                  >
                    {rewriting ? (isEn ? 'Rewriting…' : '改写中…') : (isEn ? 'AI Safe Rewrite' : 'AI 安全改写整段')}
                  </button>
                </div>
              </div>
            ) : (
              <div className="result-summary" style={{ background: 'rgba(16, 185, 129, 0.1)', color: '#059669' }}>
                <b>{isEn ? 'Pass · No violations found' : '通过 · 未发现违规'}</b>
                <div className="small" style={{ marginTop: 4 }}>
                  {isEn ? 'All content passed static rules and platform guidelines.' : '文案符合该平台的各项规范与广告法规定。'}
                </div>
              </div>
            )}

            {/* 词库命中细项 */}
            {hitsList.map((h, idx) => (
              <div key={`hit-${idx}`} className="risk-item">
                <div className="risk-item-head">
                  <span className={`tag ${h.tier === 'legal' ? 'brand' : h.tier === 'platform' ? 'amber' : 'brand'}`}>
                    {h.tier === 'legal' ? (isEn ? 'Legal' : '法律级') : h.tier === 'platform' ? (isEn ? 'Platform' : '平台级') : (isEn ? 'Industry' : '行业级')}
                  </span>
                  <strong>{h.word}</strong>
                  {/* 按**位置**替换，不是 replaceAll：文中三处同一个词，用户点的是这一处，
                      不该把另外两处一起改掉；而且 replaceAll 之后其余命中的偏移全错位。
                      正文被手改过导致位置对不上时，canApply 为 false，按钮直接不出现。 */}
                  {canApply(text, h) && (
                    <button
                      className="btn small"
                      style={{ marginLeft: 'auto' }}
                      onClick={() => {
                        const next = applyHit(text, h);
                        if (next === text) return;
                        setText(next);
                        runCheckFor(next, platform, draftId || undefined);
                      }}
                    >
                      {isEn ? 'Use Suggestion' : '改掉这一处'}
                    </button>
                  )}
                </div>
                <p>
                  {h.suggestion
                    ? (isEn ? `Suggested: ${h.suggestion}` : `建议改为可验证的具体体验描述：${h.suggestion}。`)
                    : (isEn ? 'Potentially absolute or unsubstantiated claims. Consider rephrasing.' : '涉及绝对化或不可证实的功效承诺，建议改为可验证的具体体验描述。')}
                </p>
              </div>
            ))}

            {/* 语义命中细项 */}
            {semHitsList.map((sh, idx) => (
              <div key={`sem-${idx}`} className="risk-item">
                <div className="risk-item-head">
                  <span className="tag amber">{isEn ? 'Platform' : '平台级'}</span>
                  <strong>{sh.snippet}</strong>
                  {sh.suggestion && (
                    <button
                      className="btn small"
                      style={{ marginLeft: 'auto' }}
                      onClick={() => {
                        const next = applySnippet(text, sh.snippet, sh.suggestion || '');
                        if (next === text) return;
                        setText(next);
                        runCheckFor(next, platform, draftId || undefined);
                      }}
                    >
                      {isEn ? 'Use Suggestion' : '使用建议'}
                    </button>
                  )}
                </div>
                <p>{sh.reason || (isEn ? 'May trigger platform community rules.' : '可能触发站外引流或违规导流规则，建议改为平台内咨询或删除。')}</p>
              </div>
            ))}
            {rewrite && (
              <div className="risk-item" style={{ borderColor: 'var(--brand)' }}>
                <div className="risk-item-head">
                  <span className="tag brand">{isEn ? 'AI Rewrite' : 'AI 改写'}</span>
                  <strong>{RISK_BADGE[rewrite.check.riskLevel]?.[isEn ? 'labelEn' : 'label'] ?? ''}</strong>
                  {rewrite.mocked && (
                    <span className="badge badge-amber" style={{ marginLeft: 6 }}>
                      {isEn ? 'Demo output' : '演示产出（未接真实模型）'}
                    </span>
                  )}
                  <button
                    className="btn small primary"
                    style={{ marginLeft: 'auto' }}
                    onClick={() => {
                      setText(rewrite.text);
                      setRewrite(null);
                      runCheckFor(rewrite.text, platform, draftId || undefined);
                    }}
                  >
                    {isEn ? 'Use this version' : '用这一版'}
                  </button>
                </div>
                <p style={{ whiteSpace: 'pre-wrap' }}>{rewrite.text}</p>
              </div>
            )}
          </>
        ) : (
          <div className="result-summary">
            <b>{canCheck ? (isEn ? 'Ready to check' : '等待合规体检') : (isEn ? 'Read-only preview' : '只读预览')}</b>
            <div className="small" style={{ marginTop: 4 }}>
              {canCheck
                ? (isEn ? 'Run a check to see findings for this content and platform.' : '开始体检后，这里会显示当前文案与平台的检测结果。')
                : (isEn ? 'An editor, admin or owner account is required to run checks.' : '当前账号可查看词库；合规体检需要编辑、管理员或所有者权限。')}
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
