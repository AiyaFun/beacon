export type ChangelogSections = Map<string, string[]>;

const HEADING = /^##\s+v?(\d+\.\d+\.\d+)\b/;
const HEADING_DATED = /^##\s+v?(\d+\.\d+\.\d+)\b\s*(?:\((\d{4}-\d{2}-\d{2})\))?/;
const BULLET = /^\s*[-*]\s+(.+?)\s*$/;

export type ChangelogVersion = { version: string; date: string | null; items: string[] };

export function listChangelog(md: string, limit = 5): ChangelogVersion[] {
  const out: ChangelogVersion[] = [];
  let cur: ChangelogVersion | null = null;
  for (const raw of md.split('\n')) {
    const h = HEADING_DATED.exec(raw);
    if (h) {
      if (out.length >= limit) break;
      cur = { version: h[1], date: h[2] ?? null, items: [] };
      out.push(cur);
      continue;
    }
    if (!cur) continue;
    if (/^###/.test(raw)) continue;
    const b = BULLET.exec(raw);
    if (b) cur.items.push(b[1]);
  }
  return out;
}

export function parseChangelog(md: string): ChangelogSections {
  const out: ChangelogSections = new Map();
  let cur: string[] | null = null;
  for (const raw of md.split('\n')) {
    const h = HEADING.exec(raw);
    if (h) {
      cur = [];
      out.set(h[1], cur);
      continue;
    }
    if (!cur) continue;
    if (/^###/.test(raw)) continue;
    const b = BULLET.exec(raw);
    if (b) cur.push(stripInlineMarkdown(b[1]));
  }
  return out;
}

export function notesForVersion(md: string, version: string): string[] | null {
  const items = parseChangelog(md).get(version);
  return items ? items.filter((s) => s.length > 0) : null;
}

export function stripInlineMarkdown(s: string): string {
  return s
    .replace(/\*\*([^*]+)\*\*/g, '$1')
    .replace(/`([^`]+)`/g, '$1')
    .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1')
    .trim();
}

export function splitBold(text: string): { bold: boolean; text: string }[] {
  const BOLD = /\*\*([^*]+)\*\*/g;
  const out: { bold: boolean; text: string }[] = [];
  let last = 0;
  for (const m of text.matchAll(BOLD)) {
    if (m.index! > last) out.push({ bold: false, text: text.slice(last, m.index) });
    out.push({ bold: true, text: m[1] });
    last = m.index! + m[0].length;
  }
  if (last < text.length) out.push({ bold: false, text: text.slice(last) });
  return out;
}
