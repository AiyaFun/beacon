import { describe, it, expect, vi } from 'vitest';

// 等登录时只许原地看（2026-09-20）。
//
// 真机（小红书创作服务平台）：用户正在填手机号，页面「马上又刷新了一次」。
// 原先等待循环每轮都 goto 回目标页再判——目标页又跳回登录页，等于每 4 秒把他填到一半的表单冲掉一次；
// 二维码也是 4 秒一换，私聊发给派活人的那张截图送到时已经作废。
//
// 这一组拿一张假页面真的把循环跑一遍：钉的是行为（墙在的时候 goto 一次都不许发生），不是写法。
// 桌面执行器（Rust）那份同一口径，由 tests/browser-task/executor.test.ts 的源码守卫钉。

vi.mock('@/lib/bot/login-help', () => ({
  requestLoginHelp: async () => ({ ok: true }),
}));

const { askAndWaitForLogin } = await import('@/lib/browser/local-collect');

const HELP = { workspaceId: 'w1', taskId: 't1', platform: 'xiaohongshu' };
const TARGET = 'https://creator.example.com/home';

/** 假页面：waitForTimeout 不真等；walledAt(round) 决定第几轮原地判时墙还在不在 */
function fakePage(opts: { walled: (ctx: { peeks: number; gotos: number }) => boolean | Promise<boolean> }) {
  const ctx = { peeks: 0, gotos: 0 };
  const page = {
    screenshot: async () => Buffer.from(''),
    goto: async () => { ctx.gotos += 1; },
    waitForTimeout: async () => { /* 不真等 */ },
    url: () => 'https://creator.example.com/login',
  };
  const stillWalled = async () => {
    ctx.peeks += 1;
    return opts.walled(ctx);
  };
  return { page, ctx, stillWalled };
}

describe('等登录：原地判，不刷用户正在填的页', () => {
  it('🔒 墙一直在（他正在填手机号/等短信）：整个等待期间一次导航都不许有', async () => {
    const f = fakePage({ walled: () => true });
    const ok = await askAndWaitForLogin(f.page, TARGET, HELP, f.stillWalled);
    expect(ok).toBe(false);
    expect(f.ctx.peeks, '根本没在等').toBeGreaterThan(10);
    expect(f.ctx.gotos, '墙还在就去导航了——他填到一半的表单被冲掉').toBe(0);
  });

  it('登完被站点带走：连续两轮墙都不在了才回目标页，复判通过即返回', async () => {
    // 前 5 轮墙在，之后不在
    const f = fakePage({ walled: (c) => c.peeks <= 5 });
    const ok = await askAndWaitForLogin(f.page, TARGET, HELP, f.stillWalled);
    expect(ok).toBe(true);
    expect(f.ctx.gotos, '登上之后应当恰好回目标页一次').toBe(1);
    // 5 轮墙在 + 2 轮不在（凑够连续两轮）+ 回目标页后的 1 次复判
    expect(f.ctx.peeks).toBe(8);
  });

  it('🔒 单独一轮「墙不在了」不算数（页面自己刷新的那一瞬间正文是空的）', async () => {
    // 第 3 轮闪了一下，其余时候墙都在
    const f = fakePage({ walled: (c) => c.peeks !== 3 });
    const ok = await askAndWaitForLogin(f.page, TARGET, HELP, f.stillWalled);
    expect(ok).toBe(false);
    expect(f.ctx.gotos, '被一轮的闪烁骗去导航了').toBe(0);
  });

  it('这一轮没判成（页面正在跳转、执行上下文没了）：不算「墙不在了」，也不抛', async () => {
    const f = fakePage({
      walled: (c) => {
        if (c.peeks % 2 === 0) throw new Error('Execution context was destroyed');
        return false;
      },
    });
    const ok = await askAndWaitForLogin(f.page, TARGET, HELP, f.stillWalled);
    expect(ok).toBe(false);
    expect(f.ctx.gotos, '判不成的轮次把连续计数续上了').toBe(0);
  });

  it('🔒 判据来回抖（原地说不在、回目标页又说在）：复判有次数上限，不会变回隔几秒刷一次', async () => {
    // 原地判永远说不在；刚 goto 完的那次复判永远说在
    let lastGotos = 0;
    const f = fakePage({
      walled: (c) => {
        const justNavigated = c.gotos !== lastGotos;
        lastGotos = c.gotos;
        return justNavigated;
      },
    });
    const ok = await askAndWaitForLogin(f.page, TARGET, HELP, f.stillWalled);
    expect(ok).toBe(false);
    expect(f.ctx.gotos).toBeLessThanOrEqual(6);
    expect(f.ctx.gotos).toBeGreaterThan(0);
  });

  it('没有人在等（不传 help）：一秒都不等，也不碰页面', async () => {
    const f = fakePage({ walled: () => false });
    const ok = await askAndWaitForLogin(f.page, TARGET, undefined, f.stillWalled);
    expect(ok).toBe(false);
    expect(f.ctx.peeks).toBe(0);
    expect(f.ctx.gotos).toBe(0);
  });
});
