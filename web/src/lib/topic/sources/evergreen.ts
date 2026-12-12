const EVERGREEN_FORMULAS: { key: string; title: (n: string) => string; why: string }[] = [
  { key: 'pitfall', title: (n) => `刚开始做${n}，最容易踩的几个坑`, why: '新人持续涌入，入门避坑类内容的搜索需求常年不衰减' },
  { key: 'compare', title: (n) => `${n}里那几个常见选择，到底该怎么挑`, why: '决策类内容有明确搜索意图，长尾流量稳定' },
  { key: 'faq', title: (n) => `关于${n}，被问得最多的问题一次讲清`, why: '评论区高频问题即真实需求，答疑内容复用率高' },
  { key: 'retro', title: (n) => `我做${n}这一路，走过的弯路和现在的做法`, why: '个人经历不可复制，是差异化最强的常青素材' },
  { key: 'counter', title: (n) => `关于${n}，大多数人其实搞反了的一件事`, why: '反常识钩子天然高完播，且不依赖时效' },
  { key: 'restart', title: (n) => `如果重新开始做${n}，我会怎么走这条路`, why: '路径类内容对新人价值密度高，易被收藏转发' },
  { key: 'toolkit', title: (n) => `做${n}我真正在用的工具和方法`, why: '工具清单是典型的收藏型内容，长期带来自然流量' },
  { key: 'standard', title: (n) => `判断${n}做得好不好，我看这几个标准`, why: '标准/判据类内容建立专业信任，利于人设沉淀' },
];

export function evergreenBoard(niche: string): { key: string; title: string; why: string }[] {
  const n = (niche || '').trim();
  if (n.length < 2 || n.length > 20) return [];
  return EVERGREEN_FORMULAS.map((f) => ({ key: f.key, title: f.title(n), why: f.why }));
}

export const EVERGREEN_MIN_RESERVE = 3;
export const EVERGREEN_REFILL = 4;

export function nicheWord(persona: any): string {
  const raw = String(persona?.niche || persona?.identity || '').trim();
  return raw.length >= 2 && raw.length <= 20 ? raw : '';
}
