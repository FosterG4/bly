'use client';

import * as React from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ThemeProvider } from 'next-themes';
import { Toaster } from 'sonner';
import { AuthProvider } from './auth-provider';

export function Providers({ children, nonce }: { children: React.ReactNode; nonce?: string }) {
  const [client] = React.useState(
    () =>
      new QueryClient({
        defaultOptions: {
          queries: {
            staleTime: 15_000,
            // Only live operational views poll; static lists (clients,
            // templates, users, audit, settings) refresh on mutation or mount.
            refetchInterval: (query) => {
              const key = query.queryKey[0];
              return key === 'overview' ||
                key === 'servers' ||
                key === 'server' ||
                key === 'runs' ||
                key === 'commands' ||
                key === 'drift' ||
                key === 'stats-runs'
                ? 30_000
                : false;
            },
            retry: (count, err) => {
              const status = (err as { status?: number })?.status;
              if (status === 401 || status === 403 || status === 404) return false;
              return count < 2;
            },
          },
        },
      }),
  );
  return (
    <ThemeProvider attribute="class" defaultTheme="system" enableSystem disableTransitionOnChange nonce={nonce}>
      <QueryClientProvider client={client}>
        <AuthProvider>
          {children}
          <Toaster position="bottom-right" closeButton richColors />
        </AuthProvider>
      </QueryClientProvider>
    </ThemeProvider>
  );
}
