-- 云磁统一账号中心（accountID）身份列 —— 2026-10-20 新增。
--
-- 规范依据：公司规范（@/Volumes/aiyafun/account/docs/公司规范.md）第 1 节「账号域」与第 2 节。
-- 烽火台 Member 表与平台统一账号建立映射，存入 accountId（平台 uid），全局唯一。
-- 幂等执行：IF NOT EXISTS。

SET search_path TO beacon, extensions, public;

ALTER TABLE "Member" ADD COLUMN IF NOT EXISTS "accountId" TEXT;
CREATE UNIQUE INDEX IF NOT EXISTS "Member_accountId_key" ON "Member"("accountId");
