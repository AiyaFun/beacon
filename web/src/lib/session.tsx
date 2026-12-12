import React, { createContext, useContext, useEffect, useState } from 'react';
import { api } from './api';
import { registerPushDevice, unregisterPushDevice } from './push';

export interface SessionData {
  memberId: string;
  memberName: string;
  tenantId: string;
  workspaceId: string;
  accountId: string;
  role: string;
  plan: string;
  [key: string]: any;
}

export interface SessionContextValue {
  session: SessionData | null;
  loading: boolean;
  refresh: () => Promise<void>;
  logout: () => Promise<void>;
}

// Global session singleton store across all Astro islands
let currentSession: SessionData | null = null;
let currentLoading = true;
let isFetching = false;
const listeners = new Set<() => void>();

function notify() {
  listeners.forEach((listener) => {
    try {
      listener();
    } catch {
      // ignore
    }
  });
}

export async function fetchGlobalSession(): Promise<void> {
  if (typeof window === 'undefined') return;
  try {
    const res = await api.get('/api/app/me');
    if (res && res.ok && res.me) {
      currentSession = {
        ...res.me,
        accounts: res.accounts || res.me.accounts || [],
      };
      if (res.me.accountId) {
        void registerPushDevice();
      }
    } else {
      currentSession = null;
    }
  } catch {
    currentSession = null;
  } finally {
    currentLoading = false;
    isFetching = false;
    notify();
  }
}

export function useSession(): SessionContextValue {
  const [session, setSession] = useState<SessionData | null>(currentSession);
  const [loading, setLoading] = useState<boolean>(currentLoading);

  useEffect(() => {
    const listener = () => {
      setSession(currentSession);
      setLoading(currentLoading);
    };

    listeners.add(listener);

    // Initial fetch if still loading or session not yet populated
    if ((currentLoading || !currentSession) && !isFetching) {
      isFetching = true;
      fetchGlobalSession();
    } else {
      setSession(currentSession);
      setLoading(currentLoading);
    }

    return () => {
      listeners.delete(listener);
    };
  }, []);

  const refresh = async () => {
    currentLoading = true;
    notify();
    isFetching = true;
    await fetchGlobalSession();
  };

  const logout = async () => {
    try {
      await unregisterPushDevice();
      await api.post('/api/app/auth/logout', {});
    } catch {
      // ignore
    } finally {
      currentSession = null;
      currentLoading = false;
      notify();
      window.location.href = '/login';
    }
  };

  return {
    session,
    loading,
    refresh,
    logout,
  };
}

export function SessionProvider({ children }: { children: React.ReactNode }) {
  return <>{children}</>;
}
