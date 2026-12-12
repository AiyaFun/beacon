export type BotProvider = 'feishu' | 'dingtalk' | 'wecom' | 'telegram' | 'slack' | 'wechat' | 'wechat_kf' | 'wecom_aibot';

export const BOT_PROVIDERS: { key: BotProvider; name: string; supported: boolean; hint: string }[] = [
  { key: 'feishu', name: '飞书 / Lark', supported: true, hint: '自建应用（双向全能） / 群 Webhook（仅出站）' },
  { key: 'dingtalk', name: '钉钉', supported: true, hint: '群自定义机器人 Webhook（支持 HMAC 加签）' },
  { key: 'wecom', name: '企业微信', supported: true, hint: '群自定义机器人 Webhook（支持图文/Markdown）' },
  { key: 'wechat', name: '微信', supported: true, hint: '官方 iLink 机器人 · 扫码把你的微信绑上，直接对话（微信 ClawBot 同一套接口）' },
  { key: 'wechat_kf', name: '微信客服（企业微信）', supported: true, hint: '企业微信的微信客服通道 · 微信用户扫客服码对话（需企业微信）' },
  { key: 'wecom_aibot', name: '企微智能机器人', supported: true, hint: '企业微信「智能机器人」长连接 · 群里/私聊 @它对话，不用公网回调' },
  { key: 'telegram', name: 'Telegram', supported: true, hint: 'Bot API 推送（仅出站，暂不支持群内对话）' },
  { key: 'slack', name: 'Slack', supported: true, hint: 'Incoming Webhooks（仅出站，暂不支持群内对话）' },
];

export const REPLY_ONLY_PROVIDERS: ReadonlySet<string> = new Set(['wechat', 'wechat_kf', 'wecom_aibot']);
export function isReplyOnlyProvider(provider: string | null | undefined): boolean {
  return !!provider && REPLY_ONLY_PROVIDERS.has(provider);
}

export const EXTERNAL_PROVIDERS: ReadonlySet<string> = new Set(['wechat_kf']);
export function isExternalProvider(provider: string | null | undefined): boolean {
  return !!provider && EXTERNAL_PROVIDERS.has(provider);
}

export function botProviderName(key: string): string {
  return BOT_PROVIDERS.find((p) => p.key === key)?.name ?? key;
}

export type BotSecrets = {
  signSecret?: string;
  appSecret?: string;
  verificationToken?: string;
  encryptKey?: string;
  corpId?: string;
  agentId?: string;
  kfCursor?: string;
  openKfId?: string;
  ilinkBotToken?: string;
  ilinkBotId?: string;
  ilinkUserId?: string;
  ilinkBaseUrl?: string;
  ilinkCursor?: string;
  ilinkExpired?: boolean;
  boundMemberId?: string;
  ilinkContextToken?: string;
  aibotId?: string;
  aibotSecret?: string;
};

export type BotCommandKey = 'chat' | 'analyze' | 'clip' | 'topic' | 'crawl' | 'hot' | 'optimize' | 'account' | 'dispatch' | 'help';

export const BOT_COMMANDS: {
  key: BotCommandKey;
  name: string;
  trigger: string;
  desc: string;
  warn?: string;
}[] = [
  { key: 'chat', name: '群内对话', trigger: '@机器人 / /问', desc: '带账号人设与真实数据回答提问，多轮上下文', warn: '会消耗 AI 额度' },
  { key: 'analyze', name: '账号体检', trigger: '/分析', desc: '把账号近 30 天数据与诊断反馈发到群里', warn: '会把粉丝数、播放量发到群里' },
  { key: 'clip', name: '文章剪藏', trigger: '发链接/正文 / /存', desc: '抓取文章正文存档，出摘要、要点与「对本账号的用处」', warn: '会由服务器访问该链接并存下正文' },
  { key: 'topic', name: '收录选题', trigger: '直接发短文本 / /选题', desc: '把消息收录成选题候选（只进候选池，不发布）' },
  { key: 'crawl', name: '竞对监控', trigger: '发主页链接 / /采集', desc: '把竞对主页加入监控并试采一次' },
  { key: 'hot', name: '查热榜', trigger: '/热点', desc: '返回当前热榜 Top8' },
  { key: 'optimize', name: '记忆优化', trigger: '/优化', desc: '触发一次记忆学习优化并回小结' },
  { key: 'account', name: '切换账号', trigger: '/账号', desc: '查看/切换本群对应的创作者账号', warn: '会列出工作区里的账号名' },
  {
    key: 'dispatch',
    name: '派任务',
    trigger: '/派 · /执行 · /任务 · /终止',
    desc: '把一键任务卡或一句话目标派给 AI 执行器真去干（仅绑定了企业应用身份的成员可用）',
    warn: '会真实执行并消耗 AI 额度；默认开启，不想让这个群派活就取消勾选。只有绑定了身份的人能派，确认类操作（发布/定时/长期记忆）仍要到网页里点头，群里不能确认',
  },
];

export const TOGGLEABLE_COMMANDS = BOT_COMMANDS.filter((c) => c.key !== 'help');
export const DEFAULT_OFF_COMMANDS: readonly BotCommandKey[] = [];
export const EXTERNAL_DEFAULT_COMMANDS: readonly BotCommandKey[] = ['chat', 'clip', 'topic', 'hot'];

const COMMAND_KEYS = new Set<string>([...BOT_COMMANDS.map((c) => c.key), 'help']);

export function isCommandAllowed(cmd: BotCommandKey, allow: string[] | null | undefined): boolean {
  if (cmd === 'help') return true;
  if (!allow || allow.length === 0) return !DEFAULT_OFF_COMMANDS.includes(cmd);
  return allow.includes(cmd);
}

export function sanitizeAllowCommands(input: unknown): string[] {
  if (!Array.isArray(input)) return [];
  const picked = input.map(String).filter((k) => COMMAND_KEYS.has(k));
  return [...new Set(picked)];
}

export type PushEventType =
  | 'hot_ready'
  | 'daily_recommend'
  | 'compliance_alert'
  | 'learning_summary'
  | 'performance_alert'
  | 'review_ready'
  | 'plan_expiry'
  | 'agent_done';

export const PUSH_EVENTS: { key: PushEventType; name: string; desc: string }[] = [
  { key: 'daily_recommend', name: '每日选题推荐', desc: '每天推荐生成后，把今日 Top 选题推到群' },
  { key: 'hot_ready', name: '热点刷新', desc: '热榜聚类后推送新上榜的热点（最多 5 条，两小时内不重复推）' },
  { key: 'compliance_alert', name: '合规拦截告警', desc: '内容被合规红线拦截时即时告警' },
  { key: 'learning_summary', name: '学习小结', desc: '记忆优化后推送「本轮系统学到了什么」' },
  { key: 'performance_alert', name: '爆款/异常预警', desc: '发布后数据增速显著高于或低于你的基线时提醒' },
  { key: 'review_ready', name: 'AI 复盘就绪', desc: '单篇复盘或周度复盘生成后推送要点' },
  { key: 'plan_expiry', name: '到期与续费提醒', desc: '套餐/试用到期前 7、3、1 天与到期当天各提醒一次' },
  { key: 'agent_done', name: '定时智能体跑完', desc: '定时计划跑完后把结果推到群（失败与自动停用也推）' },
];

export type PushMessage =
  | { kind: 'text'; text: string }
  | { kind: 'card'; title: string; lines: string[]; link?: { text: string; url: string } };

export type InboundMessage = {
  provider: BotProvider;
  workspaceId: string;
  senderId?: string;
  text: string;
  messageId?: string;
  raw?: unknown;
};

export type SendResult = { ok: boolean; error?: string; messageId?: string };
