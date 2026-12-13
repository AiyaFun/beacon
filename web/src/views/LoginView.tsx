import React, { useState, useEffect } from 'react';
import { useI18n } from '@/lib/i18n';
import { LoginForm } from '../app/login/LoginForm';
import { GuestButton } from '../app/login/GuestButton';
import { PromoCarousel } from '../app/login/PromoCarousel';
import { LanguageSwitcher } from '@/components/LanguageSwitcher';

export default function LoginView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  const [authInfo, setAuthInfo] = useState<{
    invite: { token: string; roleLabel: string; tenantName: string; targeted: boolean } | null;
    inviteInvalid: boolean;
    wechatEnabled: boolean;
    oaOnly: boolean;
    next: string | null;
    ref: string | null;
    err: string | null;
  }>({
    invite: null,
    inviteInvalid: false,
    wechatEnabled: true,
    oaOnly: false,
    next: null,
    ref: null,
    err: null,
  });

  useEffect(() => {
    if (typeof window === 'undefined') return;
    const sp = new URLSearchParams(window.location.search);
    const invite = sp.get('invite');
    const next = sp.get('next');
    const ref = sp.get('ref');
    const err = sp.get('err');
    const safeNext = next && next.startsWith('/') && !next.startsWith('//') ? next : null;
    setAuthInfo((prev) => ({
      ...prev,
      next: safeNext,
      ref,
      err,
      invite: invite ? { token: invite, roleLabel: '成员', tenantName: '团队', targeted: false } : null,
    }));
    const q = new URLSearchParams();
    if (invite) q.set('invite', invite);
    fetch(`/api/app/auth/info${q.toString() ? `?${q.toString()}` : ''}`, { credentials: 'same-origin' })
      .then((r) => r.json())
      .then((d) => {
        if (!d || d.ok === false) return;
        setAuthInfo((prev) => ({
          ...prev,
          wechatEnabled: d.wechatEnabled !== undefined ? Boolean(d.wechatEnabled) : prev.wechatEnabled,
          oaOnly: Boolean(d.oaOnly),
          inviteInvalid: Boolean(d.inviteInvalid),
          invite: d.invite
            ? {
                token: invite || d.invite.token || '',
                roleLabel: d.invite.roleLabel || d.invite.role || '成员',
                tenantName: d.invite.tenantName || '团队',
                targeted: Boolean(d.invite.targeted),
              }
            : (d.inviteInvalid ? null : prev.invite),
        }));
      })
      .catch(() => {});
  }, []);

  return (
    <div className="login-page-root">
      <div className="login-split-container">
        <PromoCarousel />

        <div className="login-right-panel" style={{ position: 'relative' }}>
          <div style={{ position: 'absolute', top: 20, right: 24 }}>
            <LanguageSwitcher compact />
          </div>
          <div className="login-form-box">
            <div style={{ marginBottom: 28 }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 10, marginBottom: 8 }}>
                <span className="public-brand-mark" style={{ width: 32, height: 32, borderRadius: 9, fontSize: 15 }}>烽</span>
                <span style={{ fontSize: 24, fontWeight: 750, letterSpacing: '-0.5px' }}>
                  {isEn ? 'Beacon' : '烽火台'}
                </span>
              </div>
              <p className="small muted">
                {isEn ? 'Creator Workstation with AI Agents' : '让内容创作走在流量前面 · 创作者专属 AI 工作台'}
              </p>
            </div>

            {authInfo.err && (
              <div className="banner error" style={{ marginBottom: 16 }}>
                <span>{authInfo.err}</span>
              </div>
            )}

            <LoginForm
              invite={authInfo.invite}
              wechatEnabled={authInfo.wechatEnabled}
              next={authInfo.next}
              referral={authInfo.ref}
            />

            {!authInfo.invite && !authInfo.oaOnly && (
              <div style={{ marginTop: 20 }}>
                <GuestButton />
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
