import { parseJson } from '../json';

export const MAX_RUNS_PER_DAY = 5;
export const AUTO_PAUSE_FAILS = 3;

export function parseWeekdays(raw: string | null | undefined): number[] {
  const arr = parseJson<unknown>(raw, []);
  if (!Array.isArray(arr)) return [];
  return [...new Set(arr.filter((n): n is number => typeof n === 'number' && Number.isInteger(n) && n >= 0 && n <= 6))];
}
