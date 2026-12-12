type FixedRule = { kind: 'fixed'; month: number; day: number };
type NthRule = { kind: 'nth'; month: number; weekday: number; nth: number };
type TableRule = { kind: 'table' };

type DateRule = FixedRule | NthRule | TableRule;

export const LUNAR_TABLE_YEARS = [2026, 2027] as const;
const LUNAR_TABLE: Record<string, Record<number, [number, number]>> = {
  cny: { 2026: [2, 17], 2027: [2, 6] },
  lantern: { 2026: [3, 3], 2027: [2, 20] },
  qingming: { 2026: [4, 5], 2027: [4, 5] },
  dragonboat: { 2026: [6, 19], 2027: [6, 9] },
  qixi: { 2026: [8, 19], 2027: [8, 8] },
  midautumn: { 2026: [9, 25], 2027: [9, 15] },
  chongyang: { 2026: [10, 18], 2027: [10, 8] },
  dongzhi: { 2026: [12, 22], 2027: [12, 22] },
};

export type CalendarNode = {
  key: string;
  name: string;
  rule: DateRule;
  leadDays: number;
  importance: number;
  topic: string;
  why: string;
};

export const CALENDAR_NODES: CalendarNode[] = [
  { key: 'sales618', name: '618 大促', rule: { kind: 'fixed', month: 6, day: 18 }, leadDays: 21, importance: 0.9, topic: '618 期间，{n}相关的东西到底值不值得买', why: '年中最大消费决策窗口，带货与测评类内容的搜索量在前两周就开始爬升' },
  { key: 'sales1111', name: '双11', rule: { kind: 'fixed', month: 11, day: 11 }, leadDays: 24, importance: 0.95, topic: '双11 前，{n}怎么挑不踩坑', why: '全年最大消费决策窗口，比价与避坑类内容提前两三周就有流量' },
  { key: 'sales1212', name: '双12', rule: { kind: 'fixed', month: 12, day: 12 }, leadDays: 12, importance: 0.6, topic: '双12 补货清单：{n}这几样值得囤', why: '双11 漏买的补位窗口，决策周期短、转化快' },
  { key: 'newyeargoods', name: '年货节', rule: { kind: 'fixed', month: 1, day: 15 }, leadDays: 20, importance: 0.7, topic: '年货节，{n}相关的年货怎么备', why: '春节前的集中采购期，礼品与囤货类内容需求集中爆发' },
  { key: 'gaokao', name: '高考', rule: { kind: 'fixed', month: 6, day: 7 }, leadDays: 14, importance: 0.85, topic: '高考这几天，{n}这个角度想聊聊', why: '全民关注度最高的固定事件之一，几乎每个赛道都能找到关联切口' },
  { key: 'zhiyuan', name: '高考志愿填报', rule: { kind: 'fixed', month: 6, day: 25 }, leadDays: 10, importance: 0.8, topic: '报志愿这件事，{n}行业的真实情况是这样', why: '志愿季的行业科普有极强搜索意图，且能沉淀成长期被检索的内容' },
  { key: 'schoolstart', name: '秋季开学季', rule: { kind: 'fixed', month: 9, day: 1 }, leadDays: 14, importance: 0.7, topic: '开学季，刚入门{n}该准备什么', why: '新人集中涌入的时点，入门向内容的转粉效率全年最高' },
  { key: 'schoolstart2', name: '春季开学季', rule: { kind: 'fixed', month: 3, day: 1 }, leadDays: 10, importance: 0.5, topic: '新学期开始，{n}怎么重新起步', why: '规模小于秋季但同样是「重新开始」的心理节点' },
  { key: 'graduation', name: '毕业季', rule: { kind: 'fixed', month: 6, day: 20 }, leadDays: 21, importance: 0.7, topic: '毕业季，关于{n}我想对刚出校门的人说', why: '身份转换期的迷茫最强，建议类内容的收藏与转发率高' },
  { key: 'kaoyan', name: '考研', rule: { kind: 'fixed', month: 12, day: 21 }, leadDays: 14, importance: 0.6, topic: '考研前后，{n}这条路值不值得走', why: '选择焦虑集中期，「另一条路」类内容有天然受众' },
  { key: 'jinsanyinsi', name: '金三银四跳槽季', rule: { kind: 'fixed', month: 3, day: 5 }, leadDays: 14, importance: 0.7, topic: '跳槽季，{n}这行现在什么情况', why: '春季求职高峰，行业现状与面试类内容需求集中' },
  { key: 'jiujinshiyin', name: '金九银十跳槽季', rule: { kind: 'fixed', month: 9, day: 5 }, leadDays: 14, importance: 0.6, topic: '秋招季，{n}的机会在哪里', why: '秋季求职高峰，与春季同源但受众更偏应届' },
  { key: 'summervacation', name: '暑假季', rule: { kind: 'fixed', month: 7, day: 10 }, leadDays: 21, importance: 0.65, topic: '暑假这两个月，{n}可以怎么安排', why: '学生与家庭在线时长全年峰值，长内容与系统性内容的最好窗口' },
  { key: 'summerpeak', name: '暑期档', rule: { kind: 'fixed', month: 8, day: 1 }, leadDays: 20, importance: 0.6, topic: '暑期档正热，{n}这个角度值得聊', why: '影视、出游、消费同时进入高峰，蹭势的切口最多' },
  { key: 'consumerday', name: '315 消费者权益日', rule: { kind: 'fixed', month: 3, day: 15 }, leadDays: 12, importance: 0.65, topic: '315 前后，{n}行业里那些坑该说清楚了', why: '维权与避坑话题的年度高峰，测评类内容公信力最容易建立' },
  { key: 'may20', name: '520', rule: { kind: 'fixed', month: 5, day: 20 }, leadDays: 10, importance: 0.5, topic: '520，{n}相关的送礼与心意', why: '网络情人节，礼品消费意图明确、决策周期短' },
  { key: 'halloween', name: '万圣节', rule: { kind: 'fixed', month: 10, day: 31 }, leadDays: 10, importance: 0.4, topic: '万圣节，{n}可以玩点不一样的', why: '年轻受众的年度玩梗窗口，妆造与创意形式容易出圈' },
  { key: 'thanksgiving', name: '感恩节 / 黑五购物季', rule: { kind: 'nth', month: 11, weekday: 4, nth: 4 }, leadDays: 14, importance: 0.5, topic: '黑五前后，{n}值得关注的几件事', why: '跨境与折扣季窗口，也是感恩向个人叙事的天然时点' },
  { key: 'yearend', name: '年终总结季', rule: { kind: 'fixed', month: 12, day: 25 }, leadDays: 18, importance: 0.75, topic: '今年在{n}上，我做对和做错的几件事', why: '年终复盘是全年互动率最高的内容形态之一，真实感强、争议小' },
  { key: 'newyearplan', name: '新年计划季', rule: { kind: 'fixed', month: 1, day: 1 }, leadDays: 10, importance: 0.7, topic: '新的一年，{n}我打算这么做', why: '「重新开始」的心理峰值，计划类与方法论内容承接力最强' },
  { key: 'midyear', name: '年中复盘', rule: { kind: 'fixed', month: 7, day: 1 }, leadDays: 7, importance: 0.4, topic: '半年过去了，{n}这半年的变化', why: '规模小于年终，但适合做「进度对账」型内容' },
  { key: 'cny', name: '春节', rule: { kind: 'table' }, leadDays: 21, importance: 0.9, topic: '过年这几天，聊聊{n}绕不开的那些事', why: '全年最长的集中在线时段，家庭话题与年度总结都能挂靠' },
  { key: 'lantern', name: '元宵节', rule: { kind: 'table' }, leadDays: 7, importance: 0.4, topic: '元宵节，{n}这个角度的一点想法', why: '春节长尾的收口节点，轻量内容即可' },
  { key: 'qingming', name: '清明', rule: { kind: 'table' }, leadDays: 7, importance: 0.4, topic: '清明假期，{n}相关的安排', why: '短假期出行与怀旧话题，注意肃穆语境、避免娱乐化表达' },
  { key: 'dragonboat', name: '端午', rule: { kind: 'table' }, leadDays: 10, importance: 0.5, topic: '端午假期，{n}可以怎么安排', why: '年中第一个三天假，出行与休闲类内容有窗口' },
  { key: 'qixi', name: '七夕', rule: { kind: 'table' }, leadDays: 10, importance: 0.6, topic: '七夕，{n}相关的送礼与选择', why: '礼品与情感话题的集中消费窗口，转化意图明确' },
  { key: 'midautumn', name: '中秋', rule: { kind: 'table' }, leadDays: 14, importance: 0.6, topic: '中秋前后，{n}这件事想说说', why: '团圆与送礼双主题，礼品类与情感类内容都能挂靠' },
  { key: 'chongyang', name: '重阳', rule: { kind: 'table' }, leadDays: 7, importance: 0.35, topic: '重阳节，{n}与长辈有关的那部分', why: '银发话题的年度窗口，适合做代际视角内容' },
  { key: 'dongzhi', name: '冬至', rule: { kind: 'table' }, leadDays: 5, importance: 0.3, topic: '冬至了，{n}在这个季节的变化', why: '轻量民俗节点，适合做节气向的日常内容' },
  { key: 'valentine', name: '情人节', rule: { kind: 'fixed', month: 2, day: 14 }, leadDays: 12, importance: 0.6, topic: '情人节，{n}相关的送礼思路', why: '礼品消费窗口，与七夕形成年度两次高峰' },
  { key: 'womensday', name: '三八节', rule: { kind: 'fixed', month: 3, day: 8 }, leadDays: 10, importance: 0.6, topic: '三八节，从{n}聊聊女性视角', why: '女性向消费与议题双热点，注意避免刻板表达' },
  { key: 'labour', name: '五一假期', rule: { kind: 'fixed', month: 5, day: 1 }, leadDays: 14, importance: 0.6, topic: '五一假期，{n}可以怎么安排', why: '上半年最长假期，出行与休闲内容的最大窗口' },
  { key: 'childrensday', name: '六一儿童节', rule: { kind: 'fixed', month: 6, day: 1 }, leadDays: 10, importance: 0.5, topic: '六一，从{n}的角度看童年这件事', why: '亲子与怀旧双入口，成人向账号也能借童年视角切入' },
  { key: 'teachersday', name: '教师节', rule: { kind: 'fixed', month: 9, day: 10 }, leadDays: 7, importance: 0.35, topic: '教师节，说说在{n}这条路上教过我的人', why: '感恩向叙事，适合做人物与个人故事型内容' },
  { key: 'nationalday', name: '国庆假期', rule: { kind: 'fixed', month: 10, day: 1 }, leadDays: 18, importance: 0.75, topic: '国庆长假，{n}这件事怎么安排', why: '全年最长假期之一，出行、囤内容、慢节奏话题都有空间' },
  { key: 'christmas', name: '圣诞', rule: { kind: 'fixed', month: 12, day: 25 }, leadDays: 10, importance: 0.45, topic: '圣诞季，{n}相关的礼物与仪式感', why: '年轻受众的送礼窗口，与年终总结季重叠可合并规划' },
  { key: 'mothersday', name: '母亲节', rule: { kind: 'nth', month: 5, weekday: 0, nth: 2 }, leadDays: 10, importance: 0.6, topic: '母亲节，{n}这件事和妈妈有关的一面', why: '情感与送礼双窗口，真实家庭故事的传播效率极高' },
  { key: 'fathersday', name: '父亲节', rule: { kind: 'nth', month: 6, weekday: 0, nth: 3 }, leadDays: 10, importance: 0.45, topic: '父亲节，说说{n}这条路上父亲的影响', why: '规模小于母亲节，但个人叙事的差异化空间更大' },
];

function daysBetween(a: Date, b: Date): number {
  const d0 = Date.UTC(a.getUTCFullYear(), a.getUTCMonth(), a.getUTCDate());
  const d1 = Date.UTC(b.getUTCFullYear(), b.getUTCMonth(), b.getUTCDate());
  return Math.round((d1 - d0) / 86_400_000);
}

export function resolveNodeDate(node: CalendarNode, year: number): Date | null {
  const r = node.rule;
  if (r.kind === 'fixed') return new Date(Date.UTC(year, r.month - 1, r.day));
  if (r.kind === 'table') {
    const hit = LUNAR_TABLE[node.key]?.[year];
    return hit ? new Date(Date.UTC(year, hit[0] - 1, hit[1])) : null;
  }
  const first = new Date(Date.UTC(year, r.month - 1, 1));
  const shift = (r.weekday - first.getUTCDay() + 7) % 7;
  return new Date(Date.UTC(year, r.month - 1, 1 + shift + (r.nth - 1) * 7));
}

export type UpcomingNode = { node: CalendarNode; date: Date; daysUntil: number };

export function upcomingNodes(now: Date = new Date(), horizonDays = 30): UpcomingNode[] {
  const year = now.getUTCFullYear();
  const out: UpcomingNode[] = [];
  for (const node of CALENDAR_NODES) {
    for (const y of [year, year + 1]) {
      const date = resolveNodeDate(node, y);
      if (!date) continue;
      const daysUntil = daysBetween(now, date);
      if (daysUntil < 0 || daysUntil > Math.min(horizonDays, node.leadDays)) continue;
      out.push({ node, date, daysUntil });
      break;
    }
  }
  out.sort((a, b) => a.daysUntil - b.daysUntil || b.node.importance - a.node.importance);
  return out;
}
