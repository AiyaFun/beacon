-- 烽火台（Beacon）在云磁统一平台登记商品、权益与 AI 功能
-- 规范依据：公司规范（@/Volumes/aiyafun/account/docs/公司规范.md）第 1 节「支付域」「AI域」
-- 执行库：云磁平台库（Supabase / postgres）

-- 1. 登记商品与各渠道定义（ac_products）
INSERT INTO public.ac_products (app_id, product_id, name, kind, period_days, entitlement_key, price_cents, provider_product_ids, sort_order) VALUES
  ('beacon', 'personal_monthly', '标准版 月付',       'period',       30,   'personal', 12900,  '{"wechat":true}', 1),
  ('beacon', 'personal_annual',  '标准版 年付',       'period',       365,  'personal', 129000, '{"wechat":true}', 2),
  ('beacon', 'byok_monthly',     '自带 Key 版 月付',  'period',       30,   'byok',     6900,   '{"wechat":true}', 3),
  ('beacon', 'byok_annual',      '自带 Key 版 年付',  'period',       365,  'byok',     69000,  '{"wechat":true}', 4),
  ('beacon', 'byok_lifetime',    '自带 Key 版 终身买断', 'lifetime',   null, 'byok',     299900, '{"wechat":true}', 5)
ON CONFLICT (app_id, product_id) DO UPDATE SET
  name = EXCLUDED.name,
  kind = EXCLUDED.kind,
  period_days = EXCLUDED.period_days,
  entitlement_key = EXCLUDED.entitlement_key,
  price_cents = EXCLUDED.price_cents,
  provider_product_ids = EXCLUDED.provider_product_ids,
  sort_order = EXCLUDED.sort_order;

-- 2. 登记 AI 功能（ai_features）
INSERT INTO public.ai_features (app_id, feature, name, unit, allowed_models, default_model) VALUES
  ('beacon', 'analyze',   '选题与视频分析', 'tokens', '{chat-fast,chat-smart}', 'chat-fast'),
  ('beacon', 'assistant', '创作智能辅助',   'tokens', '{chat-fast,chat-smart}', 'chat-fast'),
  ('beacon', 'copilot',   '创作副驾驶',     'tokens', '{chat-fast,chat-smart}', 'chat-fast')
ON CONFLICT (app_id, feature) DO UPDATE SET
  name = EXCLUDED.name,
  unit = EXCLUDED.unit,
  allowed_models = EXCLUDED.allowed_models,
  default_model = EXCLUDED.default_model;

-- 3. 登记会员额度策略（ai_quota_policies）
INSERT INTO public.ai_quota_policies (app_id, feature, entitlement_key, period, limit_units) VALUES
  -- 免费用户每日体验额度
  ('beacon', 'analyze',   null,       'day', 20000),
  ('beacon', 'assistant', null,       'day', 20000),
  ('beacon', 'copilot',   null,       'day', 20000),
  -- 标准版（Personal）每日 1,000,000 tokens
  ('beacon', 'analyze',   'personal', 'day', 1000000),
  ('beacon', 'assistant', 'personal', 'day', 1000000),
  ('beacon', 'copilot',   'personal', 'day', 1000000)
ON CONFLICT (app_id, feature, COALESCE(entitlement_key, ''), period) DO UPDATE SET
  limit_units = EXCLUDED.limit_units;
