import React, { useState, useTransition } from 'react';
import Link from 'next/link';
import { useI18n } from '@/lib/i18n';
import { PLATFORM_LIST, platformName } from '@/lib/constants';
import { PublicHeader } from '@/components/PublicHeader';

type Kind = 'account' | 'comment' | 'site';

export default function DataRequestView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  const [kind, setKind] = useState<Kind>('account');
  const [platform, setPlatform] = useState('');
  const [handle, setHandle] = useState('');
  const [commentText, setCommentText] = useState('');
  const [contact, setContact] = useState('');
  const [reason, setReason] = useState('');
  const [done, setDone] = useState(false);
  const [error, setError] = useState('');
  const [pending, start] = useTransition();

  const isComment = kind === 'comment';
  const isSite = kind === 'site';

  const submit = () => {
    setError('');
    start(async () => {
      try {
        const res = await fetch('/api/legal/data-removal', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ platform, handle, contact, reason, kind, commentText }),
        });
        const data = await res.json().catch(() => ({}));
        if (res.ok && data.ok) {
          setDone(true);
        } else {
          setError(data.error || (isEn ? 'Submission failed, please try again later' : '提交失败，请稍后再试'));
        }
      } catch (err: any) {
        setError(err.message || (isEn ? 'Network error' : '网络请求失败，请稍后再试'));
      }
    });
  };

  return (
    <div className="public-page">
      <PublicHeader />
      <main className="legal-shell">
        <article className="card legal-card legal-article">
      <h1>{isEn ? 'Data Removal Request' : '被监控账号移除申请'}</h1>
      <p className="small muted">
        {isEn
          ? 'Pursuant to Personal Information Protection Law · Right to Refuse'
          : '依据《中华人民共和国个人信息保护法》· 权利人拒绝权'}
      </p>

      <h2>{isEn ? 'About Our Data Sources' : '关于我们的数据来源'}</h2>
      <p>
        {isEn ? (
          <>
            Beacon&apos;s competitor monitoring features only collect <b>publicly published</b> profile information and post metadata
            (such as public handle, bio, post titles, and engagement stats) to provide content benchmarking for our users.
            In addition, users may manually extract <b>displayed</b> comment text from public comment sections (excluding any commenter identity data).
            This content has two purposes: <b>comment text</b> is stored for up to 90 days for user reading and word frequency analysis before <b>automatic physical deletion</b>;
            questions asked by <b>two or more</b> individuals may be retained as topic inspirations. Neither enters AI training corpora, nor are they exported.
            We do not collect private messages, drafts, backend data, or store any third-party platform credentials.
          </>
        ) : (
          <>
            烽火台的竞对监控功能仅采集各平台<b>已公开发布</b>的账号主页信息与作品数据
            （如公开昵称、简介、公开作品的标题与互动量），用于向我们的用户提供内容对标分析。
            此外，用户可手动提取作品评论区中<b>已显示</b>的评论文本（不含评论者任何身份信息）。
            这部分内容有两个去处：<b>评论正文</b>逐条留存供该用户阅读与词频统计，<b>最长 90 天后自动物理删除</b>；
            其中被<b>两人以上</b>问过的提问短句另外进入选题参考。两者都不进入任何 AI 生成语料、不导出。
            我们不采集任何非公开信息，不获取私信、草稿、后台数据，也不托管任何平台的登录凭证。
          </>
        )}
      </p>

      <h2>{isEn ? 'Your Rights' : '你的权利'}</h2>
      <p>
        {isEn ? (
          <>
            If you are the owner or authorized representative of a monitored account or website, you have the right to request that we stop collecting and remove previously collected public information
            (including <b>comment text and topic questions</b> extracted from your posts—both will be deleted together).
            Please fill out the form below. We will verify and process your request, during which new data collection for the target will be paused.
          </>
        ) : (
          <>
            如果你是被监控账号的主体或其合法授权代表，你有权要求我们停止采集并移除已收集的相关公开信息
            （含从您作品评论区提取的<b>评论正文与提问短句</b>——两者会一并删除，不是只删其中一种）。
            请填写下方表单，我们会在核实后处理，核实期间暂停对该账号的新增采集。
          </>
        )}
      </p>

      {done ? (
        <div className="card" style={{ padding: 20, background: 'var(--surface-2)', boxShadow: 'none', textAlign: 'center' }}>
          <div style={{ fontSize: 32, marginBottom: 8 }}>✅</div>
          <div style={{ fontWeight: 600, marginBottom: 6 }}>{isEn ? 'Request Received' : '申请已收到'}</div>
          <div className="small muted" style={{ lineHeight: 1.7 }}>
            {isEn ? (
              <>
                We will verify and process your request within 15 business days. Results will be communicated to your provided contact.
                {isComment
                  ? ' Upon verification, we will delete the specific comment text you indicated; this request does not affect other processing for the creator.'
                  : isSite
                    ? ' Upon verification, we will stop crawling this domain and delete data extracted from it.'
                    : ' During verification, new data collection for this account will be suspended.'}
              </>
            ) : (
              <>
                我们将在 15 个工作日内核实并处理，处理结果会通过你留下的联系方式回复。
                {isComment
                  ? '核实后我们会删除你指明的那条评论正文；这条申请不影响对该作品作者的其他处理。'
                  : '核实期间会暂停对该账号的新增采集。'}
              </>
            )}
          </div>
        </div>
      ) : (
        <div className="card" style={{ padding: 20, background: 'var(--surface-2)', boxShadow: 'none' }}>
          <div className="stack" style={{ gap: 14 }}>
            <div className="field">
              <label className="field-label">
                {isEn ? 'Requesting as' : '你是以什么身份提出'} <span style={{ color: 'var(--red)' }}>*</span>
              </label>
              <select
                className="input"
                value={kind}
                onChange={(e) => {
                  setKind(e.target.value as Kind);
                  setError('');
                }}
              >
                <option value="account">
                  {isEn
                    ? 'I am the owner of a monitored account (stop collecting and delete all account data)'
                    : '我是被监控账号的权利人（停止采集并删除该账号的全部数据）'}
                </option>
                <option value="comment">
                  {isEn
                    ? 'I commented on someone else’s post and want my comment removed'
                    : '我在别人的作品下留过言，要求删除我自己的那条评论'}
                </option>
                <option value="site">
                  {isEn
                    ? 'I am a website owner requesting you stop crawling my site'
                    : '我是某个网站的权利人，要求不要再抓取我的站'}
                </option>
              </select>
              <div className="small muted" style={{ marginTop: 6, lineHeight: 1.7 }}>
                {isEn ? (
                  isComment
                    ? 'Deletes only the specific comment text you indicate. Will not affect the post author or stop monitoring that creator.'
                    : isSite
                      ? 'Upon verification, stops crawling this domain (including subdomains) and deletes data collected from it. User recipes targeting this domain will be deactivated.'
                      : 'Upon verification, stops monitoring this account across all platforms and deletes collected profiles, posts, subscription relations, and cached comments.'
                ) : (
                  isComment
                    ? '只删你指明的那一条评论正文。不会影响作品作者，也不会停止对该作者的采集——那是另一个人的事，不能由你的申请决定。'
                    : isSite
                      ? '核实后会停止抓取这个域名（含它的子域），并删除已经从它页面上取到的数据。用户为它建的采集配方会被停用而不是删除。'
                      : '核实后会停止全平台对该账号的采集，并删除已收集的档案、作品数据、订阅关系与其作品评论区留存的内容。'
                )}
              </div>
            </div>

            {!isSite && (
              <div className="field">
                <label className="field-label">
                  {isEn ? 'Platform' : '所在平台'} <span style={{ color: 'var(--red)' }}>*</span>
                </label>
                <select className="input" value={platform} onChange={(e) => setPlatform(e.target.value)}>
                  <option value="">{isEn ? 'Please select…' : '请选择…'}</option>
                  {PLATFORM_LIST.map((p) => (
                    <option key={p.key} value={p.key}>{platformName(p.key, lang)}</option>
                  ))}
                </select>
              </div>
            )}

            <div className="field">
              <label className="field-label">
                {isEn
                  ? (isComment ? 'Link to Post Containing Comment' : isSite ? 'Your Website Domain' : 'Monitored Account Link / Handle')
                  : (isComment ? '评论所在的作品链接' : isSite ? '你的网站域名' : '被监控账号主页链接 / 标识')}{' '}
                <span style={{ color: 'var(--red)' }}>*</span>
              </label>
              <input
                className="input"
                placeholder={isEn
                  ? (isComment ? 'URL of the video, note, or article where you commented'
                    : isSite ? 'e.g. example.com (main domain, subdomains will be included)'
                      : 'e.g. Profile URL or username to help us locate it')
                  : (isComment ? '你留言的那条视频 / 笔记 / 文章的链接'
                    : isSite ? '如 example.com（写主域名即可，子域一并停止）'
                      : '如账号主页 URL 或用户名，便于我们定位')}
                value={handle}
                onChange={(e) => setHandle(e.target.value)}
                maxLength={200}
              />
            </div>

            {isComment && (
              <div className="field">
                <label className="field-label">
                  {isEn ? 'Original Comment Text' : '你那条评论的原文'} <span style={{ color: 'var(--red)' }}>*</span>
                </label>
                <textarea
                  className="textarea"
                  rows={3}
                  placeholder={isEn ? 'Quote the exact words you wrote to help us pinpoint it (max 300 chars)' : '照抄你写的那句话，我们靠它精确定位要删的那一条（最多 300 字）'}
                  value={commentText}
                  onChange={(e) => setCommentText(e.target.value)}
                  maxLength={300}
                />
                <div className="small muted" style={{ marginTop: 6 }}>
                  {isEn
                    ? 'We do not store commenter nicknames, avatars, or user IDs, so we cannot search by user—we match by exact text. Please match the original as closely as possible.'
                    : '我们不保存评论者的昵称、头像、用户 ID 等任何身份信息，因此无法按「谁写的」检索——只能按这句话的原文来找。请尽量与原文一致。'}
                </div>
              </div>
            )}

            <div className="field">
              <label className="field-label">
                {isEn ? 'Your Contact Info' : '你的联系方式'} <span style={{ color: 'var(--red)' }}>*</span>
              </label>
              <input
                className="input"
                placeholder={isEn ? 'Email or phone number for response' : '邮箱或手机号，用于回复处理结果'}
                value={contact}
                onChange={(e) => setContact(e.target.value)}
                maxLength={100}
              />
            </div>

            <div className="field">
              <label className="field-label">{isEn ? 'Additional Explanation (Optional)' : '补充说明（选填）'}</label>
              <textarea
                className="textarea"
                rows={3}
                placeholder={isEn ? 'e.g. Your relationship to the account or specific removal requests' : '如你与该账号的关系、移除诉求等'}
                value={reason}
                onChange={(e) => setReason(e.target.value)}
                maxLength={1000}
              />
            </div>

            <div className="row" style={{ gap: 12, alignItems: 'center' }}>
              <button
                className="btn btn-primary"
                onClick={submit}
                disabled={
                  pending ||
                  (!isSite && !platform) ||
                  !handle.trim() ||
                  !contact.trim() ||
                  (isComment && commentText.trim().length < 5)
                }
              >
                {pending
                  ? (isEn ? 'Submitting…' : '提交中…')
                  : isComment
                    ? (isEn ? 'Submit Comment Deletion Request' : '提交评论删除申请')
                    : (isEn ? 'Submit Removal Request' : '提交移除申请')}
              </button>
              {error && <span className="small" style={{ color: 'var(--red)' }}>{error}</span>}
            </div>
          </div>
        </div>
      )}

      <p className="small muted" style={{ marginTop: 16 }}>
        {isEn
          ? 'By submitting, you confirm that you hold legitimate rights to the specified account or website. We may request further verification to prevent misuse.'
          : '提交即表示你确认对所填账号享有相应权利。为防止冒用，我们可能需要进一步核实你的身份。'}
      </p>

      <div className="legal-nav" style={{ marginTop: 32, paddingTop: 16, borderTop: '1px solid var(--surface-2)' }}>
        <Link href="/legal/privacy">{isEn ? 'Privacy Policy →' : '隐私政策 →'}</Link>
        <span style={{ margin: '0 8px', color: 'var(--muted, #94a3b8)' }}>·</span>
        <Link href="/legal/terms">{isEn ? 'Terms of Service →' : '服务条款 →'}</Link>
      </div>
        </article>
      </main>
    </div>
  );
}
