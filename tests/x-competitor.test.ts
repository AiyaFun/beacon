import { afterEach, expect, it, vi } from 'vitest';
import { realCompetitorAdapter } from '../lib/adapters/competitor-real';

afterEach(() => {
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
});

it('binds X timeline keys to their own host and preserves missing metrics', async () => {
  vi.stubEnv('BEACON_BLIPBIRD_KEY', 'new');
  vi.stubEnv('BEACON_TWITTERAPI_KEY', 'old');
  const get = vi.fn().mockResolvedValue(Response.json({ data: { tweets: [{ id: '42', text: 'hello' }] } }));
  vi.stubGlobal('fetch', get);
  const adapter = realCompetitorAdapter('x')!;
  expect(adapter.name).toBe('blipbird');
  const posts = await adapter.fetchPosts('@a&b');
  expect(posts[0].platformItemId).toBe('42');
  expect(posts[0].metrics).not.toHaveProperty('views');
  expect(get.mock.calls[0][0]).toBe('https://api.blipbird.com/twitter/user/last_tweets?userName=a%26b');
  expect(get.mock.calls[0][1].headers['x-api-key']).toBe('new');
  expect(get.mock.calls[0][1].redirect).toBe('error');
  vi.stubEnv('BEACON_BLIPBIRD_KEY', '  ');
  expect(realCompetitorAdapter('x')!.name).toBe('twitterapi-io');
});
