-- 2026-09-20：BotConversation 加「待答槽」两列——机器人反问过什么，得记得自己问过。
--
-- 真机形状（微信 bot）：用户说「帮我采集小红书的数据」，机器人答「这个工作区有 2 个账号……
-- 我不替你猜是哪个」；用户回「开口鸭」，机器人把这三个字当成全新一句话收成了选题候选，
-- 还记到了另一个账号（aiyafun）名下。问完不记 = 用户的回答永远接不上。
--
-- pending = JSON {kind:'account', replay:'原话', choices:[{id,name}]}；null = 没在等谁回答。
ALTER TABLE beacon."BotConversation" ADD COLUMN IF NOT EXISTS "pending" TEXT;
ALTER TABLE beacon."BotConversation" ADD COLUMN IF NOT EXISTS "pendingAt" TIMESTAMP(3);
