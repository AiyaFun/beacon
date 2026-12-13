'use client';

import { useState, useTransition } from 'react';
import { actPlatformSendCode, actPlatformVerifyCode, actRequestCode, actVerifyCode } from './actions';
import { useI18n } from '@/lib/i18n';

// invite 由 /login?invite=<token> 经服务端校验后传入；带上它则登录即加入受邀工作区。
export type InviteHint = { token: string; tenantName: string; roleLabel: string; targeted: boolean };

// next：登录后回到哪一页（游客接力，已由服务端 safeNextPath 清洗过）；ref：邀请码；
// isNew 为真且没有 next 时去 /onboarding（十分钟开场向导），否则回首页。
export function LoginForm({
  invite,
  wxError,
  next,
  referral,
}: {
  invite?: InviteHint | null;
  wechatEnabled?: boolean;
  wxError?: string;
  next?: string | null;
  // 叫 referral 不叫 ref：ref 是 React 保留的特殊 prop，传给客户端组件会当场炸
  referral?: string | null;
}) {
  const { lang } = useI18n();
  const isEn = lang === 'en';
  const landing = (isNew: boolean) => next ?? (isNew ? '/onboarding' : '/');

  // ── 统一账号内嵌态（手机号 / 邮箱）──
  const [account, setAccount] = useState('');
  const [platformCode, setPlatformCode] = useState('');
  const [platformCooldown, setPlatformCooldown] = useState(0);
  const [platformSending, setPlatformSending] = useState(false);
  const [platformNeedFallback, setPlatformNeedFallback] = useState(false);

  // ── 邀请流本地手机号态 ──
  const [phone, setPhone] = useState('');
  const [code, setCode] = useState('');
  const [step, setStep] = useState<'phone' | 'code'>('phone');
  const [cooldown, setCooldown] = useState(0);

  const [msg, setMsg] = useState('');
  const [devCode, setDevCode] = useState('');
  const [consent, setConsent] = useState(false);
  const [pending, start] = useTransition();

  function startCooldown(setter: React.Dispatch<React.SetStateAction<number>>) {
    setter(60);
    const timer = setInterval(() => {
      setter((c) => {
        if (c <= 1) {
          clearInterval(timer);
          return 0;
        }
        return c - 1;
      });
    }, 1000);
  }

  async function sendPlatformCode() {
    const trimmed = account.trim();
    if (!trimmed) {
      setMsg(isEn ? 'Please enter your phone number or email' : '请输入手机号或邮箱');
      return;
    }
    setMsg('');
    setPlatformNeedFallback(false);
    setPlatformSending(true);
    try {
      const r = await actPlatformSendCode(trimmed);
      if (r.ok) {
        startCooldown(setPlatformCooldown);
        if (r.devCode) {
          setDevCode(String(r.devCode));
          setPlatformCode(String(r.devCode));
        }
      } else {
        if (r.reason === 'APP_CHECK_REQUIRED') {
          setPlatformNeedFallback(true);
          setMsg(isEn ? 'Security check required. Please continue via YunCi Unified Login page.' : '当前需要人机验证，请点击下方「前往云磁安全页登录」完成验证');
        } else {
          setMsg(r.error ?? r.message ?? (isEn ? 'Failed to send code' : '发送验证码失败'));
        }
      }
    } catch {
      setMsg(isEn ? 'Network error, please try again' : '网络异常，请稍后重试');
    } finally {
      setPlatformSending(false);
    }
  }

  function submitPlatformLogin(e: React.FormEvent) {
    e.preventDefault();
    const trimmed = account.trim();
    const trimmedCode = platformCode.trim();
    if (!trimmed) {
      setMsg(isEn ? 'Please enter your phone number or email' : '请输入手机号或邮箱');
      return;
    }
    if (trimmedCode.length < 4) {
      setMsg(isEn ? 'Please enter the verification code' : '请输入 6 位验证码');
      return;
    }
    if (!consent) {
      setMsg(isEn ? 'Please read and agree to the Privacy Policy and Terms of Service' : '请先阅读并同意《隐私政策》和《服务条款》');
      return;
    }
    setMsg('');
    start(async () => {
      const r = await actPlatformVerifyCode(trimmed, trimmedCode, consent, next ?? null);
      if (r.ok) {
        const dest = (typeof r.redirectTo === 'string' && r.redirectTo.startsWith('/') && !r.redirectTo.startsWith('//'))
          ? r.redirectTo
          : '/';
        window.location.replace(dest);
      } else {
        setMsg(r.error ?? r.message ?? (isEn ? 'Login failed' : '登录失败，请重试'));
      }
    });
  }

  function sendCode() {
    if (!consent) {
      setMsg(isEn ? 'Please read and agree to the Privacy Policy and Terms of Service' : '请先阅读并同意隐私政策与服务条款');
      return;
    }
    setMsg('');
    start(async () => {
      const r = await actRequestCode(phone);
      if (r.ok) {
        setStep('code');
        startCooldown(setCooldown);
        const hint = r.devHint ?? r.devCode;
        if (hint) {
          setDevCode(hint);
          setCode(hint);
        }
      } else {
        setMsg(r.error ?? r.message ?? (isEn ? 'Failed to send' : '发送失败'));
      }
    });
  }

  function verify() {
    if (!consent) {
      setMsg(isEn ? 'Please read and agree to the Privacy Policy and Terms of Service' : '请先阅读并同意隐私政策与服务条款');
      return;
    }
    setMsg('');
    start(async () => {
      const r = await actVerifyCode(phone, code, invite?.token, consent, referral ?? null, next ?? null);
      if (r.ok) {
        const dest = (typeof r.redirectTo === 'string' && r.redirectTo.startsWith('/') && !r.redirectTo.startsWith('//'))
          ? r.redirectTo
          : landing(Boolean(r.isNewUser ?? r.isNew));
        window.location.replace(dest);
      } else {
        setMsg(r.error ?? r.message ?? (isEn ? 'Login failed' : '登录失败'));
      }
    });
  }

  const consentRow = (
    <label className="row" style={{ gap: 8, cursor: 'pointer', userSelect: 'none', alignItems: 'center' }}>
      <input
        type="checkbox"
        checked={consent}
        onChange={(e) => {
          setConsent(e.target.checked);
          if (e.target.checked && msg.includes('同意')) setMsg('');
        }}
      />
      <span className="small">
        {isEn ? 'I have read and agree to ' : '我已阅读并同意'}
        <a href="/legal/privacy" target="_blank" rel="noopener" style={{ color: 'var(--brand)' }}>
          {isEn ? 'Privacy Policy' : '《隐私政策》'}
        </a>
        {isEn ? ' and ' : '和'}
        <a href="/legal/terms" target="_blank" rel="noopener" style={{ color: 'var(--brand)' }}>
          {isEn ? 'Terms of Service' : '《服务条款》'}
        </a>
      </span>
    </label>
  );

  // ── 默认视图：原生内嵌云磁统一账号登录（手机号/邮箱验证码 + 微信扫码）──
  if (!invite) {
    return (
      <form className="stack" style={{ gap: 14 }} onSubmit={submitPlatformLogin}>
        <div className="field">
          <label className="field-label">{isEn ? 'Phone or Email' : '手机号 / 邮箱'}</label>
          <input
            className="input"
            type="text"
            autoComplete="username"
            placeholder={isEn ? 'Phone number or email' : '手机号 / 邮箱'}
            value={account}
            onChange={(e) => setAccount(e.target.value)}
          />
        </div>

        <div className="field">
          <label className="field-label">{isEn ? 'Verification Code' : '验证码'}</label>
          <div className="row" style={{ gap: 8 }}>
            <input
              className="input"
              inputMode="numeric"
              autoComplete="one-time-code"
              placeholder={isEn ? '6-digit code' : '6 位验证码'}
              value={platformCode}
              maxLength={6}
              onChange={(e) => setPlatformCode(e.target.value.replace(/\D/g, ''))}
            />
            <button
              type="button"
              className="btn-code"
              onClick={sendPlatformCode}
              disabled={platformSending || platformCooldown > 0}
            >
              {platformSending
                ? (isEn ? 'Sending…' : '发送中…')
                : platformCooldown > 0
                  ? `${platformCooldown}s`
                  : (isEn ? 'Get Code' : '获取验证码')}
            </button>
          </div>
          {devCode && (
            <div className="small muted" style={{ marginTop: 6 }}>
              {isEn ? 'Dev mode code: ' : '开发模式验证码：'}<b className="mono">{devCode}</b>{isEn ? ' (auto-filled)' : '（已自动填入）'}
            </div>
          )}
        </div>

        {consentRow}

        {msg && <div className="small" style={{ color: 'var(--red)' }}>{msg}</div>}
        {wxError && <div className="small" style={{ color: 'var(--red)', textAlign: 'center' }}>{wxError}</div>}

        {platformNeedFallback && (
          <a
            href="/api/app/auth/platform-login"
            className="btn-auth-outline"
            style={{ color: 'var(--accent)' }}
          >
            {isEn ? 'Continue on YunCi Security Page' : '前往云磁安全页登录'}
          </a>
        )}

        <button
          type="submit"
          className="btn-auth-primary"
          disabled={pending}
        >
          {pending ? (isEn ? 'Logging in…' : '登录中…') : (isEn ? 'Log in / Sign up' : '登录 / 注册')}
        </button>

        <div className="login-divider">
          <span>{isEn ? 'Other ways' : '其他方式'}</span>
        </div>

        <a
          href="/api/app/auth/platform-login?provider=wechat"
          className="btn-auth-outline"
          onClick={(e) => {
            if (!consent) {
              e.preventDefault();
              setMsg(isEn ? 'Please read and agree to the Privacy Policy and Terms of Service' : '请先阅读并同意《隐私政策》和《服务条款》');
            }
          }}
        >
          <svg viewBox="0 0 24 24" width="18" height="18" fill="#07C160">
            <path d="M8.691 2.188C3.891 2.188 0 5.476 0 9.534c0 2.22 1.174 4.142 3.016 5.49a.58.58 0 0 1 .218.636l-.366 1.394a.37.37 0 0 0 .506.422l1.724-.862a.833.833 0 0 1 .608-.063 10.15 10.15 0 0 0 2.985.446c.329 0 .653-.02.974-.052a5.94 5.94 0 0 1-.253-1.726c0-3.562 3.222-6.452 7.196-6.452.347 0 .687.027 1.022.067C16.888 4.68 13.095 2.188 8.691 2.188zm-2.8 4.17a1.07 1.07 0 1 1 0 2.14 1.07 1.07 0 0 1 0-2.14zm5.617 0a1.07 1.07 0 1 1 0 2.14 1.07 1.07 0 0 1 0-2.14zM16.608 9.82c-3.47 0-6.283 2.514-6.283 5.615 0 3.103 2.812 5.616 6.283 5.616.667 0 1.312-.1 1.923-.277a.7.7 0 0 1 .508.05l1.4.7a.306.306 0 0 0 .42-.35l-.298-1.134a.484.484 0 0 1 .182-.53C22.32 18.3 23.29 16.62 23.29 15.436c0-3.101-2.99-5.616-6.682-5.616zm-2.15 3.39a.903.903 0 1 1 0 1.806.903.903 0 0 1 0-1.807zm4.3 0a.903.903 0 1 1 0 1.806.903.903 0 0 1 0-1.807z"/>
          </svg>
          {isEn ? 'Log in with WeChat QR' : '微信扫码登录'}
        </a>

        <div className="small muted" style={{ textAlign: 'center', lineHeight: 1.5 }}>
          {isEn
            ? 'YunCi Unified Account · New users get 30 days Standard tier (200 AI credits/day)'
            : '云磁统一账号 · 未注册将自动创建账号，注册即送 30 天标准版（AI 额度 200 次/天）'}
        </div>
      </form>
    );
  }

  // ── 邀请流：手机验证码视图（定向邀请按手机号核身）──
  return (
    <div className="stack" style={{ gap: 14 }}>
      <div className="field">
        <label className="field-label">{isEn ? 'Phone Number' : '手机号'}</label>
        <input
          className="input"
          inputMode="numeric"
          placeholder={isEn ? 'Enter phone number' : '请输入手机号'}
          value={phone}
          maxLength={11}
          onChange={(e) => setPhone(e.target.value.replace(/\D/g, ''))}
          disabled={step === 'code'}
        />
      </div>

      {step === 'code' && (
        <div className="field">
          <label className="field-label">{isEn ? 'Verification Code' : '验证码'}</label>
          <div className="row" style={{ gap: 8 }}>
            <input
              className="input"
              inputMode="numeric"
              placeholder={isEn ? '6-digit code' : '6 位验证码'}
              value={code}
              maxLength={6}
              onChange={(e) => setCode(e.target.value.replace(/\D/g, ''))}
            />
            <button className="btn btn-sm" onClick={sendCode} disabled={pending || cooldown > 0} style={{ whiteSpace: 'nowrap' }}>
              {cooldown > 0 ? `${cooldown}s` : (isEn ? 'Resend' : '重新发送')}
            </button>
          </div>
          {devCode && (
            <div className="small muted" style={{ marginTop: 6 }}>
              {isEn ? 'Dev mode code: ' : '开发模式验证码：'}<b className="mono">{devCode}</b>{isEn ? ' (auto-filled)' : '（已自动填入）'}
            </div>
          )}
        </div>
      )}

      {msg && <div className="small" style={{ color: 'var(--red)' }}>{msg}</div>}

      {consentRow}

      {step === 'phone' ? (
        <button className="btn btn-primary" onClick={sendCode} disabled={pending || phone.length !== 11 || !consent}>
          {pending ? (isEn ? 'Sending…' : '发送中…') : (isEn ? 'Get Code' : '获取验证码')}
        </button>
      ) : (
        <button className="btn btn-primary" onClick={verify} disabled={pending || code.length !== 6 || !consent}>
          {pending
            ? (isEn ? 'Joining…' : '加入中…')
            : (isEn ? 'Verify & Join Workspace' : '验证并加入工作区')}
        </button>
      )}

      <div className="small muted" style={{ textAlign: 'center' }}>
        {isEn
          ? `Once verified, you will join ${invite.tenantName} as ${invite.roleLabel}`
          : `验证通过后将以${invite.roleLabel}身份加入${invite.tenantName}`}
      </div>

      {wxError && (
        <div className="small" style={{ color: 'var(--red)', textAlign: 'center' }}>{wxError}</div>
      )}
    </div>
  );
}
