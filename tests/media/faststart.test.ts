import { describe, it, expect } from 'vitest';
import { checkMp4FaststartBuffer } from '../../lib/media/faststart';

function makeBox(type: string, payloadSize = 8): Uint8Array {
  const total = 8 + payloadSize;
  const buf = new Uint8Array(total);
  const view = new DataView(buf.buffer);
  view.setUint32(0, total, false);
  for (let i = 0; i < 4; i++) buf[4 + i] = type.charCodeAt(i);
  return buf;
}

function concat(...parts: Uint8Array[]): Uint8Array {
  const len = parts.reduce((s, p) => s + p.length, 0);
  const out = new Uint8Array(len);
  let off = 0;
  for (const p of parts) {
    out.set(p, off);
    off += p.length;
  }
  return out;
}

describe('checkMp4FaststartBuffer', () => {
  it('passes when moov precedes mdat', () => {
    const mp4 = concat(makeBox('ftyp', 16), makeBox('free', 8), makeBox('moov', 32), makeBox('mdat', 64));
    const r = checkMp4FaststartBuffer(mp4, 'ep01.mp4');
    expect(r.ok).toBe(true);
    expect(r.firstBox).toBe('moov');
  });

  it('fails with ffmpeg hint when mdat precedes moov', () => {
    const mp4 = concat(makeBox('ftyp', 16), makeBox('mdat', 64), makeBox('moov', 32));
    const r = checkMp4FaststartBuffer(mp4, 'ep02.mp4');
    expect(r.ok).toBe(false);
    expect(r.firstBox).toBe('mdat');
    expect(r.fixCommand).toContain('-movflags +faststart');
  });

  it('passes non-MP4 buffers safely as unknown', () => {
    const png = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);
    const r = checkMp4FaststartBuffer(png, 'cover.png');
    expect(r.ok).toBe(true);
    expect(r.firstBox).toBe('unknown');
  });
});
