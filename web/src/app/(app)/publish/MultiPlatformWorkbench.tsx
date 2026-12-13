'use client';

import React, { useEffect, useMemo, useRef, useState } from 'react';
import { useRouter } from 'next/navigation';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { platformName } from '@/lib/constants';
import { PUBLISH_CAPS, capOf, channelLabel } from '@/lib/publish/capability';
const ALL_PLATFORMS = Object.keys(PUBLISH_CAPS);
import { actAdaptMultiPlatform, actCreatePublishPlan, type PlatformOverrideInput } from './actions';

type DraftLite = { id: string; title: string; platform: string; updatedAt?: string };

type CoverSpec = {
  ratio: string;
  width: number;
  height: number;
  format: 'jpg' | 'png' | 'webp';
  label: string;
};

type PlatformDraftState = {
  platform: string;
  style: string;
  title: string;
  content: string;
  tags: string[];
  firstComment: string;
  coverRatio: string;
  coverFormat: 'jpg' | 'png' | 'webp';
  coverMode: 'cover' | 'contain';
  adapted: boolean;
  mocked?: boolean;
};

const COVER_PRESETS: Record<string, { label: string; width: number; height: number }> = {
  '2.35:1': { label: '2.35:1 公众号头图 (900×383)', width: 900, height: 383 },
  '3:4': { label: '3:4 小红书/视频号竖图 (1080×1440)', width: 1080, height: 1440 },
  '9:16': { label: '9:16 抖音/TikTok竖屏 (1080×1920)', width: 1080, height: 1920 },
  '16:9': { label: '16:9 B站/知乎/头条横图 (1280×720)', width: 1280, height: 720 },
  '1:1': { label: '1:1 微博方图 (1080×1080)', width: 1080, height: 1080 },
  '4:3': { label: '4:3 传统图文横图 (1200×900)', width: 1200, height: 900 },
};

const DEFAULT_COVER_RATIO: Record<string, string> = {
  wechat: '2.35:1',
  xiaohongshu: '3:4',
  douyin: '9:16',
  shipinhao: '3:4',
  zhihu: '16:9',
  bilibili: '16:9',
  toutiao: '16:9',
  baijiahao: '16:9',
  weibo: '1:1',
  kuaishou: '3:4',
  x: '16:9',
  youtube: '16:9',
  tiktok: '9:16',
};

const PLATFORM_STYLES: Record<string, string[]> = {
  wechat: ['深度长文体', '行业复盘体', '犀利观点体', '实用方法论'],
  xiaohongshu: ['小红书种草/干货清单体', '痛点共鸣体', '保姆级避坑教程', '真实体验测评'],
  douyin: ['短视频强钩子口播体', '反常识悬念体', '痛点故事体', '快节奏清单体'],
  shipinhao: ['朋友圈熟人分享体', '温暖共鸣体', '职场/生活实用贴'],
  zhihu: ['专业理性洞察体', '实操深度拆解体', '行业一线答主视角'],
  bilibili: ['B站轻快干货体', '吐槽科普体', '硬核教程体'],
  toutiao: ['头条资讯痛点体', '热点深度解读', '实用生活指南'],
  baijiahao: ['百度搜索科普体', '结构化百科指南'],
  weibo: ['微博短平快热议体', '金句观点体'],
  kuaishou: ['快手接地气口语体', '直接给结果实操体'],
  x: ['X 精炼观点体', 'Thread 拆解首条', '双语洞见体'],
  youtube: ['YouTube 简介结构化体', '高点击关键词摘要'],
  tiktok: ['TikTok 节奏钩子体', '简短反差文案'],
};

function defaultStyleOf(platform: string): string {
  return PLATFORM_STYLES[platform]?.[0] || '平台原生风格';
}

function defaultRatioOf(platform: string): string {
  return DEFAULT_COVER_RATIO[platform] || '16:9';
}

function extractLocalDoc(rawText: string, filename: string): { title: string; content: string; tags: string[] } {
  let text = rawText.replace(/\r\n/g, '\n').trim();
  const isHtml = /\.html?$/i.test(filename) || (text.startsWith('<') && text.includes('</'));
  if (isHtml) {
    const titleMatch = text.match(/<title[^>]*>([^<]+)<\/title>/i) || text.match(/<h1[^>]*>([^<]+)<\/h1>/i);
    const plain = text
      .replace(/<script[\s\S]*?<\/script>/gi, '')
      .replace(/<style[\s\S]*?<\/style>/gi, '')
      .replace(/<\/(p|div|h[1-6]|li|br)>/gi, '\n')
      .replace(/<[^>]+>/g, '')
      .replace(/\n{3,}/g, '\n\n')
      .trim();
    text = plain;
    const htmlTitle = titleMatch ? titleMatch[1].trim() : '';
    if (htmlTitle) {
      return { title: htmlTitle, content: text, tags: extractHashTags(text) };
    }
  }
  const lines = text.split('\n');
  let title = filename.replace(/\.[^.]+$/, '');
  let bodyLines = lines;
  const firstNonEmpty = lines.findIndex((l) => l.trim().length > 0);
  if (firstNonEmpty >= 0) {
    const first = lines[firstNonEmpty].trim();
    if (first.startsWith('#')) {
      title = first.replace(/^#+\s*/, '').trim() || title;
      bodyLines = lines.slice(firstNonEmpty + 1);
    } else if (first.length <= 48 && lines.length > firstNonEmpty + 1) {
      title = first;
      bodyLines = lines.slice(firstNonEmpty + 1);
    }
  }
  const content = bodyLines.join('\n').trim() || text;
  return { title, content, tags: extractHashTags(text) };
}

function extractHashTags(text: string): string[] {
  const matches = text.match(/[#＃]([\p{L}\p{N}_-]{2,20})/gu) || [];
  const seen = new Set<string>();
  const out: string[] = [];
  for (const m of matches) {
    const clean = m.replace(/^[#＃]+/, '').trim();
    if (clean && !seen.has(clean)) {
      seen.add(clean);
      out.push(clean);
      if (out.length >= 10) break;
    }
  }
  return out;
}

function renderConvertedCover(
  img: HTMLImageElement,
  ratio: string,
  format: 'jpg' | 'png' | 'webp',
  mode: 'cover' | 'contain'
): { dataUrl: string; width: number; height: number; kb: number } {
  const preset = COVER_PRESETS[ratio] || COVER_PRESETS['16:9'];
  const canvas = document.createElement('canvas');
  canvas.width = preset.width;
  canvas.height = preset.height;
  const ctx = canvas.getContext('2d');
  if (!ctx) return { dataUrl: '', width: preset.width, height: preset.height, kb: 0 };

  // 背景填充（留白模式或透明图转 JPG）
  ctx.fillStyle = '#0f172a';
  ctx.fillRect(0, 0, preset.width, preset.height);

  const iw = img.naturalWidth || img.width;
  const ih = img.naturalHeight || img.height;
  const targetRatio = preset.width / preset.height;
  const srcRatio = iw / ih;

  if (mode === 'cover') {
    let sx = 0;
    let sy = 0;
    let sw = iw;
    let sh = ih;
    if (srcRatio > targetRatio) {
      sw = ih * targetRatio;
      sx = (iw - sw) / 2;
    } else {
      sh = iw / targetRatio;
      sy = (ih - sh) / 2;
    }
    ctx.drawImage(img, sx, sy, sw, sh, 0, 0, preset.width, preset.height);
  } else {
    let dw = preset.width;
    let dh = preset.height;
    let dx = 0;
    let dy = 0;
    if (srcRatio > targetRatio) {
      dh = preset.width / srcRatio;
      dy = (preset.height - dh) / 2;
    } else {
      dw = preset.height * srcRatio;
      dx = (preset.width - dw) / 2;
    }
    ctx.drawImage(img, 0, 0, iw, ih, dx, dy, dw, dh);
  }

  const mime = format === 'png' ? 'image/png' : format === 'webp' ? 'image/webp' : 'image/jpeg';
  const dataUrl = canvas.toDataURL(mime, format === 'png' ? undefined : 0.9);
  const kb = Math.max(1, Math.round((dataUrl.length * 3) / 4 / 1024));
  return { dataUrl, width: preset.width, height: preset.height, kb };
}

export function MultiPlatformWorkbench({ drafts }: { drafts: DraftLite[] }) {
  const router = useRouter();
  const { lang } = useI18n();
  const isEn = lang === 'en';

  const docInputRef = useRef<HTMLInputElement | null>(null);
  const coverInputRef = useRef<HTMLInputElement | null>(null);

  const [sourceDraftId, setSourceDraftId] = useState<string>('');
  const [localFileName, setLocalFileName] = useState<string>('');
  const [title, setTitle] = useState<string>('');
  const [content, setContent] = useState<string>('');
  const [baseTags, setBaseTags] = useState<string[]>([]);
  const [tagDraft, setTagDraft] = useState<string>('');

  const [picked, setPicked] = useState<string[]>(['wechat', 'xiaohongshu', 'zhihu']);
  const [activePlat, setActivePlat] = useState<string>('wechat');
  const [platStates, setPlatStates] = useState<Record<string, PlatformDraftState>>({});

  const [coverSrcName, setCoverSrcName] = useState<string>('');
  const [coverImgEl, setCoverImgEl] = useState<HTMLImageElement | null>(null);
  const [globalFormat, setGlobalFormat] = useState<'jpg' | 'png' | 'webp'>('jpg');
  const [globalCoverMode, setGlobalCoverMode] = useState<'cover' | 'contain'>('cover');
  const [coverPreviews, setCoverPreviews] = useState<Record<string, { dataUrl: string; width: number; height: number; kb: number }>>({});

  const [aigcConfirmed, setAigcConfirmed] = useState<boolean>(false);
  const [loadingDraft, setLoadingDraft] = useState<boolean>(false);
  const [adapting, setAdapting] = useState<boolean>(false);
  const [creating, setCreating] = useState<boolean>(false);
  const [msg, setMsg] = useState<string>('');
  const [err, setErr] = useState<string>('');
  const [platTagInput, setPlatTagInput] = useState<string>('');

  // 确保已选平台都有状态条目
  useEffect(() => {
    setPlatStates((prev) => {
      const next = { ...prev };
      let changed = false;
      for (const p of picked) {
        if (!next[p]) {
          next[p] = {
            platform: p,
            style: defaultStyleOf(p),
            title,
            content,
            tags: [...baseTags],
            firstComment: '',
            coverRatio: defaultRatioOf(p),
            coverFormat: globalFormat,
            coverMode: globalCoverMode,
            adapted: false,
          };
          changed = true;
        }
      }
      return changed ? next : prev;
    });
    if (picked.length > 0 && !picked.includes(activePlat)) {
      setActivePlat(picked[0]);
    }
  }, [picked, activePlat, title, content, baseTags, globalFormat, globalCoverMode]);

  // 封面原图或平台比例/格式变化时，自动重新渲染所有已选平台封面
  useEffect(() => {
    if (!coverImgEl) {
      setCoverPreviews({});
      return;
    }
    const next: Record<string, { dataUrl: string; width: number; height: number; kb: number }> = {};
    for (const p of picked) {
      const st = platStates[p];
      const ratio = st?.coverRatio || defaultRatioOf(p);
      const format = st?.coverFormat || globalFormat;
      const mode = st?.coverMode || globalCoverMode;
      next[p] = renderConvertedCover(coverImgEl, ratio, format, mode);
    }
    setCoverPreviews(next);
  }, [coverImgEl, picked, platStates, globalFormat, globalCoverMode]);

  async function handleSelectDraft(draftId: string) {
    setSourceDraftId(draftId);
    setLocalFileName('');
    setErr('');
    setMsg('');
    if (!draftId) return;
    setLoadingDraft(true);
    try {
      const res: any = await api.get(`/api/app/studio/overview?draft=${encodeURIComponent(draftId)}`);
      const d = (res?.drafts || []).find((x: any) => x.id === draftId) || res?.selected || res?.draft;
      const latestText =
        res?.versions?.[0]?.content ||
        res?.latestContent ||
        d?.content ||
        '';
      const dTitle = d?.title || drafts.find((x) => x.id === draftId)?.title || '';
      setTitle(dTitle);
      setContent(latestText);
      const extracted = extractHashTags(latestText);
      if (extracted.length > 0) setBaseTags(extracted);
      setPlatStates((prev) => {
        const next = { ...prev };
        for (const p of Object.keys(next)) {
          if (!next[p].adapted) {
            next[p] = {
              ...next[p],
              title: dTitle,
              content: latestText,
              tags: extracted.length ? extracted : next[p].tags,
            };
          }
        }
        return next;
      });
      setMsg(isEn ? 'Loaded draft into multi-platform workbench' : '已载入草稿到多平台工作台，可一键做差异化风格适配');
    } catch {
      setErr(isEn ? 'Failed to load draft content' : '读取草稿正文失败');
    } finally {
      setLoadingDraft(false);
    }
  }

  async function handlePickLocalDoc(file: File | undefined) {
    if (!file) return;
    setErr('');
    setMsg('');
    try {
      const raw = await file.text();
      const parsed = extractLocalDoc(raw, file.name);
      setSourceDraftId('');
      setLocalFileName(file.name);
      setTitle(parsed.title);
      setContent(parsed.content);
      if (parsed.tags.length > 0) setBaseTags(parsed.tags);
      // 同步更新未改写过的平台卡片
      setPlatStates((prev) => {
        const next = { ...prev };
        for (const p of Object.keys(next)) {
          if (!next[p].adapted) {
            next[p] = { ...next[p], title: parsed.title, content: parsed.content, tags: parsed.tags.length ? parsed.tags : next[p].tags };
          }
        }
        return next;
      });
      setMsg(
        isEn
          ? `Imported local file "${file.name}" (${parsed.content.length} chars)`
          : `已导入本地文件「${file.name}」（正文 ${parsed.content.length} 字${parsed.tags.length ? `，识别到 ${parsed.tags.length} 个标签` : ''}）`
      );
    } catch {
      setErr(isEn ? 'Could not read this file. Please choose .md / .txt / .html.' : '读取本地文件失败，请选择 .md / .txt / .html 文件');
    }
  }

  function handlePickLocalCover(file: File | undefined) {
    if (!file) return;
    setErr('');
    const reader = new FileReader();
    reader.onload = () => {
      const img = new Image();
      img.onload = () => {
        setCoverImgEl(img);
        setCoverSrcName(`${file.name} (${img.naturalWidth}×${img.naturalHeight})`);
        setMsg(isEn ? 'Cover loaded and auto-converted for all selected platforms' : '封面已载入，已按各平台比例与格式自动转换预览');
      };
      img.onerror = () => setErr(isEn ? 'Invalid image file' : '图片无法解析，请选择 PNG / JPG / WebP');
      img.src = String(reader.result || '');
    };
    reader.readAsDataURL(file);
  }

  function addBaseTag() {
    const clean = tagDraft.replace(/^[#＃]+/, '').trim();
    if (!clean) return;
    const parts = clean.split(/[,，、\s]+/).map((s) => s.replace(/^[#＃]+/, '').trim()).filter(Boolean);
    setBaseTags((prev) => Array.from(new Set([...prev, ...parts])).slice(0, 12));
    setTagDraft('');
  }

  function togglePlatform(p: string) {
    setPicked((prev) => (prev.includes(p) ? prev.filter((x) => x !== p) : [...prev, p]));
  }

  function updatePlat(p: string, patch: Partial<PlatformDraftState>) {
    setPlatStates((prev) => ({
      ...prev,
      [p]: {
        ...(prev[p] || {
          platform: p,
          style: defaultStyleOf(p),
          title,
          content,
          tags: [...baseTags],
          firstComment: '',
          coverRatio: defaultRatioOf(p),
          coverFormat: globalFormat,
          coverMode: globalCoverMode,
          adapted: false,
        }),
        ...patch,
      },
    }));
  }

  function applyGlobalCoverSettings(format: 'jpg' | 'png' | 'webp', mode: 'cover' | 'contain') {
    setGlobalFormat(format);
    setGlobalCoverMode(mode);
    setPlatStates((prev) => {
      const next = { ...prev };
      for (const p of Object.keys(next)) {
        next[p] = { ...next[p], coverFormat: format, coverMode: mode };
      }
      return next;
    });
  }

  async function runAdaptAll(targetPlatforms?: string[]) {
    const targets = targetPlatforms && targetPlatforms.length > 0 ? targetPlatforms : picked;
    if (targets.length === 0) {
      setErr(isEn ? 'Select at least one platform first' : '请先选择至少一个目标平台');
      return;
    }
    if (!content.trim()) {
      setErr(isEn ? 'Please select a draft or import a local document first' : '请先选取本地文件、选择草稿或填写正文');
      return;
    }
    setErr('');
    setMsg('');
    setAdapting(true);
    try {
      const styleHints: Record<string, string> = {};
      for (const p of targets) {
        styleHints[p] = platStates[p]?.style || defaultStyleOf(p);
      }
      const res: any = await actAdaptMultiPlatform({
        draftId: sourceDraftId || undefined,
        title: title.trim() || (isEn ? 'Untitled' : '未命名稿件'),
        content,
        platforms: targets,
        styleHints,
        baseTags,
      });
      if (!res?.ok || !Array.isArray(res.items)) {
        setErr(res?.error || (isEn ? 'Adaptation failed' : '多平台改写失败'));
        return;
      }
      setPlatStates((prev) => {
        const next = { ...prev };
        for (const it of res.items) {
          const p = it.platform;
          next[p] = {
            ...(next[p] || {
              platform: p,
              coverRatio: it.coverSpec?.ratio || defaultRatioOf(p),
              coverFormat: globalFormat,
              coverMode: globalCoverMode,
            }),
            platform: p,
            style: it.style || next[p]?.style || defaultStyleOf(p),
            title: it.title || title,
            content: it.content || content,
            tags: Array.isArray(it.tags) ? it.tags : baseTags,
            firstComment: it.firstComment || '',
            adapted: true,
            mocked: Boolean(it.mocked),
          };
        }
        return next;
      });
      const anyMock = res.items.some((x: any) => x.mocked);
      setMsg(
        anyMock
          ? (isEn
              ? `Adapted ${res.items.length} platform(s) using built-in rules (configure LLM key in Settings for full AI rewriting)`
              : `已为 ${res.items.length} 个平台生成差异化版本（未配模型时自动走规则适配，配置密钥后将由 AI 深度改写）`)
          : (isEn
              ? `AI adapted ${res.items.length} platform(s) with tailored style, tags, and first comments`
              : `✨ 已为 ${res.items.length} 个平台生成专属风格正文、标题、标签与首评`)
      );
    } catch {
      setErr(isEn ? 'Network error while adapting' : '请求多平台改写失败');
    } finally {
      setAdapting(false);
    }
  }

  function downloadCover(p: string) {
    const pv = coverPreviews[p];
    const st = platStates[p];
    if (!pv?.dataUrl) return;
    const ext = st?.coverFormat || globalFormat;
    const a = document.createElement('a');
    a.href = pv.dataUrl;
    a.download = `cover-${p}-${pv.width}x${pv.height}.${ext}`;
    a.click();
  }

  async function handleCreatePlan() {
    if (picked.length === 0) {
      setErr(isEn ? 'Select at least one platform' : '请至少选择一个平台');
      return;
    }
    if (!content.trim()) {
      setErr(isEn ? 'Content is empty' : '正文不能为空');
      return;
    }
    if (!aigcConfirmed) {
      setErr(isEn ? 'Please confirm AI usage declaration first' : '请先勾选「AI 使用声明」');
      return;
    }
    setErr('');
    setMsg('');
    setCreating(true);
    try {
      let draftId = sourceDraftId;
      if (!draftId) {
        const created: any = await api.post('/api/app/studio/create-draft', {
          mode: 'paste',
          title: title.trim() || localFileName || (isEn ? 'Imported Draft' : '本地导入稿件'),
          text: content,
          platform: picked[0] || 'wechat',
        });
        draftId = created?.draftId || created?.id || '';
        if (!created?.ok || !draftId) {
          setErr(created?.error || (isEn ? 'Failed to save imported file as draft' : '本地文件落库为草稿失败'));
          return;
        }
        setSourceDraftId(draftId);
      }

      const overrides: Record<string, PlatformOverrideInput> = {};
      for (const p of picked) {
        const st = platStates[p];
        if (!st) continue;
        overrides[p] = {
          title: st.title || title,
          content: st.content || content,
          tags: st.tags,
          topics: st.tags,
          firstComment: st.firstComment,
          style: st.style,
          coverRatio: st.coverRatio,
          coverFormat: st.coverFormat,
        };
      }

      const res: any = await actCreatePublishPlan({
        draftId,
        platforms: picked,
        aigcConfirmed,
        overrides,
      });
      if (!res?.ok || !res.planId) {
        setErr(res?.error || (isEn ? 'Failed to create publishing plan' : '创建多平台发布计划失败'));
        return;
      }
      setMsg(
        isEn
          ? `Publishing plan created for ${picked.length} platforms! Extension/API tasks are ready below.`
          : `🚀 已一键生成 ${picked.length} 平台发布计划（含各自专属风格正文、标签与封面规格），下方即可直发或由插件代填！`
      );
      router.refresh();
    } catch {
      setErr(isEn ? 'Network error creating publishing plan' : '创建发布计划请求失败');
    } finally {
      setCreating(false);
    }
  }

  const cur = platStates[activePlat];
  const curPreview = coverPreviews[activePlat];
  const styleOptions = useMemo(() => PLATFORM_STYLES[activePlat] || ['平台原生风格', '干货清单体', '深度长文体', '口语互动体'], [activePlat]);

  return (
    <section className="card">
      <div className="row-between wrap" style={{ gap: 10, marginBottom: 14 }}>
        <div>
          <h2 style={{ margin: 0, fontSize: 16 }}>
            {isEn ? 'Multi-Platform One-Click Publish Workbench' : '🚀 多平台一键发布工作台'}
          </h2>
          <p className="small muted" style={{ margin: '4px 0 0' }}>
            {isEn
              ? 'Import local docs & covers, auto-convert cover aspect ratio/format, tailor style & tags per platform, and dispatch in one click.'
              : '支持一键选取本地文章与封面图，自动转换各平台封面比例与格式，按平台差异化改写风格与标签，一键生成多平台发布任务。'}
          </p>
        </div>
        <div className="row wrap" style={{ gap: 8 }}>
          <input
            ref={docInputRef}
            type="file"
            accept=".md,.markdown,.txt,.html,.htm"
            style={{ display: 'none' }}
            onChange={(e) => {
              handlePickLocalDoc(e.target.files?.[0]);
              e.currentTarget.value = '';
            }}
          />
          <input
            ref={coverInputRef}
            type="file"
            accept="image/png,image/jpeg,image/webp,image/gif"
            style={{ display: 'none' }}
            onChange={(e) => {
              handlePickLocalCover(e.target.files?.[0]);
              e.currentTarget.value = '';
            }}
          />
          <button className="btn btn-sm" onClick={() => docInputRef.current?.click()}>
            {isEn ? '📄 Pick Local File (.md/.txt/.html)' : '📄 选取本地文章 (.md/.txt/.html)'}
          </button>
          <button className="btn btn-sm" onClick={() => coverInputRef.current?.click()}>
            {isEn ? '🖼️ Pick Local Cover Image' : '🖼️ 选取本地封面图'}
          </button>
        </div>
      </div>

      {/* 步骤 1：母稿来源 + 标签 + 封面全局格式 */}
      <div className="grid grid-2" style={{ gap: 14, alignItems: 'start' }}>
        <div className="surface" style={{ padding: 12 }}>
          <div className="row-between wrap" style={{ gap: 8, marginBottom: 8 }}>
            <span className="small" style={{ fontWeight: 600 }}>
              {isEn ? '1. Source Content' : '1. 母稿来源（选草稿或本地导入）'}
            </span>
            {localFileName && <span className="badge badge-brand">📄 {localFileName}</span>}
          </div>

          <div className="row" style={{ gap: 8, marginBottom: 8 }}>
            <select
              className="select"
              value={sourceDraftId}
              onChange={(e) => handleSelectDraft(e.target.value)}
              disabled={loadingDraft}
              style={{ flex: 1 }}
            >
              <option value="">
                {isEn ? '— Select an existing draft (or import local file) —' : '— 选择已有草稿（或点右上角选取本地文件）—'}
              </option>
              {drafts.map((d) => (
                <option key={d.id} value={d.id}>
                  [{platformName(d.platform, lang) || d.platform}] {d.title}
                </option>
              ))}
            </select>
          </div>

          <input
            className="input"
            placeholder={isEn ? 'Master title…' : '母稿标题…'}
            value={title}
            onChange={(e) => setTitle(e.target.value)}
            style={{ marginBottom: 8 }}
          />
          <textarea
            className="textarea"
            rows={5}
            placeholder={isEn ? 'Paste content or pick a local .md / .txt / .html file…' : '粘贴正文，或点击上方「选取本地文章」一键导入 .md / .txt / .html…'}
            value={content}
            onChange={(e) => setContent(e.target.value)}
          />

          {/* 通用基础标签 */}
          <div style={{ marginTop: 10 }}>
            <div className="small muted" style={{ marginBottom: 4 }}>
              {isEn ? 'Base Tags / Topics (merged into each platform)' : '通用标签 / 话题（自动带入各平台并可逐平台精修）'}
            </div>
            <div className="row wrap" style={{ gap: 6, marginBottom: 6 }}>
              {baseTags.map((t) => (
                <span key={t} className="badge badge-gray tag-chip">
                  #{t}
                  <button
                    type="button"
                    className="tag-chip-remove"
                    onClick={() => setBaseTags((prev) => prev.filter((x) => x !== t))}
                    title={isEn ? 'Remove tag' : '移除标签'}
                  >
                    ×
                  </button>
                </span>
              ))}
              {baseTags.length === 0 && <span className="small muted">{isEn ? 'No tags yet' : '暂无标签，AI 改写时也会自动提炼'}</span>}
            </div>
            <div className="row" style={{ gap: 6 }}>
              <input
                className="input"
                placeholder={isEn ? 'Add tag (comma or Enter)…' : '输入标签，回车或逗号分隔添加…'}
                value={tagDraft}
                onChange={(e) => setTagDraft(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') {
                    e.preventDefault();
                    addBaseTag();
                  }
                }}
                style={{ flex: 1, fontSize: 12.5 }}
              />
              <button type="button" className="btn btn-sm" onClick={addBaseTag}>
                {isEn ? 'Add' : '加标签'}
              </button>
            </div>
          </div>
        </div>

        {/* 右侧：本地封面图 + 格式/比例一键转换 + 平台多选 */}
        <div className="stack" style={{ gap: 12 }}>
          <div className="surface" style={{ padding: 12 }}>
            <div className="row-between wrap" style={{ gap: 8, marginBottom: 8 }}>
              <span className="small" style={{ fontWeight: 600 }}>
                {isEn ? '2. Cover Image & Format Converter' : '2. 本地封面图 & 格式/比例自动调换'}
              </span>
              {coverSrcName && <span className="small muted">{coverSrcName}</span>}
            </div>
            <div className="row wrap" style={{ gap: 8, alignItems: 'center' }}>
              <button type="button" className="btn btn-sm" onClick={() => coverInputRef.current?.click()}>
                {coverImgEl ? (isEn ? 'Replace Cover' : '更换封面图') : (isEn ? 'Upload Local Cover' : '选择本地图片')}
              </button>
              <select
                className="select"
                value={globalFormat}
                onChange={(e) => applyGlobalCoverSettings(e.target.value as 'jpg' | 'png' | 'webp', globalCoverMode)}
                style={{ width: 'auto' }}
                title={isEn ? 'Output image format' : '导出图片格式'}
              >
                <option value="jpg">JPG（通用小体积）</option>
                <option value="png">PNG（无损清晰）</option>
                <option value="webp">WebP（极速压缩）</option>
              </select>
              <select
                className="select"
                value={globalCoverMode}
                onChange={(e) => applyGlobalCoverSettings(globalFormat, e.target.value as 'cover' | 'contain')}
                style={{ width: 'auto' }}
                title={isEn ? 'Crop mode' : '适配裁切模式'}
              >
                <option value="cover">{isEn ? 'Center Crop (Fill)' : '智能居中裁切（铺满）'}</option>
                <option value="contain">{isEn ? 'Fit with Padding' : '完整保留原图（留白）'}</option>
              </select>
            </div>
            {!coverImgEl && (
              <p className="small muted" style={{ margin: '8px 0 0' }}>
                {isEn
                  ? 'Upload one image once — we automatically generate 2.35:1 for WeChat, 3:4 for Xiaohongshu, 9:16 for Douyin, and 16:9 for Zhihu/Bilibili.'
                  : '上传一张原图即可自动按各平台尺寸调换：公众号 2.35:1、小红书 3:4、抖音 9:16、知乎/B站 16:9、微博 1:1，并支持随时切换 JPG/PNG/WebP 导出。'}
              </p>
            )}
          </div>

          <div className="surface" style={{ padding: 12 }}>
            <div className="row-between wrap" style={{ gap: 8, marginBottom: 8 }}>
              <span className="small" style={{ fontWeight: 600 }}>
                {isEn ? `3. Target Platforms (${picked.length} selected)` : `3. 选择发布平台（已选 ${picked.length} 个）`}
              </span>
              <button
                type="button"
                className="btn btn-sm btn-primary"
                disabled={adapting || picked.length === 0 || !content.trim()}
                onClick={() => runAdaptAll()}
              >
                {adapting
                  ? (isEn ? 'Adapting…' : '正在按平台风格改写…')
                  : (isEn ? '✨ Adapt Style & Tags for All' : '✨ 一键生成多平台风格与标签')}
              </button>
            </div>
            <div className="row wrap" style={{ gap: 6 }}>
              {ALL_PLATFORMS.map((p) => {
                const on = picked.includes(p);
                const cap = capOf(p);
                return (
                  <button
                    key={p}
                    type="button"
                    className={`btn btn-sm ${on ? 'btn-primary' : ''}`}
                    onClick={() => togglePlatform(p)}
                    title={cap.why}
                  >
                    {platformName(p, lang) || p}
                    <span className="small" style={{ opacity: 0.72, marginLeft: 4 }}>
                      {channelLabel(cap.channel, lang)}
                    </span>
                  </button>
                );
              })}
            </div>
          </div>
        </div>
      </div>

      {/* 步骤 4：逐平台差异化预览、风格切换、标签与封面微调 */}
      {picked.length > 0 && cur && (
        <div className="surface" style={{ padding: 14, marginTop: 14 }}>
          <div className="row-between wrap" style={{ gap: 8, marginBottom: 10 }}>
            <div className="row wrap" style={{ gap: 6 }}>
              {picked.map((p) => {
                const st = platStates[p];
                const isActive = p === activePlat;
                return (
                  <button
                    key={p}
                    type="button"
                    className={`btn btn-sm ${isActive ? 'btn-primary' : ''}`}
                    onClick={() => setActivePlat(p)}
                  >
                    {platformName(p, lang) || p}
                    {st?.adapted && <span style={{ marginLeft: 4 }}>✓</span>}
                  </button>
                );
              })}
            </div>
            <div className="row wrap" style={{ gap: 6 }}>
              <select
                className="select"
                value={cur.style}
                onChange={(e) => updatePlat(activePlat, { style: e.target.value })}
                style={{ width: 'auto', fontSize: 12.5 }}
                title={isEn ? 'Platform writing style' : '该平台改写风格'}
              >
                {styleOptions.map((s) => (
                  <option key={s} value={s}>{s}</option>
                ))}
              </select>
              <button
                type="button"
                className="btn btn-sm"
                disabled={adapting || !content.trim()}
                onClick={() => runAdaptAll([activePlat])}
              >
                {adapting ? (isEn ? 'Rewriting…' : '改写中…') : (isEn ? 'Rewrite This Platform' : '仅重生成当前平台')}
              </button>
              <button
                type="button"
                className="btn btn-sm"
                onClick={() => {
                  const tagLine = cur.tags.length > 0 ? '\n\n' + cur.tags.map((t) => `#${t}`).join(' ') : '';
                  navigator.clipboard?.writeText(`${cur.title}\n\n${cur.content}${tagLine}`);
                  setMsg(isEn ? 'Copied title, body and hashtags' : `已复制 ${platformName(activePlat, lang)} 专属标题、正文与标签`);
                }}
              >
                {isEn ? 'Copy Full Post' : '复制含标签全文'}
              </button>
            </div>
          </div>

          <div className="grid grid-2" style={{ gap: 14, alignItems: 'start' }}>
            {/* 左：当前平台标题、正文、标签、首评 */}
            <div className="stack" style={{ gap: 8 }}>
              <div>
                <div className="row-between small muted" style={{ marginBottom: 4 }}>
                  <span>{isEn ? 'Platform Title' : `${platformName(activePlat, lang)} 专属标题`}</span>
                  <span>{(cur.title || '').length} {isEn ? 'chars' : '字'}</span>
                </div>
                <input
                  className="input"
                  value={cur.title}
                  onChange={(e) => updatePlat(activePlat, { title: e.target.value })}
                  placeholder={isEn ? 'Tailored title…' : '输入或 AI 生成该平台专属标题…'}
                />
              </div>

              <div>
                <div className="row-between small muted" style={{ marginBottom: 4 }}>
                  <span>{isEn ? 'Platform Content' : `专属正文（${cur.style}）`}</span>
                  <span>{(cur.content || '').length} {isEn ? 'chars' : '字'}</span>
                </div>
                <textarea
                  className="textarea"
                  rows={7}
                  value={cur.content}
                  onChange={(e) => updatePlat(activePlat, { content: e.target.value })}
                />
              </div>

              {/* 平台标签管理 */}
              <div>
                <div className="row-between small muted" style={{ marginBottom: 4 }}>
                  <span>{isEn ? 'Platform Tags / Hashtags' : '平台标签 / 话题（发给插件与复制时自动携带）'}</span>
                  {cur.tags.length > 0 && (
                    <button
                      type="button"
                      className="btn btn-sm btn-ghost"
                      style={{ padding: '0 6px', height: 20, fontSize: 11.5 }}
                      onClick={() => {
                        navigator.clipboard?.writeText(cur.tags.map((t) => `#${t}`).join(' '));
                        setMsg(isEn ? 'Tags copied' : '已复制当前平台全部 #标签');
                      }}
                    >
                      {isEn ? 'Copy #tags' : '复制 #标签'}
                    </button>
                  )}
                </div>
                <div className="row wrap" style={{ gap: 6, marginBottom: 6 }}>
                  {cur.tags.map((t) => (
                    <span key={t} className="badge badge-brand tag-chip">
                      #{t}
                      <button
                        type="button"
                        className="tag-chip-remove"
                        onClick={() => updatePlat(activePlat, { tags: cur.tags.filter((x) => x !== t) })}
                      >
                        ×
                      </button>
                    </span>
                  ))}
                  {cur.tags.length === 0 && <span className="small muted">{isEn ? 'No tags yet' : '暂无标签'}</span>}
                </div>
                <div className="row" style={{ gap: 6 }}>
                  <input
                    className="input"
                    placeholder={isEn ? 'Add platform tag…' : '添加该平台专属标签，回车确认…'}
                    value={platTagInput}
                    onChange={(e) => setPlatTagInput(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') {
                        e.preventDefault();
                        const clean = platTagInput.replace(/^[#＃]+/, '').trim();
                        if (clean) {
                          updatePlat(activePlat, { tags: Array.from(new Set([...cur.tags, clean])).slice(0, 12) });
                          setPlatTagInput('');
                        }
                      }
                    }}
                    style={{ flex: 1, fontSize: 12.5 }}
                  />
                  <button
                    type="button"
                    className="btn btn-sm"
                    onClick={() => {
                      const clean = platTagInput.replace(/^[#＃]+/, '').trim();
                      if (clean) {
                        updatePlat(activePlat, { tags: Array.from(new Set([...cur.tags, clean])).slice(0, 12) });
                        setPlatTagInput('');
                      }
                    }}
                  >
                    +
                  </button>
                </div>
              </div>

              <div>
                <div className="small muted" style={{ marginBottom: 4 }}>
                  {isEn ? 'Pinned First Comment (optional)' : '置顶首评 / 互动引导（可选）'}
                </div>
                <input
                  className="input"
                  value={cur.firstComment}
                  onChange={(e) => updatePlat(activePlat, { firstComment: e.target.value })}
                  placeholder={isEn ? 'Optional comment to spark discussion…' : '如：评论区扣 1 领取完整清单…'}
                  style={{ fontSize: 12.5 }}
                />
              </div>
            </div>

            {/* 右：当前平台封面图比例/格式切换与实时预览 */}
            <div className="card" style={{ padding: 12 }}>
              <div className="row-between wrap" style={{ gap: 6, marginBottom: 8 }}>
                <span className="small" style={{ fontWeight: 600 }}>
                  {isEn ? 'Platform Cover Spec & Preview' : `${platformName(activePlat, lang)} 封面格式调换`}
                </span>
                {curPreview?.dataUrl && (
                  <button type="button" className="btn btn-sm btn-primary" onClick={() => downloadCover(activePlat)}>
                    {isEn ? `Download .${cur.coverFormat}` : `下载 .${cur.coverFormat.toUpperCase()} (${curPreview.kb}KB)`}
                  </button>
                )}
              </div>

              <div className="row wrap" style={{ gap: 6, marginBottom: 10 }}>
                <select
                  className="select"
                  value={cur.coverRatio}
                  onChange={(e) => updatePlat(activePlat, { coverRatio: e.target.value })}
                  style={{ flex: 1, fontSize: 12 }}
                >
                  {Object.entries(COVER_PRESETS).map(([k, v]) => (
                    <option key={k} value={k}>{v.label}</option>
                  ))}
                </select>
                <select
                  className="select"
                  value={cur.coverFormat}
                  onChange={(e) => updatePlat(activePlat, { coverFormat: e.target.value as 'jpg' | 'png' | 'webp' })}
                  style={{ width: 'auto', fontSize: 12 }}
                >
                  <option value="jpg">JPG</option>
                  <option value="png">PNG</option>
                  <option value="webp">WebP</option>
                </select>
                <select
                  className="select"
                  value={cur.coverMode}
                  onChange={(e) => updatePlat(activePlat, { coverMode: e.target.value as 'cover' | 'contain' })}
                  style={{ width: 'auto', fontSize: 12 }}
                >
                  <option value="cover">{isEn ? 'Crop' : '裁切铺满'}</option>
                  <option value="contain">{isEn ? 'Fit' : '留白完整'}</option>
                </select>
              </div>

              {curPreview?.dataUrl ? (
                <div className="cover-preview-stage">
                  <img
                    src={curPreview.dataUrl}
                    alt={`${activePlat} cover`}
                    style={{ maxWidth: '100%', maxHeight: 260, borderRadius: 6, objectFit: 'contain' }}
                  />
                  <div className="small muted" style={{ marginTop: 6 }}>
                    {curPreview.width}×{curPreview.height} · {cur.coverRatio} · {cur.coverFormat.toUpperCase()} · {curPreview.kb} KB
                  </div>
                </div>
              ) : (
                <div
                  onClick={() => coverInputRef.current?.click()}
                  className="cover-dropzone"
                >
                  <div className="small" style={{ fontWeight: 600 }}>
                    {isEn ? 'Click to upload local cover image' : '点击选取本地封面图'}
                  </div>
                  <div className="small muted" style={{ marginTop: 4 }}>
                    {COVER_PRESETS[cur.coverRatio]?.label || cur.coverRatio} · {cur.coverFormat.toUpperCase()}
                  </div>
                </div>
              )}
            </div>
          </div>
        </div>
      )}

      {/* 底部：AIGC 确认 + 一键生成发布计划 */}
      <div className="row-between wrap" style={{ gap: 12, marginTop: 14, paddingTop: 12, borderTop: '1px solid var(--border)' }}>
        <label className="small" style={{ display: 'flex', gap: 8, alignItems: 'center', cursor: 'pointer' }}>
          <input type="checkbox" checked={aigcConfirmed} onChange={(e) => setAigcConfirmed(e.target.checked)} />
          <span>
            {isEn
              ? 'I confirm the content complies with platform AI usage & declaration rules.'
              : '我已确认内容符合各平台 AI 辅助创作声明与合规规范'}
          </span>
        </label>
        <button
          type="button"
          className="btn btn-primary"
          disabled={creating || !aigcConfirmed || picked.length === 0 || !content.trim()}
          onClick={handleCreatePlan}
        >
          {creating
            ? (isEn ? 'Creating Plan…' : '正在生成多平台发布计划…')
            : (isEn ? `🚀 Create ${picked.length}-Platform Publish Plan` : `🚀 一键生成 ${picked.length} 平台发布计划`)}
        </button>
      </div>

      {(msg || err) && (
        <div className={`banner ${err ? 'error' : 'ok'}`} style={{ marginTop: 12 }}>
          <span>{err || msg}</span>
        </div>
      )}
    </section>
  );
}
