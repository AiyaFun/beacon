import { api } from '@/lib/api';

export async function actCrawlCompetitors() {
  return await api.post('/api/app/competitors/crawl', {});
}

export async function actAddCompetitor(
  platform: string,
  name: string,
  homepageUrl?: string,
  handle?: string
) {
  return await api.post('/api/app/competitors/add', {
    platform,
    name,
    homepageUrl,
    handle,
  });
}

export async function actImportWechatArticles(
  competitorId: string,
  articles: Array<{ title: string; url: string; publishedAt?: string }>
) {
  return await api.post('/api/app/competitors/import-wechat', {
    competitorId,
    articles,
  });
}

export async function actRemoveWatch(watchItemId: string) {
  return await api.post('/api/app/competitors/remove', { watchItemId });
}
