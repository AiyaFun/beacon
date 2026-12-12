export type SenderStat = { id: string; name?: string; n: number; at: string };
export type ChatType = 'group' | 'p2p' | 'unknown';

export type BotChatRow = {
  chatId: string;
  chatType: ChatType;
  chatName: string | null;
  msgCount: number;
  lastMessageAt: string | null;
  accountName: string | null;
  senders: SenderStat[];
};

export function summarizeChats(chats: BotChatRow[]): { users: number; groups: number; p2p: number } {
  const users = new Set<string>();
  let groups = 0;
  let p2p = 0;
  for (const c of chats) {
    for (const s of c.senders) users.add(s.id);
    if (c.chatType === 'group') groups++;
    else if (c.chatType === 'p2p') p2p++;
  }
  return { users: users.size, groups, p2p };
}
