'use client';

import React, { useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Icon } from './icons';

// 弹层/覆盖层的统一出口。**必须 portal 到 body**，不能就地渲染。
// 统一接管：Esc 关闭、锁背景滚动、点遮罩关闭，以及标准化的 DialogCard / DrawerCard 视觉容器。

/** 覆盖层能否挂到 body 上（SSR 阶段没有 document）。挂载后即为 true，用户点开时不会有延迟。 */
export function usePortalReady(): boolean {
  const [ready, setReady] = useState(false);
  useEffect(() => setReady(true), []);
  return ready;
}

export function Overlay({
  onClose,
  children,
  label,
  /** 关闭动作是否可用（提交中通常要挡住误关） */
  closable = true,
  /** 居中对话框（默认）或右侧抽屉 */
  variant = 'dialog',
}: {
  onClose: () => void;
  children: React.ReactNode;
  label: string;
  closable?: boolean;
  variant?: 'dialog' | 'drawer';
}) {
  const ready = usePortalReady();
  const closeRef = useRef(onClose);
  closeRef.current = onClose;
  const closableRef = useRef(closable);
  closableRef.current = closable;

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && closableRef.current) closeRef.current();
    };
    window.addEventListener('keydown', onKey);
    const prev = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    return () => {
      window.removeEventListener('keydown', onKey);
      document.body.style.overflow = prev;
    };
  }, []);

  if (!ready) return null;

  return createPortal(
    <div
      className={`overlay-scrim${variant === 'drawer' ? ' is-drawer' : ''}`}
      role="dialog"
      aria-modal="true"
      aria-label={label}
      onClick={(e) => {
        if (e.target === e.currentTarget && closable) onClose();
      }}
    >
      {children}
    </div>,
    document.body,
  );
}

export type DialogSize = 'sm' | 'md' | 'lg' | 'xl';

export interface DialogCardProps {
  size?: DialogSize;
  title: React.ReactNode;
  subtitle?: React.ReactNode;
  icon?: React.ReactNode;
  headerActions?: React.ReactNode;
  tabsBar?: React.ReactNode;
  footer?: React.ReactNode;
  footerBetween?: boolean;
  tintedBody?: boolean;
  onClose?: () => void;
  closeDisabled?: boolean;
  closeLabel?: string;
  bodyStyle?: React.CSSProperties;
  style?: React.CSSProperties;
  className?: string;
  children: React.ReactNode;
}

/**
 * 全站标准对话框卡片：统一圆角、阴影、标题栏、分段页签条、独立滚动体与底栏按钮对齐。
 */
export function DialogCard({
  size = 'md',
  title,
  subtitle,
  icon,
  headerActions,
  tabsBar,
  footer,
  footerBetween = false,
  tintedBody = false,
  onClose,
  closeDisabled = false,
  closeLabel = '关闭',
  bodyStyle,
  style,
  className = '',
  children,
}: DialogCardProps) {
  return (
    <div
      className={`dialog-card dialog-${size}${className ? ` ${className}` : ''}`}
      style={style}
      onClick={(e) => e.stopPropagation()}
    >
      <div className="dialog-header">
        <div className="dialog-header-main">
          {icon}
          <div className="dialog-header-text">
            <h3 className="dialog-title">{title}</h3>
            {subtitle && <p className="dialog-subtitle">{subtitle}</p>}
          </div>
        </div>
        {(headerActions || onClose) && (
          <div className="dialog-header-actions">
            {headerActions}
            {onClose && (
              <button
                type="button"
                className="dialog-close"
                aria-label={closeLabel}
                data-action='aria-label="关闭"'
                onClick={onClose}
                disabled={closeDisabled}
              >
                <Icon.x size={15} />
              </button>
            )}
          </div>
        )}
      </div>

      {tabsBar && <div className="dialog-tabs-bar">{tabsBar}</div>}

      <div className={`dialog-body${tintedBody ? ' dialog-body-tinted' : ''}`} style={bodyStyle}>
        {children}
      </div>

      {footer && (
        <div className={`dialog-footer${footerBetween ? ' dialog-footer-between' : ''}`}>
          {footer}
        </div>
      )}
    </div>
  );
}

/**
 * 全站标准右侧抽屉容器：与 DialogCard 共享同一套标题栏、内容区与底栏规范。
 */
export function DrawerCard({
  title,
  subtitle,
  headerActions,
  footer,
  footerBetween = false,
  onClose,
  closeDisabled = false,
  closeLabel = '关闭',
  bodyStyle,
  style,
  children,
}: Omit<DialogCardProps, 'size' | 'tabsBar' | 'tintedBody' | 'className'>) {
  return (
    <div className="drawer-card" style={style} onClick={(e) => e.stopPropagation()}>
      <div className="dialog-header">
        <div className="dialog-header-main">
          <div className="dialog-header-text">
            <h3 className="dialog-title">{title}</h3>
            {subtitle && <p className="dialog-subtitle">{subtitle}</p>}
          </div>
        </div>
        {(headerActions || onClose) && (
          <div className="dialog-header-actions">
            {headerActions}
            {onClose && (
              <button
                type="button"
                className="dialog-close"
                aria-label={closeLabel}
                onClick={onClose}
                disabled={closeDisabled}
              >
                <Icon.x size={15} />
              </button>
            )}
          </div>
        )}
      </div>

      <div className="dialog-body" style={bodyStyle}>
        {children}
      </div>

      {footer && (
        <div className={`dialog-footer${footerBetween ? ' dialog-footer-between' : ''}`}>
          {footer}
        </div>
      )}
    </div>
  );
}
