export const BLUE_SEA_BADGE = 0.55;

export type DemandInput = {
  hoursOnList?: number;
  sourceCount?: number;
};

const PERSIST_FULL_HOURS = 48;
const SPREAD_FULL_SOURCES = 4;
const PERSIST_WEIGHT = 0.5;
const CENTER_BASE = 0.5;
const CENTER_SHIFT = 0.5;

export function demandProxy(input: DemandInput): number {
  const persist = Math.min(1, Math.max(0, input.hoursOnList ?? 0) / PERSIST_FULL_HOURS);
  const spread = Math.min(1, Math.max(0, (input.sourceCount ?? 1) - 1) / (SPREAD_FULL_SOURCES - 1));
  return persist * PERSIST_WEIGHT + spread * (1 - PERSIST_WEIGHT);
}

export function blueSeaScore(demand: number, saturation: number): number {
  const d = Math.min(1, Math.max(0, demand));
  const s = Math.min(1, Math.max(0, saturation));
  return d * (1 - s);
}

export function saturationCenter(demand: number): number {
  return CENTER_BASE - CENTER_SHIFT * Math.min(1, Math.max(0, demand));
}

export function blueSeaEvidence(input: {
  hoursOnList?: number;
  sourceCount?: number;
  rivals: number;
}): string | null {
  const hours = Math.round(input.hoursOnList ?? 0);
  const sources = input.sourceCount ?? 1;
  const parts: string[] = [];
  if (hours >= 12) parts.push(`已连续在榜约 ${hours} 小时`);
  if (sources >= 2) parts.push(`在 ${sources} 个平台同时上榜`);
  if (parts.length === 0) return null;
  const supply =
    input.rivals === 0
      ? '而你监控的竞对里还没人做同题'
      : `而近期只有 ${input.rivals} 条同题竞对作品`;
  return `这个话题${parts.join('、')}，${supply}——需求在、供给还空着。`;
}
