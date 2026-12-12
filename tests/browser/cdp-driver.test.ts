import { describe, it, expect } from 'vitest';
import { validateWsDebuggerUrl } from '../../lib/browser/cdp-driver';

describe('validateWsDebuggerUrl', () => {
  it('accepts valid loopback CDP browser WebSocket URLs', () => {
    const u = validateWsDebuggerUrl('ws://127.0.0.1:9334/devtools/browser/abc-123', 9334);
    expect(u.hostname).toBe('127.0.0.1');
    expect(u.port).toBe('9334');

    const u2 = validateWsDebuggerUrl('ws://localhost:9334/devtools/browser/xyz', 9334);
    expect(u2.hostname).toBe('localhost');
  });

  it('rejects non-loopback hosts, mismatched ports, credentials, or wrong paths', () => {
    expect(() => validateWsDebuggerUrl('ws://192.168.1.5:9334/devtools/browser/a', 9334)).toThrow();
    expect(() => validateWsDebuggerUrl('ws://127.0.0.1:9222/devtools/browser/a', 9334)).toThrow();
    expect(() => validateWsDebuggerUrl('wss://127.0.0.1:9334/devtools/browser/a', 9334)).toThrow();
    expect(() => validateWsDebuggerUrl('ws://user:pass@127.0.0.1:9334/devtools/browser/a', 9334)).toThrow();
    expect(() => validateWsDebuggerUrl('ws://127.0.0.1:9334/devtools/page/a', 9334)).toThrow();
    expect(() => validateWsDebuggerUrl('not-a-url', 9334)).toThrow();
  });
});
