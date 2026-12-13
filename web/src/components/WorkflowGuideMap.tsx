'use client';

import React, { useState } from 'react';
import Link from 'next/link';
import { useI18n } from '@/lib/i18n';

export function openGlobalAIWithPrompt(prompt: string) {
  if (typeof window === 'undefined') return;
  window.dispatchEvent(new CustomEvent('beacon:open-ai', { detail: { prompt } }));
}

const STEPS = [
  {
    no: '01',
    titleZh: '找选题',
    titleEn: 'Discover',
    descZh: '聚合热点 + 竞对动态 + 灵感箱，选定高潜切入点',
    descEn: 'Trending + rivals + inbox',
    href: '/topics',
    actionZh: '去选题',
    promptZh: '帮我找今天的热点选题',
  },
  {
    no: '02',
    titleZh: 'AI 写稿',
    titleEn: 'Draft',
    descZh: '按账号人设与长期记忆出初稿，或直接导入本地文件',
    descEn: 'Draft with persona & memory',
    href: '/studio',
    actionZh: '去写稿',
    promptZh: '帮我写一篇小红书爆款干货',
  },
  {
    no: '03',
    titleZh: '防限流检测',
    titleEn: 'Compliance',
    descZh: '发布前过滤极限词、站外导流词与平台高危规则',
    descEn: 'Screen risky terms first',
    href: '/compliance',
    actionZh: '做检测',
    promptZh: '帮我检测文案会不会被小红书限流',
  },
  {
    no: '04',
    titleZh: '多平台一键发布',
    titleEn: 'Multi-Publish',
    descZh: '按平台改写差异化风格与标签 + 自动转换封面比例格式',
    descEn: 'Tailor style, tags & cover',
    href: '/publish',
    actionZh: '去发布',
    promptZh: '我要发布小红书和公众号',
  },
  {
    no: '05',
    titleZh: '数据复盘',
    titleEn: 'Analytics',
    descZh: '关联发布链接自动回流数据，AI 生成复盘反哺下一篇',
    descEn: 'Sync metrics & retro',
    href: '/data',
    actionZh: '看数据',
    promptZh: '',
  },
];

const QUICK_COMMANDS = [
  { labelZh: '🧰 爆款工具箱（标题PK / 拆解仿写 / 7天排期）', labelEn: '🧰 Viral Toolkit', prompt: '打开自媒体爆款工具箱' },
  { labelZh: '📕 我要发小红书', labelEn: 'Post to Xiaohongshu', prompt: '我要发布小红书' },
  { labelZh: '🚀 一键多平台分发', labelEn: 'Multi-Platform Publish', prompt: '我要一键多平台发布到小红书、公众号和抖音' },
  { labelZh: '🔥 找今天爆款选题', labelEn: 'Today Trending Topics', prompt: '帮我找今天的热点选题' },
  { labelZh: '🛡️ 文案防限流检测', labelEn: 'Compliance Check', prompt: '帮我检测文案会不会被小红书限流' },
];

export function WorkflowGuideMap({ compact = false, hideInput = false }: { compact?: boolean; hideInput?: boolean }) {
  const { lang } = useI18n();
  const isEn = lang === 'en';
  const [aiInput, setAiInput] = useState('');
  const [showFlow, setShowFlow] = useState(false);
  const [showSafety, setShowSafety] = useState(false);

  function submitAI(e?: React.FormEvent) {
    if (e) e.preventDefault();
    const q = aiInput.trim();
    if (!q) return;
    openGlobalAIWithPrompt(q);
    setAiInput('');
  }

  return (
    <section
      className="card feature-banner-card"
      style={{
        padding: compact ? 16 : 20,
      }}
    >
      {/* 顶部：一句话 AI 指挥入口（免手动翻设置） */}
      <div className="row-between wrap" style={{ gap: 10, marginBottom: 12 }}>
        <div>
          <div className="row" style={{ gap: 8, alignItems: 'center' }}>
            <span className="badge badge-brand">{isEn ? 'AI Guided Flow' : '✨ AI 全链路指挥'}</span>
            <h2 style={{ margin: 0, fontSize: 16 }}>
              {isEn ? 'Tell AI what you want — no manual setup needed' : '说一句话，AI 弹出交互卡片带你一步步完成'}
            </h2>
          </div>
          <p className="small muted" style={{ margin: '4px 0 0' }}>
            {isEn
              ? 'Type a goal like "Publish to Xiaohongshu" to generate tailored copy, tags, compliance check, and safe publish tasks right away.'
              : '无需层层找菜单或反复配置：直接说「我要发小红书」「帮我查限流」「配插件」，AI 弹出步骤卡片一步步带你走完。'}
          </p>
        </div>
        <div className="row wrap" style={{ gap: 6 }}>
          <button
            type="button"
            className={`btn btn-sm ${showFlow ? 'btn-primary' : ''}`}
            onClick={() => setShowFlow((v) => !v)}
          >
            {showFlow
              ? (isEn ? 'Hide Workflow Map' : '收起全链路图')
              : (isEn ? '🗺️ 5-Step Flow' : '🗺️ 全链路引导图')}
          </button>
          <button
            type="button"
            className={`btn btn-sm ${showSafety ? 'btn-primary' : ''}`}
            onClick={() => setShowSafety((v) => !v)}
          >
            {showSafety
              ? (isEn ? 'Hide Safety Guide' : '收起防封指南')
              : (isEn ? '🛡️ Safety Guide' : '🛡️ 防封与插件指南')}
          </button>
        </div>
      </div>

      {/* 对话式快捷输入框 + 场景胶囊 */}
      {!hideInput && (
        <form onSubmit={submitAI} className="row wrap" style={{ gap: 8, marginBottom: 10 }}>
          <input
            className="input"
            value={aiInput}
            onChange={(e) => setAiInput(e.target.value)}
            placeholder={
              isEn
                ? 'e.g., "Publish a Xiaohongshu post about AI productivity tools"…'
                : '试试输入：「我要发小红书，主题是普通人用 AI 提效的 3 个方法」…'
            }
            style={{ flex: 1, minWidth: 220 }}
          />
          <button type="submit" className="btn btn-primary" disabled={!aiInput.trim()}>
            {isEn ? 'Launch AI Card →' : '唤起 AI 引导卡 →'}
          </button>
        </form>
      )}

      <div className="row wrap" style={{ gap: 6, marginBottom: showFlow || showSafety ? 12 : 0 }}>
        {QUICK_COMMANDS.map((cmd) => (
          <button
            key={cmd.prompt}
            type="button"
            className="btn btn-sm pill-btn"
            onClick={() => openGlobalAIWithPrompt(cmd.prompt)}
          >
            {isEn ? cmd.labelEn : cmd.labelZh}
          </button>
        ))}
      </div>

      {/* 极简一行链路条（未展开详细卡片时保持低认知负担） */}
      {!showFlow && (
        <div className="row wrap small muted" style={{ gap: 6, marginTop: 10, paddingTop: 8, borderTop: '1px solid var(--border)' }}>
          {STEPS.map((st, idx) => (
            <React.Fragment key={st.no}>
              <Link href={st.href} style={{ color: 'var(--text-1)', fontWeight: 500, textDecoration: 'none' }}>
                <span style={{ color: 'var(--brand)', fontWeight: 700 }}>{st.no}</span> {isEn ? st.titleEn : st.titleZh}
              </Link>
              {idx < STEPS.length - 1 && <span aria-hidden="true">→</span>}
            </React.Fragment>
          ))}
        </div>
      )}

      {/* 展开版：5 步全链路可视化引导图 */}
      {showFlow && (
      <div className="guide-step-grid">
        {STEPS.map((st, idx) => (
          <div
            key={st.no}
            className="guide-step-card"
          >
            <div>
              <div className="row-between" style={{ marginBottom: 4 }}>
                <span className="badge badge-brand" style={{ fontWeight: 700, fontSize: 11 }}>
                  STEP {st.no}
                </span>
                {idx < STEPS.length - 1 && (
                  <span className="small muted" aria-hidden="true">→</span>
                )}
              </div>
              <div style={{ fontWeight: 700, fontSize: 13.5, marginBottom: 4 }}>
                {isEn ? st.titleEn : st.titleZh}
              </div>
              <div className="small muted" style={{ lineHeight: 1.45, fontSize: 12 }}>
                {isEn ? st.descEn : st.descZh}
              </div>
            </div>
            <div className="row" style={{ gap: 6 }}>
              <Link href={st.href} className="btn btn-sm" style={{ flex: 1, textAlign: 'center', fontSize: 12 }}>
                {isEn ? st.titleEn : st.actionZh}
              </Link>
              {st.promptZh && (
                <button
                  type="button"
                  className="btn btn-sm btn-ghost"
                  style={{ fontSize: 11.5, padding: '2px 7px' }}
                  title={isEn ? 'Let AI guide this step' : '让 AI 卡片带你走这步'}
                  onClick={() => openGlobalAIWithPrompt(st.promptZh)}
                >
                  AI
                </button>
              )}
            </div>
          </div>
        ))}
      </div>
      )}

      {/* 小红书/多平台账号防封与浏览器插件安全使用指南 */}
      {showSafety && (
        <div
          className="surface"
          style={{
            marginTop: 14,
            padding: 14,
            borderRadius: 10,
            border: '1px solid var(--border)',
          }}
        >
          <div className="row-between wrap" style={{ gap: 8, marginBottom: 10 }}>
            <strong style={{ fontSize: 13.5 }}>
              {isEn
                ? '🛡️ How We Keep Your Xiaohongshu & Creator Accounts Safe'
                : '🛡️ 为什么合规安全：小红书/多平台防风控与插件使用 4 条守则'}
            </strong>
            <Link href="/extension" className="btn btn-sm btn-primary">
              {isEn ? 'Download & Install Extension →' : '下载与安装采集助手 →'}
            </Link>
          </div>
          <div className="grid grid-2" style={{ gap: 10, fontSize: 12.5 }}>
            <div className="safety-rule-box">
              <strong>1. 人机协同，绝不代点「发布」</strong>
              <p className="small muted" style={{ margin: '4px 0 0', lineHeight: 1.5 }}>
                浏览器插件仅在你自己已登录的创作者后台页面帮忙填入标题、正文与标签，<b>不自动触发提交发布、不做无人值守后台群发</b>；最终由你核对封面与内容后亲自点击发布。
              </p>
            </div>
            <div className="safety-rule-box">
              <strong>2. 原创差异化改写，规避搬运查重</strong>
              <p className="small muted" style={{ margin: '4px 0 0', lineHeight: 1.5 }}>
                多平台发布工作台会按各平台语境自动重写标题、正文结构、封面比例（如小红书 3:4、公众号 2.35:1）与专属标签，避免全网一字不差同步触发低质搬运判定。
              </p>
            </div>
            <div className="safety-rule-box">
              <strong>3. 发布前合规先检，远离限流词</strong>
              <p className="small muted" style={{ margin: '4px 0 0', lineHeight: 1.5 }}>
                小红书/抖音对站外导流词（如微信号/加V）、医疗夸大词、绝对化用语最敏感。建议每篇发前在卡片或合规页一键筛查并替换。
              </p>
            </div>
            <div className="safety-rule-box">
              <strong>4. 浏览器插件 3 步安全上手</strong>
              <p className="small muted" style={{ margin: '4px 0 0', lineHeight: 1.5 }}>
                ① 在「采集助手」页下载离线包并解压 → ② Chrome 打开 <code>chrome://extensions</code> 开启开发者模式加载 → ③ 粘贴采集令牌即可按需单任务协作，用完随时暂停。
              </p>
            </div>
          </div>
        </div>
      )}
    </section>
  );
}
