'use client';

import * as React from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { usePathname, useRouter } from 'next/navigation';
import { api, ApiError, setUnauthorizedHandler } from '@/lib/api';
import type { MeResponse } from '@/lib/types';

interface AuthState {
  me: MeResponse | null;
  loading: boolean;
  error: string | null;
  refresh: () => Promise<void>;
  login: (username: string, password: string, extra?: { totp_code?: string; recovery_code?: string }) => Promise<void>;
  logout: () => Promise<void>;
}

const AuthContext = React.createContext<AuthState | null>(null);

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [me, setMe] = React.useState<MeResponse | null>(null);
  const [loading, setLoading] = React.useState(true);
  const [error, setError] = React.useState<string | null>(null);
  const router = useRouter();
  const pathname = usePathname();
  const qc = useQueryClient();

  const refresh = React.useCallback(async () => {
    try {
      const data = await api.me();
      setMe(data);
      setError(null);
    } catch (e) {
      setMe(null);
      if (!(e instanceof ApiError) || e.status !== 401) {
        setError(e instanceof Error ? e.message : 'Unable to reach the hub');
      }
    } finally {
      setLoading(false);
    }
  }, []);

  React.useEffect(() => {
    void refresh();
  }, [refresh]);

  React.useEffect(() => {
    if (!loading && !me && pathname !== '/login') {
      router.replace(`/login?next=${encodeURIComponent(pathname)}`);
    }
  }, [loading, me, pathname, router]);

  // Any 401 from an authenticated API call (expired/revoked session) clears
  // local auth state and sends the user to the login page with a return path.
  React.useEffect(() => {
    setUnauthorizedHandler(() => {
      setMe(null);
      setLoading(false);
      qc.clear();
      if (pathname !== '/login') {
        router.replace(`/login?next=${encodeURIComponent(pathname)}&expired=1`);
      }
    });
    return () => setUnauthorizedHandler(null);
  }, [pathname, qc, router]);

  const login = React.useCallback(async (username: string, password: string, extra?: { totp_code?: string; recovery_code?: string }) => {
    await api.login(username, password, extra);
    qc.clear();
    await refresh();
  }, [qc, refresh]);

  const logout = React.useCallback(async () => {
    try {
      await api.logout();
    } finally {
      setMe(null);
      qc.clear();
      router.replace('/login');
    }
  }, [qc, router]);

  const value = React.useMemo<AuthState>(
    () => ({ me, loading, error, refresh, login, logout }),
    [me, loading, error, refresh, login, logout],
  );
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthState {
  const ctx = React.useContext(AuthContext);
  if (!ctx) throw new Error('useAuth must be used inside AuthProvider');
  return ctx;
}
