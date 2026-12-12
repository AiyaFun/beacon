import { describe, it, expect, beforeEach, vi } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { prisma } from '@/lib/db';

// 反问要接得上（2026-09-20 真机截图，微信 bot）：
//
//   用户：帮我采集小红书的数据
//   机器人：（听懂为：派给 AI 执行器去做）这个工作区有 2 个账号：aiyafun（X）、开口鸭（小红书）。
//           我不替你猜是哪个——发「/账号 名字」…
//   用户：开口鸭
//   机器人：✅ 已收录成选题候选（账号：aiyafun）
//
// 一句回答同时踩了两个坑，这份用例逐条钉住：
//   ① **问完不记得自己问过**。「开口鸭」被当成一句全新的话，走意图识别收成了选题候选。
//      反问不挂待答槽，等于每次追问都必然答非所问。
//   ② **收录兜底会猜账号**。ingestTopic 原先在解析不出账号时取「第一个活跃账号」——
//      上一句刚说完「我不替你猜」，下一句就猜了，还猜错了。
//
// 判错的代价不对称，所以接答案的判据刻意卡死（只认「去掉客套就剩一个账号名」）：
// 把回答当新话题，用户再说一遍就是了；把新话题当回答，他那句话会被重放成一条命令去执行。

// 网关一律降级：classifyIntent 对 mocked/degraded 结果不信任，退回 ingest——
// 于是「开口鸭」这种短句的归宿是确定的（老行为=收录），用例不依赖真模型。
vi.mock('@/lib/llm/gateway', () => ({
  llmComplete: async () => ({ text: '', provider: 'mock', model: 'mock', mocked: true, promptTokens: 1, completionTokens: 1 }),
}));
vi.mock('@/lib/memory/core', () => ({ buildMemoryContext: async () => '' }));

const { handleInbound } = await import('@/lib/bot/router');
const { matchAccountAnswer } = await import('@/lib/bot/accounts');
const { settleAgentKicks } = await import('@/lib/agent/kick');

/** 截图里那个群：微信 bot、发送者是绑定了身份的成员 */
const CHAT = { provider: 'feishu', integrationId: 'bi1', chatId: 'oc_1', senderId: 'ou_alice', isGroup: true };

async function twoAccounts() {
  await prisma.creatorAccount.create({ data: { id: 'a-x', workspaceId: 'w1', name: 'aiyafun', platform: 'x', status: 'active' } });
  await prisma.creatorAccount.create({ data: { id: 'a-xhs', workspaceId: 'w1', name: '开口鸭', platform: 'xiaohongshu', status: 'active' } });
}

beforeEach(async () => {
  vi.restoreAllMocks();
  await prisma.agentStep.deleteMany();
  await prisma.agentRun.deleteMany();
  await prisma.tenant.deleteMany({});
  await prisma.tenant.create({ data: { id: 't1', name: 'T', plan: 'free' } });
  await prisma.workspace.create({ data: { id: 'w1', tenantId: 't1', name: 'W' } });
  await prisma.botIntegration.create({
    data: { id: 'bi1', workspaceId: 'w1', provider: 'feishu', label: 'B', inboundKey: 'cli_x', pushEvents: '[]', allowCommands: '[]' },
  });
  // 派任务的三道身份闸：OA 身份 → 在职成员 → 同租户 → 有创作权限
  await prisma.member.create({
    data: { id: 'm1', tenantId: 't1', name: '爱丽丝', role: 'editor', status: 'active', oaIdentity: 'feishu:ou_alice' },
  });
});

describe('① 截图复现：反问之后，那句回答必须接上原话', () => {
  it('🔒 「帮我采集小红书的数据」→ 反问；这一步绝不产生任何选题', async () => {
    await twoAccounts();
    const reply = await handleInbound('w1', '帮我采集小红书的数据', CHAT);

    expect(reply, '这句话该被听成派活').toContain('派给 AI 执行器');
    expect(reply).toContain('aiyafun');
    expect(reply).toContain('开口鸭');
    // 反问自己也是一条回执：得告诉他这次怎么答，而不是只留一条与当下无关的 /分析
    expect(reply, '问完要说清楚「回我一个名字就接着办」，否则用户不知道能直接答').toContain('直接回我一个账号名');
    expect(reply).toContain('帮我采集小红书的数据');
    expect(reply, '当时用户在派活，扯 /分析 是答非所问').not.toContain('/分析');
    expect(await prisma.topicIdea.count(), '还没问出账号就落库 = 记到猜出来的号名下').toBe(0);
  });

  it('🔒 回一句「开口鸭」→ 接着办原话，而不是把这三个字收成选题', async () => {
    await twoAccounts();
    await handleInbound('w1', '帮我采集小红书的数据', CHAT);
    const reply = await handleInbound('w1', '开口鸭', CHAT);
    await settleAgentKicks().catch(() => {});

    expect(reply, '得让用户看见它接的是哪句话').toContain('帮我采集小红书的数据');
    expect(reply, '回答被当成了新选题——这正是截图里的错').not.toContain('已收录成选题候选');
    expect(await prisma.topicIdea.count()).toBe(0);

    const run = await prisma.agentRun.findFirst();
    expect(run?.goal, '重放的是原话，不是那三个字').toBe('帮我采集小红书的数据');
    expect(run?.accountId, '派给了猜出来的号 = 截图里那条 aiyafun').toBe('a-xhs');
  });
});

describe('② 收录路径：多账号未绑定时不许猜，答上来再落库', () => {
  it('🔒 普通文本 → 先问是哪个账号，一条选题都不建', async () => {
    await twoAccounts();
    const reply = await handleInbound('w1', '露营装备测评', CHAT);
    expect(reply).toContain('我不替你猜是哪个');
    expect(await prisma.topicIdea.count(), '原先会静默收给「第一个活跃账号」').toBe(0);
  });

  it('🔒 回「开口鸭」→ 原话收到开口鸭名下（标题是原话，不是账号名）', async () => {
    await twoAccounts();
    await handleInbound('w1', '露营装备测评', CHAT);
    const reply = await handleInbound('w1', '开口鸭', CHAT);

    expect(reply).toContain('已收录成选题候选');
    const topics = await prisma.topicIdea.findMany();
    expect(topics).toHaveLength(1);
    expect(topics[0].title, '收的必须是原话').toBe('露营装备测评');
    expect(topics[0].accountId).toBe('a-xhs');
  });

  it('/选题 关键词 也走同一条路：先问，答上来再收', async () => {
    await twoAccounts();
    const ask = await handleInbound('w1', '/选题 秋季穿搭', CHAT);
    expect(ask).toContain('我不替你猜是哪个');
    expect(await prisma.topicIdea.count()).toBe(0);

    await handleInbound('w1', '开口鸭', CHAT);
    const t = await prisma.topicIdea.findFirst();
    expect(t?.title).toBe('秋季穿搭');
    expect(t?.accountId).toBe('a-xhs');
  });

  it('「/账号 开口鸭」（文案教的那句）：既把本群固定住，也接着办刚才那句', async () => {
    await twoAccounts();
    await handleInbound('w1', '露营装备测评', CHAT);
    const reply = await handleInbound('w1', '/账号 开口鸭', CHAT);

    expect(reply, '照文案做完还得自己把话再打一遍 = 白问一次').toContain('露营装备测评');
    expect(reply).toContain('已切到');
    const conv = await prisma.botConversation.findFirst({ where: { integrationId: 'bi1', chatId: 'oc_1' } });
    expect(conv?.accountId, '明说了要固定本群，就该真绑上').toBe('a-xhs');
    expect((await prisma.topicIdea.findFirst())?.accountId).toBe('a-xhs');
  });

  it('只回一个名字 = 只管这一次，不替他改本群配置（群是共享空间）', async () => {
    await twoAccounts();
    await handleInbound('w1', '露营装备测评', CHAT);
    const reply = await handleInbound('w1', '开口鸭', CHAT);

    const conv = await prisma.botConversation.findFirst({ where: { integrationId: 'bi1', chatId: 'oc_1' } });
    expect(conv?.accountId, '没让它固定就别固定').toBeNull();
    expect(reply, '得顺手告诉他怎么一次固定，否则每条内容都要答一遍').toContain('/账号 开口鸭');
  });
});

describe('③ 接答案的判据卡死：宁可不接，不可乱接', () => {
  it('🔒 「开口鸭的运营复盘」是选题不是回答——含账号名不等于在回答', async () => {
    await twoAccounts();
    await handleInbound('w1', '露营装备测评', CHAT);
    const reply = await handleInbound('w1', '开口鸭的运营复盘', CHAT);

    expect(reply, '把新选题当成回答 = 把他的灵感重放成一条命令').not.toContain('露营装备测评');
    expect(await prisma.topicIdea.count(), '它自己也还没问出账号，照样不许落库').toBe(0);
  });

  it('🔒 只等一条：中间插了句别的，再说「开口鸭」就不算回答了', async () => {
    await twoAccounts();
    await handleInbound('w1', '露营装备测评', CHAT);
    await handleInbound('w1', '在吗', CHAT);
    const reply = await handleInbound('w1', '开口鸭', CHAT);
    expect(reply).not.toContain('露营装备测评');
  });

  it('🔒 超时不接：隔了十分钟以上的一句「开口鸭」是新话题', async () => {
    await twoAccounts();
    await handleInbound('w1', '露营装备测评', CHAT);
    await prisma.botConversation.updateMany({
      where: { integrationId: 'bi1', chatId: 'oc_1' },
      data: { pendingAt: new Date(Date.now() - 11 * 60 * 1000) },
    });
    const reply = await handleInbound('w1', '开口鸭', CHAT);
    expect(reply).not.toContain('露营装备测评');
  });

  it('/重置 之后不再等上一轮的回答', async () => {
    await twoAccounts();
    await handleInbound('w1', '露营装备测评', CHAT);
    await handleInbound('w1', '/重置', CHAT);
    const reply = await handleInbound('w1', '开口鸭', CHAT);
    expect(reply).not.toContain('露营装备测评');
  });

  it('matchAccountAnswer：认客套、不认包含', () => {
    const choices = [{ id: 'a-x', name: 'aiyafun' }, { id: 'a-xhs', name: '开口鸭' }];
    for (const s of ['开口鸭', ' 开口鸭 ', '用开口鸭', '就用开口鸭吧', '是开口鸭', '账号开口鸭', '「开口鸭」', '/账号 开口鸭', '/分析 开口鸭', 'AIYAFUN']) {
      expect(matchAccountAnswer(choices, s), `应认作回答：${s}`).toBeTruthy();
    }
    for (const s of ['开口鸭的运营复盘', '开口鸭和 aiyafun 都要', '都行', '随便', '', '小红书', '帮我采集小红书的数据']) {
      expect(matchAccountAnswer(choices, s), `不该认作回答：${s}`).toBeNull();
    }
  });

  it('账号名本身带客套字（「用心生活」）也认得出来——剥壳不许把名字剥没了', () => {
    const choices = [{ id: 'a1', name: '用心生活' }, { id: 'a2', name: '开口鸭' }];
    expect(matchAccountAnswer(choices, '用心生活')?.id).toBe('a1');
  });
});

describe('④ 老行为一个字不变', () => {
  it('工作区只有一个账号：普通文本照旧直接收录，不多问一句', async () => {
    await prisma.creatorAccount.create({ data: { id: 'a1', workspaceId: 'w1', name: '测试号', platform: 'douyin', status: 'active' } });
    const reply = await handleInbound('w1', '露营装备测评', CHAT);
    expect(reply).toContain('已收录成选题候选');
    expect((await prisma.topicIdea.findFirst())?.accountId).toBe('a1');
  });

  it('本群已绑定账号：照旧直接收给它', async () => {
    await twoAccounts();
    await handleInbound('w1', '/账号 aiyafun', CHAT);
    const reply = await handleInbound('w1', '露营装备测评', CHAT);
    expect(reply).toContain('已收录成选题候选');
    expect((await prisma.topicIdea.findFirst())?.accountId).toBe('a-x');
  });

  it('没有会话标识的渠道（单测直调）：问不了就只问一句，不承诺接不住的事', async () => {
    await twoAccounts();
    const reply = await handleInbound('w1', '露营装备测评');
    expect(reply).toContain('我不替你猜是哪个');
    expect(reply, '存不下待答槽还说「直接回我账号名」= 承诺一件做不到的事').not.toContain('直接回我一个账号名');
    expect(await prisma.topicIdea.count()).toBe(0);
  });
});

describe('⑤ 两份 schema 与生产迁移都得有待答槽', () => {
  it('🔒 pending/pendingAt 在两份 schema 里都有（漏 postgres 那份 = 本地绿生产炸）', () => {
    for (const f of ['prisma/schema.prisma', 'prisma/schema.postgres.prisma']) {
      const seg = /model BotConversation \{[\s\S]*?\n\}/.exec(readFileSync(join(process.cwd(), f), 'utf8'))?.[0] ?? '';
      expect(seg, `${f} 的 BotConversation 少了 pending`).toContain('pending ');
      expect(seg, `${f} 的 BotConversation 少了 pendingAt`).toContain('pendingAt');
    }
    const sql = readFileSync(join(process.cwd(), 'prisma/postgres/61-bot-conversation-pending.sql'), 'utf8');
    expect(sql).toContain('"pending"');
    expect(sql).toContain('"pendingAt"');
  });
});
