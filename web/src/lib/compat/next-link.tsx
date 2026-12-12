import React from 'react';
import { clientNavigate, isSpaManagedUrl } from './next-navigation';

export interface LinkProps extends React.AnchorHTMLAttributes<HTMLAnchorElement> {
  href: string;
  replace?: boolean;
  scroll?: boolean;
  prefetch?: boolean;
  children?: React.ReactNode;
}

export default function Link({
  href,
  children,
  replace,
  scroll,
  prefetch,
  onClick,
  target,
  download,
  ...props
}: LinkProps) {
  const handleClick = (e: React.MouseEvent<HTMLAnchorElement>) => {
    if (onClick) {
      onClick(e);
      if (e.defaultPrevented) return;
    }
    if (
      e.button !== 0 ||
      e.metaKey ||
      e.ctrlKey ||
      e.shiftKey ||
      e.altKey ||
      target === '_blank' ||
      download !== undefined
    ) {
      return;
    }
    if (href && isSpaManagedUrl(href)) {
      e.preventDefault();
      clientNavigate(href, { replace, scroll });
    }
  };

  return (
    <a href={href} target={target} download={download} onClick={handleClick} {...props}>
      {children}
    </a>
  );
}
