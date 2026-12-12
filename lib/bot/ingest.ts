import { prisma } from '../db';
import { parseCompetitorUrl } from '../competitor-url';
import { crawlOneCompetitor } from '../pipeline';
import { PLATFORMS, platformName } from '../constants';
import { log } from '../logger';
import { resolveAccount, type AccountAsk } from './accounts';

// 入站收录原语（需求④）：把 bot 消息里的链接/文本落成内容引擎的输入。
// 红线：只收录进「候选池」，绝不自动发布；生成走既有管线时仍全程过合规。
//
// 【收录到哪个账号：走 resolveAccount，不自己挑】（2026-09-20 改）
// 这里原本有个 pickTargetAccount：绑定的号取不到就退回「工作区第一个活跃账号」。
// 于是多账号工作区里，机器人上一句刚说完「我不替你猜是哪个」，下一句就把内容
// 记到了猜出来的那个号名下（真机：回「开口鸭」被收成了 aiyafun 的选题）。
// schema 里 BotConversation.accountId 的注释、accounts.ts 的文件头，写的都是「绝不替用户猜」——
// 是这个兜底在跟两处白纸黑字的承诺对着干。规则只留一份：accounts.resolveAccount。

// 从文本里抽第一个 URL
export function extractUrl(text: string): string | null {
  const m = text.match(/https?:\/\/[^\s，。、）)]+/);
  return m ? m[0] : null;
}

// 收录成选题候选（sourceType=manual：bot 注入等价人工加选题，UI 已能显示 manual）。
// 去重：同账号同标题已存在则不重复建，返回 existed。
export async function ingestTopic(
  workspaceId: string,
  title: string,
  opts?: { angle?: string; sourceRef?: string; accountId?: string | null },
): Promise<{ ok: boolean; existed?: boolean; error?: string; accountName?: string; ask?: AccountAsk }> {
  const r = await resolveAccount(workspaceId, { boundId: opts?.accountId });
  // 多账号又没绑定：不收录，把「是哪个账号」原样往上抛——调用方据此挂待答槽，
  // 用户回一个名字就照原话重收一遍。收错号比不收更糟：/data 与选题页全按 accountId 过滤，
  // 记到别人名下等于页面上彻底看不见，还污染那个号的基线。
  if (!r.ok) return { ok: false, error: r.message, ...(r.choices ? { ask: r } : {}) };
  const acct = r.account;

  const clean = title.trim().slice(0, 120);
  if (!clean) return { ok: false, error: '内容为空' };

  const dup = await prisma.topicIdea.findFirst({
    where: { accountId: acct.id, title: clean, state: { in: ['candidate', 'recommended'] } },
    select: { id: true },
  });
  if (dup) return { ok: true, existed: true, accountName: acct.name };

  await prisma.topicIdea.create({
    data: {
      accountId: acct.id,
      title: clean,
      angle: opts?.angle ?? '（bot 收录，待精排）',
      sourceType: 'manual',
      sourceRef: opts?.sourceRef ?? 'bot:feishu',
      state: 'candidate',
      mocked: false,
    },
  });
  return { ok: true, existed: false, accountName: acct.name };
}

// /采集 <竞对主页URL> → 解析平台+handle → 加入竞对监控（等价 actAddCompetitor，不走 session）。
export async function ingestCompetitor(
  workspaceId: string,
  url: string,
): Promise<{ ok: boolean; error?: string; name?: string; platform?: string; posts?: number; degraded?: boolean }> {
  const parsed = parseCompetitorUrl(url);
  if (!parsed) return { ok: false, error: '识别不出竞对主页链接（支持 B站空间/抖音用户/小红书用户页）' };
  if (!(parsed.platform in PLATFORMS)) return { ok: false, error: '平台不支持' };

  const competitor = await prisma.competitorAccount.upsert({
    where: { platform_handle: { platform: parsed.platform, handle: parsed.handle } },
    create: { platform: parsed.platform, handle: parsed.handle, name: parsed.handle },
    update: {},
  });
  await prisma.watchlistItem.upsert({
    where: { workspaceId_competitorId: { workspaceId, competitorId: competitor.id } },
    create: { workspaceId, competitorId: competitor.id },
    update: {},
  });

  let posts = 0;
  let degraded = false;
  try {
    const r = await crawlOneCompetitor(competitor.id, { workspaceId, channel: 'manual' });
    posts = r.posts;
    degraded = r.degraded;
  } catch (e) {
    degraded = true;
    log.warn('bot /采集 试采失败', { workspaceId, competitorId: competitor.id, err: e });
  }
  return { ok: true, name: competitor.name, platform: platformName(parsed.platform), posts, degraded };
}
