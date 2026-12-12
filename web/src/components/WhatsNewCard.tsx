import React from 'react';
import { Card } from '@/components/ui';
import { listChangelog, splitBold, type ChangelogVersion } from '@/lib/appliance/changelog';
import { APP_VERSION } from '@/lib/market/version';

const CHANGELOG_MD = `
## 1.3.85 (2026-09-21)

- **机器人反问完，现在记得自己问过了**。此前你说「帮我采集小红书的数据」，它答「这个工作区有 2 个账号……我不替你猜是哪个」；你回一句「开口鸭」，它却把这三个字当成一句全新的话，收成了一条选题候选——还记在了另一个号名下。现在回一个账号名就直接接着办你刚才那句，10 分钟内有效；照提示发「/账号 开口鸭」的话，既固定本群、也把刚才那句一起办了，不用重打一遍
- 多账号又没绑定时，内容不再收给「第一个账号」。现在是问清楚再落库
- 只回一个名字＝只管这一次，不替你改本群的绑定

## 1.3.84 (2026-09-20)

- **修了「正在填手机号时登录页被刷新」的问题**。采集碰到登录墙等你登录的时候，不再每隔几秒把页面导航一次了。现在只原地看着，等你确实登上了才回去接着采
- 桌面客户端同步修复，需更新到 1.2.21

## 1.3.83 (2026-09-17)

- **起稿这一步整个重做了一遍收口**。人味体检多了一层排版与套路的尺子，套话词表补齐当代模型的口癖
- **新增「平台格式体检」**：字数、要不要标题行、标题多长、段落多长、能不能用 emoji、话题标签几个、有没有 markdown 残留
- **视角、语气、口吻现在按这个账号自己的来**：写之前交代给模型，写完再核一遍对不对得上
- **合规命中可以点着改了**：工坊里标出来的用词，点一下就换掉那一处

## 1.3.82 (2026-09-17)

- 优化主动推送脚本与全网热榜跨平台轮流排序算法

## 1.3.81 (2026-09-17)

- **让搜索引擎和 AI 更容易找到这个站**：公开页标题摘要与 Schema.org 清单结构化数据增强
`;

function Inline({ text }: { text: string }) {
  return (
    <>
      {splitBold(text).map((p, i) => (p.bold ? <b key={i}>{p.text}</b> : <span key={i}>{p.text}</span>))}
    </>
  );
}

export function WhatsNewCard({ lang, limit = 5 }: { lang: string; limit?: number }) {
  const isEn = lang === 'en';
  const versions: ChangelogVersion[] = listChangelog(CHANGELOG_MD, limit);
  if (versions.length === 0) return null;

  return (
    <Card
      title={isEn ? "🆕 What's New" : '🆕 最近更新'}
      sub={isEn ? `Current version v${APP_VERSION} · latest ${versions.length} releases` : `当前版本 v${APP_VERSION} · 最近 ${versions.length} 个版本`}
      style={{ marginBottom: 16 }}
    >
      <div className="stack" style={{ gap: 14 }}>
        {versions.map((v) => (
          <div key={v.version}>
            <div className="row" style={{ gap: 8, alignItems: 'baseline', marginBottom: 4 }}>
              <b>v{v.version}</b>
              {v.version === APP_VERSION && <span className="badge badge-brand">{isEn ? 'current' : '当前'}</span>}
              {v.date && <span className="small muted">{v.date}</span>}
            </div>
            <ul className="small" style={{ margin: 0, paddingLeft: 18, lineHeight: 1.8 }}>
              {v.items.map((it, i) => (
                <li key={i}><Inline text={it} /></li>
              ))}
            </ul>
          </div>
        ))}
      </div>
    </Card>
  );
}
