import { setPending, PENDING_REPLAY_MAX, type ChatKey } from './conversation';
import type { AccountAsk } from './accounts';

// 反问的收口（2026-09-20）。
//
// 【它修的是什么】真机截图：用户说「帮我采集小红书的数据」→ 机器人反问「是哪个账号」→
// 用户回「开口鸭」→ 机器人把这三个字当成一条全新的选题收录了，还记在另一个账号名下。
// 两处都错：**问完不记得自己问过**，以及**回执里的下一步与用户正在做的事无关**
//（当时提示的是「/分析 名字」，可他要的是采集）。
//
// 所以「因为不知道是哪个账号而停下来」这件事只能从这里出口：
//   ① 先把原话挂进待答槽，下一条消息答得上来就照原话重跑（router 的 replay）；
//   ② 挂上了才敢在文案里说「直接回我账号名」。挂不上（渠道没有会话标识）就只说
//      resolveAccount 那句永远成立的话——**承诺一件做不到的事比不提更糟**。

/** 反问现场：本会话 + 触发这次反问的那句原话。重放时重跑的就是 replay。 */
export type AskCtx = { key: ChatKey; replay: string };

/** 引用用户原话时的长度上限：回执开头那行不该比正文还长。 */
const QUOTE_CHARS = 24;

export function quoteSaid(text: string): string {
  const t = text.trim().replace(/\s+/g, ' ');
  return t.length > QUOTE_CHARS ? `${t.slice(0, QUOTE_CHARS)}…` : t;
}

/**
 * 「是哪个账号？」——把问题挂进待答槽，返回给用户的那段话。
 * 挂不上就原样返回 resolveAccount 的话（少一句承诺，不是少一条路：/账号 始终可用）。
 */
export async function askAccount(ask: AskCtx | null, r: AccountAsk): Promise<string> {
  const choices = r.choices ?? [];
  const replay = ask?.replay.trim() ?? '';
  if (!ask || !choices.length || !replay || replay.length > PENDING_REPLAY_MAX) return r.message;

  const stored = await setPending(ask.key, {
    kind: 'account',
    replay,
    choices: choices.map((c) => ({ id: c.id, name: c.name })),
  });
  if (!stored) return r.message;
  // 刻意不举例子指名某一个：上面刚把名字列全，再挑一个当「比如」会把人往那个号上带
  return `${r.message}\n或者直接回我一个账号名，我就按它接着办你刚才那句「${quoteSaid(replay)}」。`;
}
