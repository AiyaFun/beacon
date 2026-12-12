export interface ApiResponse<T = any> {
  ok: boolean;
  error?: string;
  data?: T;
  [key: string]: any;
}

let guestInitPromise: Promise<boolean> | null = null;
const getCache = new Map<string, { data: any; time: number }>();
const CACHE_TTL_MS = 60_000;
const REVALIDATE_AFTER_MS = 4_000;

export function invalidateApiCache(prefix?: string) {
  if (!prefix) {
    getCache.clear();
    return;
  }
  for (const k of getCache.keys()) {
    if (k.startsWith(prefix)) getCache.delete(k);
  }
}

async function ensureGuestSession(): Promise<boolean> {
  if (guestInitPromise) return guestInitPromise;
  guestInitPromise = (async () => {
    try {
      const r = await fetch('/api/app/auth/guest', {
        method: 'POST',
        credentials: 'same-origin',
      });
      return r.ok;
    } catch {
      return false;
    } finally {
      guestInitPromise = null;
    }
  })();
  return guestInitPromise;
}

export async function apiFetch<T = any>(
  path: string,
  options: RequestInit = {}
): Promise<ApiResponse<T>> {
  const headers = new Headers(options.headers);
  if (!headers.has('Content-Type') && options.body && typeof options.body === 'string') {
    headers.set('Content-Type', 'application/json');
  }

  try {
    const res = await fetch(path, {
      ...options,
      headers,
      credentials: 'same-origin',
    });

    if (res.status === 401) {
      if (
        typeof window !== 'undefined' &&
        path.startsWith('/api/app/') &&
        !path.startsWith('/api/app/auth/') &&
        path !== '/api/app/me' &&
        !window.location.pathname.startsWith('/login') &&
        !window.location.pathname.startsWith('/setup') &&
        !window.location.pathname.startsWith('/overview') &&
        !window.location.pathname.startsWith('/pricing') &&
        !window.location.pathname.startsWith('/legal/')
      ) {
        const next = encodeURIComponent(window.location.pathname + window.location.search);
        window.location.replace(`/login?next=${next}`);
      }
      return { ok: false, status: 401, error: '未登录' };
    }

    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      return {
        ...data,
        ok: false,
        status: res.status,
        error: data?.error || data?.message || `请求失败: ${res.status}`,
      };
    }
    return data;
  } catch (err: any) {
    return { ok: false, error: err.message || '网络请求异常' };
  }
}

export const api = {
  get: <T = any>(path: string, options?: RequestInit): Promise<ApiResponse<T>> => {
    const isBrowser = typeof window !== 'undefined';
    const now = Date.now();
    const cached = isBrowser ? getCache.get(path) : undefined;
    if (cached && now - cached.time < CACHE_TTL_MS) {
      if (now - cached.time > REVALIDATE_AFTER_MS) {
        // Revalidate in background
        apiFetch<T>(path, { ...options, method: 'GET' })
          .then((fresh) => {
            if (fresh && fresh.ok !== false) {
              getCache.set(path, { data: fresh, time: Date.now() });
            }
          })
          .catch(() => {});
      }
      return Promise.resolve(cached.data as ApiResponse<T>);
    }

    return apiFetch<T>(path, { ...options, method: 'GET' }).then((res) => {
      if (isBrowser && res && res.ok !== false) {
        getCache.set(path, { data: res, time: Date.now() });
      }
      return res;
    });
  },
  post: <T = any>(path: string, body?: any, options?: RequestInit) => {
    invalidateApiCache();
    return apiFetch<T>(path, {
      ...options,
      method: 'POST',
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
  },
  put: <T = any>(path: string, body?: any, options?: RequestInit) => {
    invalidateApiCache();
    return apiFetch<T>(path, {
      ...options,
      method: 'PUT',
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
  },
  delete: <T = any>(path: string, options?: RequestInit) => {
    invalidateApiCache();
    return apiFetch<T>(path, { ...options, method: 'DELETE' });
  },
};
