import React, { createContext, useContext, useState, useEffect } from 'react';

type Listener = () => void;
const listeners = new Set<Listener>();
let refreshCounter = 0;

function normalizePathname(p?: string): string {
  if (!p || p === '/') return '/';
  return p.endsWith('/') ? p.slice(0, -1) : p;
}

const InitialPathContext = createContext<string>('/');

export function NavigationProvider({
  initialPath = '/',
  children,
}: {
  initialPath?: string;
  children: React.ReactNode;
}) {
  return React.createElement(
    InitialPathContext.Provider,
    { value: normalizePathname(initialPath) },
    children
  );
}

export function notifyLocationChange() {
  listeners.forEach((fn) => {
    try {
      fn();
    } catch {
      // ignore listener errors
    }
  });
}

export function triggerSpaRefresh() {
  refreshCounter += 1;
  notifyLocationChange();
}

export function useRefreshVersion(): number {
  const [version, setVersion] = useState(refreshCounter);
  useEffect(() => {
    const sync = () => setVersion(refreshCounter);
    listeners.add(sync);
    return () => {
      listeners.delete(sync);
    };
  }, []);
  return version;
}

// Non-SPA standalone pages where full navigation or separate Astro bundle is expected
const FULL_LOAD_PREFIXES = ['/login', '/setup', '/pricing', '/overview', '/legal/', '/ops', '/api/'];

export function isSpaManagedUrl(url: string): boolean {
  if (typeof window === 'undefined') return false;
  // 只有当前页面实际挂载了工作台 AppShell (TenantShell) 时才走客户端 SPA 切页，
  // 避免从 /login、/overview、/ops 等独立页点链接或 router.replace('/') 时只改地址栏不切页面。
  if (!(window as any).__BEACON_APP_SHELL_MOUNTED__) return false;
  try {
    const resolved = new URL(url, window.location.origin);
    if (resolved.origin !== window.location.origin) return false;
    const p = resolved.pathname;
    for (const prefix of FULL_LOAD_PREFIXES) {
      if (p === prefix || p.startsWith(prefix)) return false;
    }
    return true;
  } catch {
    return false;
  }
}

export function clientNavigate(url: string, opts?: { replace?: boolean; scroll?: boolean }) {
  if (typeof window === 'undefined') return;
  try {
    const resolved = new URL(url, window.location.origin);
    if (!isSpaManagedUrl(url)) {
      if (opts?.replace) {
        window.location.replace(resolved.href);
      } else {
        window.location.href = resolved.href;
      }
      return;
    }
    const prevPath = normalizePathname(window.location.pathname);
    const nextPath = normalizePathname(resolved.pathname);
    const nextHref = nextPath + resolved.search + resolved.hash;

    const applyNav = () => {
      if (opts?.replace) {
        window.history.replaceState(null, '', nextHref);
      } else {
        window.history.pushState(null, '', nextHref);
      }
      if (opts?.scroll !== false && prevPath !== nextPath && !resolved.hash) {
        window.scrollTo(0, 0);
      }
      notifyLocationChange();
    };

    if (
      typeof document !== 'undefined' &&
      'startViewTransition' in document &&
      prevPath !== nextPath &&
      window.matchMedia &&
      !window.matchMedia('(prefers-reduced-motion: reduce)').matches
    ) {
      (document as any).startViewTransition(() => {
        applyNav();
      });
    } else {
      applyNav();
    }
  } catch {
    window.location.href = url;
  }
}

export function usePathname(): string {
  const ssrInitial = useContext(InitialPathContext);
  const [pathname, setPathname] = useState<string>(() => {
    if (typeof window !== 'undefined') {
      return normalizePathname(window.location.pathname);
    }
    return normalizePathname(ssrInitial);
  });

  useEffect(() => {
    const handleLocationChange = () => {
      const next = normalizePathname(window.location.pathname);
      setPathname((prev) => (prev === next ? prev : next));
    };
    handleLocationChange();
    listeners.add(handleLocationChange);
    window.addEventListener('popstate', handleLocationChange);
    return () => {
      listeners.delete(handleLocationChange);
      window.removeEventListener('popstate', handleLocationChange);
    };
  }, []);

  return pathname;
}

export function useSearchParams(): URLSearchParams {
  const [search, setSearch] = useState<string>(() => {
    if (typeof window !== 'undefined') {
      return window.location.search || '';
    }
    return '';
  });

  useEffect(() => {
    const handleLocationChange = () => {
      const next = window.location.search || '';
      setSearch((prev) => (prev === next ? prev : next));
    };
    handleLocationChange();
    listeners.add(handleLocationChange);
    window.addEventListener('popstate', handleLocationChange);
    return () => {
      listeners.delete(handleLocationChange);
      window.removeEventListener('popstate', handleLocationChange);
    };
  }, []);

  return new URLSearchParams(search);
}

export function useRouter() {
  return {
    push: (url: string, opts?: { scroll?: boolean }) => {
      clientNavigate(url, { replace: false, scroll: opts?.scroll });
    },
    replace: (url: string, opts?: { scroll?: boolean }) => {
      clientNavigate(url, { replace: true, scroll: opts?.scroll });
    },
    refresh: () => {
      triggerSpaRefresh();
    },
    back: () => {
      if (typeof window !== 'undefined') window.history.back();
    },
    forward: () => {
      if (typeof window !== 'undefined') window.history.forward();
    },
    prefetch: () => {},
  };
}

export function redirect(url: string): never {
  clientNavigate(url, { replace: true });
  throw new Error(`Redirect to ${url}`);
}
