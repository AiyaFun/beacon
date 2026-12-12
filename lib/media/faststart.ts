/**
 * MP4 faststart（moov 在文件头）校验器（零外部依赖，借鉴 mdldm-maitian/src/validate.mjs）。
 *
 * 为什么需要它：
 * - 小红书遇到 moov 在文件尾的 MP4 会直接报「无视频流信息」，抖音上传页可能不出表单；
 * - 只需读 MP4 头部前 64KB，按 ISO BMFF box 头（4 字节大端长度 + 4 字节类型）顺序扫描，
 *   看 `moov` 和 `mdat` 谁先出现即可，不依赖 ffprobe。
 */
import fs from 'node:fs';

export interface FaststartResult {
  ok: boolean;
  /** 最先遇到的关键 box：moov（合格）、mdat（不合格，moov 在尾部）、unknown（非 MP4 或头部超出 64KB） */
  firstBox: 'moov' | 'mdat' | 'unknown';
  reason?: string;
  fixCommand?: string;
}

const HEAD_BYTES = 1 << 16; // 64KB

/** 检查 MP4 头部字节流中 moov 是否位于 mdat 之前。 */
export function checkMp4FaststartBuffer(buf: Uint8Array, fileName = 'video.mp4'): FaststartResult {
  const view = new DataView(buf.buffer, buf.byteOffset, buf.byteLength);
  let off = 0;
  let sawFtyp = false;

  while (off + 8 <= buf.byteLength) {
    const size32 = view.getUint32(off, false);
    const type = String.fromCharCode(buf[off + 4], buf[off + 5], buf[off + 6], buf[off + 7]);

    if (type === 'ftyp') sawFtyp = true;
    if (type === 'moov') {
      return { ok: true, firstBox: 'moov' };
    }
    if (type === 'mdat') {
      return {
        ok: false,
        firstBox: 'mdat',
        reason: `成片 ${fileName} 不是 faststart（moov 在文件尾），小红书可能报「无视频流信息」、抖音可能不出表单`,
        fixCommand: `ffmpeg -i "${fileName}" -c copy -movflags +faststart "${fileName.replace(/\.mp4$/i, '')}-faststart.mp4"`,
      };
    }

    let boxSize = size32;
    if (size32 === 1) {
      // 64-bit extended size (largesize)
      if (off + 16 > buf.byteLength) break;
      const hi = view.getUint32(off + 8, false);
      const lo = view.getUint32(off + 12, false);
      boxSize = hi * 2 ** 32 + lo;
    } else if (size32 === 0) {
      // extends to EOF
      break;
    }
    if (boxSize < 8) break;
    off += boxSize;
  }

  return {
    ok: true,
    firstBox: 'unknown',
    reason: sawFtyp ? '前 64KB 内未遇到 moov/mdat（可能元数据较大），已放行' : '未识别为标准 MP4 容器，跳过 faststart 校验',
  };
}

/** 读取本地 MP4 文件前 64KB 进行 faststart 校验。 */
export function checkMp4FaststartFile(filePath: string): FaststartResult {
  const fd = fs.openSync(filePath, 'r');
  try {
    const buf = Buffer.alloc(HEAD_BYTES);
    const bytesRead = fs.readSync(fd, buf, 0, buf.length, 0);
    return checkMp4FaststartBuffer(buf.subarray(0, bytesRead), filePath);
  } finally {
    fs.closeSync(fd);
  }
}
