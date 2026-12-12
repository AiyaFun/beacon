export const PRESET_NICHES: readonly string[] = [
  '职场成长',
  '家常菜',
  '母婴育儿',
  '健身减脂',
  '个人理财',
  '数码测评',
  '英语学习',
  '旅行攻略',
] as const;

export function normalizeNiche(raw: unknown, fallback: string = PRESET_NICHES[0]): string {
  if (typeof raw !== 'string') return fallback;
  const v = raw.trim().replace(/[^\p{Script=Han}A-Za-z0-9·\- ]/gu, '').slice(0, 20);
  return v.length >= 2 ? v : fallback;
}
