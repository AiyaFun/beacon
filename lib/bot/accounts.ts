import { prisma } from '../db';
import { platformName } from '../constants';

// 「这条消息说的是哪个账号」——群里对话与体检共用的一处解析。
//
// 【为什么单独抽出来】工作区可以有多个创作者账号，而群里的人不会每句话都报账号名。
// 之前的入站收录直接取「第一个活跃账号」，多账号工作区里就会把选题记到别人名下——
// /data 全按 accountId 过滤，记错了页面上彻底看不见，且污染那个账号的基线。
// 所以这里的原则是：**能确定就用，确定不了就问，绝不猜**。

export type ResolvedAccount = { id: string; name: string; platform: string };

/**
 * 解析不出来时的 choices：这句「是哪个账号？」用一个账号名就能答上来。
 * 有它，调用方才能把问题挂进待答槽（lib/bot/conversation.ts），
 * 下一条消息回「开口鸭」就接得上——**问了就得记得自己问过**，否则那句回答会被当成新话题。
 * 只有「答得上来」的失败才带 choices：工作区一个号都没有时给了也没用。
 */
export type AccountAsk = { ok: false; message: string; choices?: ResolvedAccount[] };

export type AccountResolution =
  | { ok: true; account: ResolvedAccount; source: 'named' | 'bound' | 'only' }
  | AccountAsk;

export async function listActiveAccounts(workspaceId: string): Promise<ResolvedAccount[]> {
  return prisma.creatorAccount.findMany({
    where: { workspaceId, status: 'active' },
    orderBy: { createdAt: 'asc' },
    select: { id: true, name: true, platform: true },
  });
}

export function accountLine(a: ResolvedAccount): string {
  return `${a.name}（${platformName(a.platform)}）`;
}

/**
 * 解析目标账号。
 *   name 有值   → 按名字匹配（精确优先，其次包含）；匹配不到/匹配多个都如实回问。
 *   有群绑定    → 用绑定账号（绑定的号被删/停用则退回下一档，并在文案里说明）。
 *   只有一个号  → 用它。
 *   多个号未绑定 → 不猜，列出让用户 /账号 <名字> 绑定或 /分析 <名字> 指定。
 */
export async function resolveAccount(
  workspaceId: string,
  opts: { name?: string; boundId?: string | null } = {},
): Promise<AccountResolution> {
  const accounts = await listActiveAccounts(workspaceId);
  if (accounts.length === 0) {
    return { ok: false, message: '这个工作区还没有创作者账号。先去烽火台建一个账号，机器人才知道该把事情记到谁名下。' };
  }

  const name = (opts.name ?? '').trim();
  if (name) {
    const exact = accounts.filter((a) => a.name === name);
    const fuzzy = exact.length ? exact : accounts.filter((a) => a.name.includes(name) || name.includes(a.name));
    if (fuzzy.length === 1) return { ok: true, account: fuzzy[0], source: 'named' };
    if (fuzzy.length > 1) {
      return { ok: false, message: `「${name}」匹配到多个账号：${fuzzy.map(accountLine).join('、')}。请写全名。`, choices: fuzzy };
    }
    return { ok: false, message: `没找到叫「${name}」的账号。当前可选：${accounts.map(accountLine).join('、')}`, choices: accounts };
  }

  if (opts.boundId) {
    const bound = accounts.find((a) => a.id === opts.boundId);
    if (bound) return { ok: true, account: bound, source: 'bound' };
    // 绑定的号已被删或停用：继续往下走，但不能装作无事发生
  }

  if (accounts.length === 1) return { ok: true, account: accounts[0], source: 'only' };

  return {
    ok: false,
    // ⚠️ 这段文案**只说这里一定做得到的事**。原先写的是「或直接『/分析 名字』指定这一次」——
    // 可当时用户要的是采集/派任务，照着敲 /分析 干的是另一件事。下一步提示得由发问的那条路给
    // （见 lib/bot/pending.ts askAccount：它知道刚才那句话是什么，才敢说「回我账号名就接着办」）。
    message: [
      `这个工作区有 ${accounts.length} 个账号：${accounts.map(accountLine).join('、')}。`,
      '我不替你猜是哪个——发「/账号 名字」把本群固定到一个账号。',
    ].join('\n'),
    choices: accounts,
  };
}

/**
 * 这句话是不是在回答「是哪个账号」。**只认「去掉客套就剩一个账号名」**。
 *
 * 为什么卡这么死：群里「开口鸭的运营复盘」是一条选题，不是回答。判错的代价不对称——
 * 把回答当选题，用户再说一遍就是了；把选题当回答，他的灵感会被重放成一条命令去执行。
 * 所以先按原话全等匹配（账号名本身就带「用」「是」这类字时才不会被下面的剥壳弄丢），
 * 再退一步按剥掉客套的结果全等匹配；包含匹配一概不认。
 */
const ANSWER_PREFIX = /^(?:那?就?)?(?:用|选|切到|切换到|换成|是|要)?\s*(?:账号)?\s*[「『"“]?/;
const ANSWER_SUFFIX = /[」』"”]?\s*(?:这个|那个)?\s*(?:账号|号)?\s*(?:吧|呗|了|啊|谢谢)?[。.!！~\s]*$/;

export function matchAccountAnswer<T extends { name: string }>(choices: T[], text: string): T | null {
  const raw = text.trim();
  if (!raw || raw.length > 40) return null;
  // 「/账号 开口鸭」「/分析 开口鸭」也是在回答同一个问题——文案里就是这么教的
  const body = raw.replace(/^\/(账号|分析|体检)(?=\s|$)\s*/, '').trim();
  const stripped = body.replace(ANSWER_PREFIX, '').replace(ANSWER_SUFFIX, '').trim();
  for (const form of [body, stripped]) {
    if (!form) continue;
    const hit = choices.filter((c) => c.name.toLowerCase() === form.toLowerCase());
    if (hit.length === 1) return hit[0];
  }
  return null;
}
