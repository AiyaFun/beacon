'use client';

import React, { useState, useEffect } from 'react';
import Link from 'next/link';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { useRefreshVersion } from '@/lib/compat/next-navigation';
import { Card, Stat, Empty } from '@/components/ui';
import { Icon } from '@/components/icons';
import { HubHeader } from '@/components/HubHeader';
import { SettingsTabs } from '@/components/SettingsTabs';
import { LLM_FUNCTIONS, type LlmFunction, looksNonChatModel } from '@/lib/constants';
import { parseJson } from '@/lib/json';
import { ProviderForm } from '../app/(app)/settings/ProviderForm';
import { ProviderRow } from '../app/(app)/settings/ProviderRow';
import { FunctionRouting } from '../app/(app)/settings/FunctionRouting';
import { IngestTokenCard } from '../app/(app)/settings/IngestTokenCard';
import { PublishChannelCard, type CredView } from '../app/(app)/settings/PublishChannelCard';
import { CheckAllCard } from '../app/(app)/settings/keys/CheckAllCard';

const VENDOR_LABEL: Record<string, { zh: string; en: string }> = {
  deepseek: { zh: 'DeepSeek', en: 'DeepSeek' },
  qwen: { zh: '通义千问', en: 'Tongyi Qwen' },
  kimi: { zh: 'Kimi', en: 'Kimi' },
  glm: { zh: '智谱 GLM', en: 'Zhipu GLM' },
  hunyuan: { zh: '腾讯混元', en: 'Tencent Hunyuan' },
  doubao: { zh: '字节豆包', en: 'ByteDance Doubao' },
  baichuan: { zh: '百川智能', en: 'Baichuan' },
  minimax: { zh: 'MiniMax', en: 'MiniMax' },
  yi: { zh: '零一万物', en: '01.AI' },
  spark: { zh: '讯飞星火', en: 'iFlytek Spark' },
  stepfun: { zh: '阶跃星辰', en: 'StepFun' },
  sensenova: { zh: '商汤日日新', en: 'SenseNova' },
  openai: { zh: 'OpenAI', en: 'OpenAI' },
  claude: { zh: 'Claude', en: 'Claude' },
  gemini: { zh: 'Gemini', en: 'Gemini' },
  groq: { zh: 'Groq', en: 'Groq' },
  mistral: { zh: 'Mistral AI', en: 'Mistral AI' },
  perplexity: { zh: 'Perplexity', en: 'Perplexity' },
  together: { zh: 'Together AI', en: 'Together AI' },
  deepinfra: { zh: 'DeepInfra', en: 'DeepInfra' },
  custom: { zh: '自定义', en: 'Custom' },
  chatgpt: { zh: 'ChatGPT 订阅', en: 'ChatGPT subscription' },
};

const STATUS_META: Record<string, { dot: string; textZh: string; textEn: string }> = {
  ok: { dot: 'dot-green', textZh: '连通正常', textEn: 'Connected' },
  failed: { dot: 'dot-red', textZh: '连通失败', textEn: 'Failed' },
  untested: { dot: 'dot-amber', textZh: '未测试', textEn: 'Untested' },
};

const FN_META: Record<LlmFunction, { name: string; nameEn: string; tier: string; tierEn: string; desc: string; descEn: string; overridable: boolean }> = {
  scoring: { name: '选题打分', nameEn: 'Topic Scoring', tier: '便宜小模型', tierEn: 'Cost-Effective Small Model', desc: '高频调用，用便宜模型控成本；要求支持 JSON 输出', descEn: 'High-frequency calls, cost-effective; requires JSON output support', overridable: true },
  generation: { name: '内容生成', nameEn: 'Content Generation', tier: '强模型', tierEn: 'Flagship Model', desc: '各平台变体生成，质量优先，用旗舰模型', descEn: 'Platform-specific variations, quality prioritized', overridable: true },
  advisor: { name: '智囊团会诊', nameEn: 'Advisor Council', tier: '强模型', tierEn: 'Flagship Model', desc: '12 人物多视角推理，低频高价值', descEn: '12-persona multi-angle reasoning, high value', overridable: true },
  compliance: { name: '合规复检', nameEn: 'Compliance Re-check', tier: '跟随生成', tierEn: 'Follows Generation', desc: '并入生成调用；出口过滤始终由平台侧执行', descEn: 'Merged into generation; outbound filtering enforced by platform', overridable: false },
  chat: { name: 'AI 助手对话', nameEn: 'AI Assistant Chat', tier: '中档模型', tierEn: 'Mid-Tier Model', desc: '交互式问答；执行模式不单独配的话也走这条', descEn: 'Interactive Q&A; execution mode defaults to this if unassigned', overridable: true },
  diagnosis: { name: '算法教练诊断/优化', nameEn: 'Algorithm Coach Diagnosis', tier: '中档模型', tierEn: 'Mid-Tier Model', desc: '创作工坊实时诊断的 LLM 优化与教练点评', descEn: 'Real-time studio diagnostics & coach reviews', overridable: true },
  video: { name: '视频理解', nameEn: 'Video Understanding', tier: '仅火山方舟', tierEn: 'Volcengine Ark Only', desc: '视频拆解只走你自己的豆包渠道（平台不垫付：一次视频抵几十次文本）', descEn: 'Video breakdown uses your Doubao channel (platform does not advance costs)', overridable: true },
  image: { name: '封面生图', nameEn: 'Cover Image Gen', tier: '火山方舟即梦', tierEn: 'Volcengine Jimeng', desc: 'AI 封面与正文配图走即梦，自动复用你的任一豆包渠道的 Key，无需单独配置', descEn: 'AI covers and post images use Jimeng, auto-reusing any Doubao channel key', overridable: true },
  agent: { name: '执行模式（任务台派活）', nameEn: 'Agent Mode (Task Dispatch)', tier: '会用工具的模型', tierEn: 'Tool-Use Model', desc: '不配就跟随「AI 助手对话」。派活时它要连续调用工具，模型对 function calling 的支持越稳越好', descEn: 'Defaults to AI Assistant Chat. Requires solid function calling support for sequential tool use', overridable: true },
};

export default function SettingsKeysView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';
  const refreshVersion = useRefreshVersion();

  const [data, setData] = useState<any>(null);
  const [error, setError] = useState('');

  useEffect(() => {
    let cancelled = false;
    api
      .get('/api/app/settings/keys')
      .then((res) => {
        if (!cancelled && res && res.ok !== false) {
          setData(res);
          setError('');
        }
      })
      .catch((err: any) => {
        if (!cancelled) setError(err?.message || '加载密钥与渠道失败');
      });
    return () => {
      cancelled = true;
    };
  }, [refreshVersion]);

  const providers: any[] = Array.isArray(data?.providers) ? data.providers : [];
  const canManage = data?.canManage !== false;

  const activeTokens = Array.isArray(data?.ingest?.active)
    ? data.ingest.active
    : Array.isArray(data?.ingestTokens)
      ? data.ingestTokens
      : [];
  const revokedTokens = Array.isArray(data?.ingest?.revoked) ? data.ingest.revoked : [];
  const legacyToken = data?.ingest?.legacyToken || null;

  const wxCred: CredView = data?.publishCreds?.wechat || null;
  const wbCred: CredView = data?.publishCreds?.weibo || null;

  const okCount =
    data?.stats?.okCount ??
    providers.filter((p) => p.status === 'ok' && !looksNonChatModel(p.model || '')).length;
  const arkReady =
    data?.stats?.arkReady ?? providers.some((p) => p.vendor === 'doubao');
  const botActive = Number(data?.stats?.botActive ?? 0);
  const botTotal = Number(data?.stats?.botTotal ?? 0);

  const routedProviderId = (fn: LlmFunction): string => {
    for (const p of providers) {
      const rMap =
        typeof p.routing === 'object' && p.routing !== null
          ? p.routing
          : parseJson<Record<string, string>>(p.routing, {});
      if (rMap[fn] === p.id) return p.id;
    }
    return '';
  };

  const routableProviders = providers.map((p) => ({
    id: p.id,
    label: p.label,
    vendor: p.vendor,
    status: p.status || 'untested',
  }));

  return (
    <div className="page-shell">
      <HubHeader
        title={isEn ? 'Settings' : '系统设置'}
        hint={
          isEn
            ? 'Model keys, image generation, publishing channels, ingest tokens & bots — all credentials in one place'
            : '模型 Key、按功能路由、发布通道、插件采集令牌与机器人接入——所有凭据统一管理'
        }
        tabs={<SettingsTabs active="keys" inline />}
      />

      {error && <div className="banner error">{error}</div>}

      <div className="grid-stats">
        <Stat
          label={isEn ? 'Model Channels' : '模型渠道'}
          value={providers.length}
          foot={isEn ? `${okCount} operational` : `${okCount} 条连通正常`}
        />
        <Stat
          label={isEn ? 'Image Gen' : '生图能力'}
          value={arkReady ? (isEn ? 'Ready' : '已就绪') : (isEn ? 'Unconfigured' : '未配')}
          foot={arkReady ? (isEn ? 'Reusing Volcengine Ark Key' : '复用你的方舟 Key') : (isEn ? 'Requires Volcengine Ark channel' : '需要一条火山方舟渠道')}
        />
        <Stat
          label={isEn ? 'Publishing Channels' : '发布通道'}
          value={[wxCred && (isEn ? 'WeChat OA' : '公众号'), wbCred && (isEn ? 'Weibo' : '微博')].filter(Boolean).join(' · ') || (isEn ? 'Unconfigured' : '未配')}
          foot={isEn ? 'WeChat OA drafts · Weibo direct posting' : '公众号写草稿箱 · 微博直接发出'}
        />
        <Stat
          label={isEn ? 'Bots' : '机器人'}
          value={botActive}
          foot={isEn ? `${botTotal} in Channels` : `共 ${botTotal} 个 · 去「消息渠道」配置`}
          href="/notifications"
        />
      </div>

      <CheckAllCard readOnly={!canManage} />

      <Card
        title={isEn ? 'Model Channels (BYOK)' : '模型渠道（BYOK）'}
        sub={isEn ? 'Encrypted storage · Write-only · Bring your own AI keys, platform only charges tooling fee' : '加密存储 · 只写不读 · 用你自己的 AI 账号，支持按功能指定不同模型'}
        action={<span className="badge badge-brand"><Icon.cpu size={13} /> {isEn ? 'OpenAI Compatible' : 'OpenAI 兼容协议'}</span>}
      >
        {providers.length === 0 ? (
          <Empty icon="🔌" text={isEn ? 'No model channels configured yet. Use the form below to add your first API key.' : '还没有配置模型渠道，用下方表单添加你的第一把 Key'} />
        ) : (
          <div className="stack" style={{ gap: 12, marginBottom: 18 }}>
            {providers.map((p) => {
              const nonChat = looksNonChatModel(p.model || '');
              const st = p.status === 'ok' && nonChat
                ? { dot: 'dot-amber', text: isEn ? 'Verified upon gen' : '出图时验证' }
                : {
                    dot: (STATUS_META[p.status] ?? STATUS_META.untested).dot,
                    text: isEn ? (STATUS_META[p.status] ?? STATUS_META.untested).textEn : (STATUS_META[p.status] ?? STATUS_META.untested).textZh,
                  };
              const vendorInfo = VENDOR_LABEL[p.vendor];
              const vendorName = vendorInfo ? (isEn ? vendorInfo.en : vendorInfo.zh) : p.vendor;
              return (
                <div key={p.id} className="card" style={{ padding: 14, boxShadow: 'none', background: 'var(--surface-2)' }}>
                  <div className="row-between wrap" style={{ gap: 10 }}>
                    <div className="row wrap" style={{ gap: 8, alignItems: 'center' }}>
                      <b>{p.label}</b>
                      <span className="badge badge-gray">{vendorName}</span>
                      {p.region === 'overseas'
                        ? <span className="badge badge-amber">{isEn ? 'Overseas · Enterprise Only' : '海外·限企业版'}</span>
                        : <span className="badge badge-green">{isEn ? 'China ICP Registered' : '国内已备案'}</span>}
                      {p.isDefault && <span className="badge badge-brand">{isEn ? 'Default' : '默认'}</span>}
                      <span className="row" style={{ gap: 5, alignItems: 'center' }}>
                        <span className={`dot ${st.dot}`} />
                        <span className="small muted">{st.text}</span>
                      </span>
                    </div>
                  </div>
                  <div className="wrap small muted mono" style={{ gap: 14, margin: '8px 0 10px' }}>
                    <span>{isEn ? 'Model' : '模型'} {p.model}</span>
                    {p.maskedKey && <span>Key {p.maskedKey}</span>}
                    {p.baseUrl && <span>{p.baseUrl}</span>}
                  </div>
                  {canManage && <ProviderRow id={p.id} isDefault={Boolean(p.isDefault)} />}
                </div>
              );
            })}
          </div>
        )}

        {canManage && (
          <>
            <div className="divider" />
            <div className="card-title" style={{ margin: '4px 0 12px' }}>
              {isEn ? 'Add Channel' : '添加渠道'} <span className="card-sub">{isEn ? 'Select from whitelisted providers' : '从白名单供应商选择'}</span>
            </div>
            <ProviderForm />
          </>
        )}

        <div className="divider" style={{ margin: '18px 0 12px' }} />
        <div className="card-title" style={{ marginBottom: 6 }}>
          {isEn ? 'Function Routing' : '按功能路由'} <span className="card-sub">{isEn ? 'Use cheaper models for scoring, stronger models for drafting; unassigned defaults to primary' : '打分用便宜的，写稿用好的；未指定的走默认渠道'}</span>
        </div>
        <div className="stack" style={{ gap: 8 }}>
          {LLM_FUNCTIONS.map((fn) => {
            const m = FN_META[fn];
            return (
              <div key={fn} className="row-between wrap" style={{ gap: 8, padding: '8px 0', borderTop: '1px solid var(--border)' }}>
                <div style={{ flex: 1, minWidth: 180 }}>
                  <div className="row" style={{ gap: 6, alignItems: 'center' }}>
                    <b className="small">{isEn ? m.nameEn : m.name}</b>
                    <span className="badge badge-gray">{isEn ? m.tierEn : m.tier}</span>
                    {!m.overridable && <span className="badge badge-amber">{isEn ? 'Non-overridable' : '不可覆盖'}</span>}
                  </div>
                  <div className="small muted" style={{ marginTop: 3 }}>{isEn ? m.descEn : m.desc}</div>
                </div>
                {m.overridable ? (
                  <FunctionRouting
                    fn={fn}
                    current={routedProviderId(fn)}
                    providers={routableProviders}
                    doubaoOnly={fn === 'image' || fn === 'video'}
                  />
                ) : (
                  <span className="small mono muted">{isEn ? 'Follows generation' : '跟随生成'}</span>
                )}
              </div>
            );
          })}
        </div>
      </Card>

      <PublishChannelCard wechat={wxCred} weibo={wbCred} readOnly={!canManage} />

      <Card
        title={isEn ? 'Extension Ingest Tokens' : '插件采集令牌'}
        sub={isEn ? 'Used by browser extension to push data · Grants write-only access to this workspace' : '浏览器插件用它回传数据 · 一枚令牌只授权「写入本工作区」这一件事'}
      >
        <p className="small muted" style={{ marginBottom: 12, lineHeight: 1.7 }}>
          {isEn ? (
            <>
              <Link href="/extension" style={{ color: 'var(--brand)', fontWeight: 600 }}>Download & install "Beacon Ingest Assistant" →</Link>
              {' '}(Chrome / Edge / 360 / Brave), and enter the token below in extension settings.
              It is also used for one-click publishing and diagnostic reporting.
            </>
          ) : (
            <>
              <Link href="/extension" style={{ color: 'var(--brand)', fontWeight: 600 }}>下载并安装「烽火台采集助手」→</Link>
              （Chrome / Edge / 360 / Brave），把下方令牌填进插件设置。
              它也是「一键发布」把内容交给插件、以及插件上报解析失效样本用的同一枚令牌。
            </>
          )}
        </p>
        <IngestTokenCard active={activeTokens} revoked={revokedTokens} legacyToken={legacyToken} />
      </Card>

      <Card
        title={isEn ? 'Bot & Notification Channels' : '消息机器人与渠道'}
        sub={isEn ? 'Feishu / DingTalk / WeCom / WeChat push notifications and ChatOps' : '飞书 / 钉钉 / 企微 / 微信出站推送与群聊交互'}
        action={
          <Link href="/notifications" className="btn btn-sm btn-primary">
            <Icon.chat size={13} /> {isEn ? 'Manage in Notification Channels →' : '前往「消息渠道」管理 →'}
          </Link>
        }
      >
        <p className="small muted" style={{ margin: 0, lineHeight: 1.8 }}>
          {isEn ? (
            <>
              Bot credentials, group Webhook URLs, push schedules, and inbound ChatOps commands are centrally managed in{' '}
              <Link href="/notifications" style={{ color: 'var(--brand)', fontWeight: 600 }}>Notification Channels →</Link>.
            </>
          ) : (
            <>
              机器人的群 Webhook、自建应用凭据、推送事件与群指令已全部归拢至{' '}
              <Link href="/notifications" style={{ color: 'var(--brand)', fontWeight: 600 }}>消息渠道 →</Link>
              统一管理与配置，避免多处维护造成状态混淆。
            </>
          )}
        </p>
      </Card>
    </div>
  );
}
