'use client';

import { useState, useEffect, useRef, useTransition } from 'react';
import { useRouter } from 'next/navigation';
import { actSwitchAccount } from '@/app/(app)/actions';
import { useI18n } from '@/lib/i18n';
import { Icon } from '@/components/icons';
import { platformColor, platformName } from '@/lib/constants';

export type SwitcherAccount = { id: string; name: string; platform: string; platformLabel: string };

export function AccountSwitcher({ accounts, currentId }: { accounts: SwitcherAccount[]; currentId: string }) {
  const [pending, start] = useTransition();
  const [open, setOpen] = useState(false);
  const boxRef = useRef<HTMLDivElement>(null);
  const router = useRouter();
  const { lang, dict } = useI18n();

  useEffect(() => {
    if (!open) return;
    const onDoc = (e: MouseEvent) => {
      if (boxRef.current && !boxRef.current.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false);
    };
    document.addEventListener('mousedown', onDoc);
    window.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onDoc);
      window.removeEventListener('keydown', onKey);
    };
  }, [open]);

  if (accounts.length === 0) return null;

  const currentAccount = accounts.find((a) => a.id === currentId) ?? accounts[0];

  const getAccountDisplayName = (name: string) => {
    if (lang === 'en' && (name === '我的账号' || !name)) return dict.shell.myAccount;
    return name;
  };

  function selectAccount(id: string) {
    setOpen(false);
    if (id === currentId) return;
    start(async () => {
      await actSwitchAccount(id);
      router.refresh();
    });
  }

  return (
    <div ref={boxRef} className="row account-switcher" style={{ gap: 8, alignItems: 'center', flexShrink: 1, position: 'relative' }}>
      <span className="small muted hide-mobile" style={{ whiteSpace: 'nowrap', flexShrink: 0 }}>
        {dict.shell.currentAccount}
      </span>

      <button
        className="btn btn-sm account-switcher-trigger"
        type="button"
        aria-expanded={open}
        disabled={pending}
        onClick={() => setOpen((v) => !v)}
        style={{
          gap: 8,
          background: open ? 'var(--surface-2)' : 'var(--surface)',
          borderColor: 'var(--border)',
        }}
        title={lang === 'en' ? 'Switch account (data isolated per account)' : '切换后，草稿/选题/记忆/发布数据跟随账号独立展示'}
      >
        <span
          style={{
            width: 8,
            height: 8,
            borderRadius: '50%',
            background: platformColor(currentAccount.platform),
            flexShrink: 0,
          }}
        />
        <span style={{ fontWeight: 600, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', maxWidth: 116 }}>
          {getAccountDisplayName(currentAccount.name)}
        </span>
        <span className="small muted account-switcher-platform" style={{ whiteSpace: 'nowrap', flexShrink: 0 }}>
          · {platformName(currentAccount.platform, lang) || currentAccount.platformLabel}
        </span>
        <span
          style={{
            display: 'inline-flex',
            alignItems: 'center',
            color: 'var(--text-3)',
            transform: open ? 'rotate(180deg)' : 'none',
            transition: 'transform 0.18s ease',
          }}
        >
          <Icon.chevron size={13} />
        </span>
      </button>

      {open && (
        <div
          className="popover-menu"
          style={{
            top: 38,
            left: 0,
            minWidth: 236,
            maxWidth: 304,
          }}
        >
          <div className="popover-header">
            <span>{lang === 'en' ? 'WORKSPACE ACCOUNTS' : '当前工作区账号'}</span>
          </div>

          <div className="stack" style={{ gap: 2 }}>
            {accounts.map((a) => {
              const isSelected = a.id === currentId;
              const color = platformColor(a.platform);
              return (
                <button
                  key={a.id}
                  type="button"
                  className={`popover-item${isSelected ? ' is-selected' : ''}`}
                  onClick={() => selectAccount(a.id)}
                >
                  <span className="row" style={{ gap: 8, minWidth: 0, flex: 1 }}>
                    <span
                      style={{
                        width: 8,
                        height: 8,
                        borderRadius: '50%',
                        background: color,
                        flexShrink: 0,
                      }}
                    />
                    <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                      {getAccountDisplayName(a.name)}
                    </span>
                    <span className="badge" style={{ padding: '1px 6px', fontSize: 10.5, background: 'var(--surface-2)', color }}>
                      {platformName(a.platform, lang) || a.platformLabel}
                    </span>
                  </span>

                  {isSelected && (
                    <span style={{ color: 'var(--brand)', display: 'flex', flexShrink: 0 }}>
                      <Icon.check size={14} />
                    </span>
                  )}
                </button>
              );
            })}
          </div>

          <div className="popover-divider" />

          <button
            type="button"
            className="popover-item"
            onClick={() => {
              setOpen(false);
              router.push('/persona');
            }}
          >
            <span className="row" style={{ gap: 8 }}>
              <Icon.settings size={14} style={{ color: 'var(--text-3)' }} />
              <span>{dict.shell.manageAccount}</span>
            </span>
          </button>
        </div>
      )}
    </div>
  );
}
