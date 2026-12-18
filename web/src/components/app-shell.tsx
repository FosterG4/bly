'use client';
import { DownloadWatcher } from '@/components/download-watcher';

import * as React from 'react';
import Link from 'next/link';
import { usePathname, useRouter } from 'next/navigation';
import {
  Building2,
  ChevronDown,
  AlertTriangle,
  ClipboardList,
  Command as CommandIcon,
  FileText,
  GitCompareArrows,
  LayoutDashboard,
  LogOut,
  Menu,
  PlayCircle,
  Search,
  Server,
  Settings,
  X,
} from 'lucide-react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { useAuth } from './auth-provider';
import { ThemeToggle } from './theme-toggle';
import { BrandMark } from './brand';
import { Button } from './ui/button';
import { Badge } from './ui/badge';
import { cn } from '@/lib/utils';

const NAV_SECTIONS = [
  {
    label: 'Fleet',
    items: [
      { href: '/', label: 'Overview', icon: LayoutDashboard },
      { href: '/servers', label: 'Servers', icon: Server },
      { href: '/incidents', label: 'Incidents', icon: AlertTriangle },
      { href: '/jobs', label: 'Jobs', icon: ClipboardList },
      { href: '/runs', label: 'Runs', icon: PlayCircle },
    ],
  },
  {
    label: 'Control',
    items: [
      { href: '/commands', label: 'Commands', icon: CommandIcon },
      { href: '/drift', label: 'Drift', icon: GitCompareArrows },
    ],
  },
  {
    label: 'Access',
    items: [
      { href: '/clients', label: 'Clients', icon: Building2 },
      { href: '/audit', label: 'Audit', icon: FileText },
    ],
  },
] as const;

function CommandPalette({ open, onClose }: { open: boolean; onClose: () => void }) {
  const router = useRouter();
  const [q, setQ] = React.useState('');
  const { data } = useQuery({ queryKey: ['servers', 'all'], queryFn: () => api.servers(), enabled: open });
  const servers = React.useMemo(() => data?.servers ?? [], [data]);
  const target = React.useMemo(() => {
    const t = q.trim().toLowerCase();
    const pages = [
      { href: '/', label: 'Overview' },
      { href: '/servers', label: 'Servers' },
      { href: '/incidents', label: 'Incidents' },
      { href: '/jobs', label: 'Jobs & templates' },
      { href: '/runs', label: 'Runs' },
      { href: '/commands', label: 'Commands' },
      { href: '/drift', label: 'Drift' },
      { href: '/clients', label: 'Clients & groups' },
      { href: '/audit', label: 'Audit' },
      { href: '/settings', label: 'Settings' },
    ].filter((p) => !t || p.label.toLowerCase().includes(t));
    const s = servers
      .filter((s) => !t || s.name.toLowerCase().includes(t) || s.hostname.toLowerCase().includes(t) || s.client_name.toLowerCase().includes(t))
      .slice(0, 8);
    return { pages, servers: s };
  }, [q, servers]);

  React.useEffect(() => {
    if (!open) setQ('');
  }, [open]);

  if (!open) return null;
  const go = (href: string) => {
    onClose();
    router.push(href);
  };
  return (
    <div
      className="fixed inset-0 z-50 bg-[#070c16]/55 backdrop-blur-[2px]"
      role="dialog"
      aria-modal="true"
      aria-label="Search"
      onClick={(e) => e.target === e.currentTarget && onClose()}
    >
      <div className="mx-auto mt-[12vh] w-[min(560px,94vw)] overflow-hidden rounded-[10px] border border-border bg-surface shadow-2xl">
        <div className="flex items-center gap-2 border-b border-border px-3">
          <Search className="h-4 w-4 text-muted-foreground" aria-hidden />
          <input
            autoFocus
            value={q}
            onChange={(e) => setQ(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Escape') onClose();
              if (e.key === 'Enter' && target.servers[0]) go(`/servers/${target.servers[0].id}`);
            }}
            placeholder="Jump to page or server…"
            aria-label="Search pages and servers"
            className="h-11 flex-1 bg-transparent text-sm outline-none placeholder:text-muted-foreground"
          />
          <kbd className="rounded-[3px] border border-border bg-surface-muted px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">Esc</kbd>
        </div>
        <div className="max-h-[50vh] overflow-auto p-2">
          {target.pages.length > 0 && (
            <div className="mb-1">
              <p className="px-2 pb-1 pt-1.5 font-mono text-[10px] uppercase tracking-[0.14em] text-muted-foreground">Pages</p>
              {target.pages.map((p) => (
                <button
                  key={p.href}
                  type="button"
                  onClick={() => go(p.href)}
                  className="flex w-full items-center gap-2 rounded-[6px] px-2 py-1.5 text-left text-[13px] hover:bg-surface-muted"
                >
                  {p.label}
                </button>
              ))}
            </div>
          )}
          {target.servers.length > 0 && (
            <div>
              <p className="px-2 pb-1 pt-1.5 font-mono text-[10px] uppercase tracking-[0.14em] text-muted-foreground">Servers</p>
              {target.servers.map((s) => (
                <button
                  key={s.id}
                  type="button"
                  onClick={() => go(`/servers/${s.id}`)}
                  className="flex w-full items-center justify-between gap-2 rounded-[6px] px-2 py-1.5 text-left text-[13px] hover:bg-surface-muted"
                >
                  <span className="truncate">{s.name}</span>
                  <span className="truncate font-mono text-[10px] text-muted-foreground">{s.client_name}</span>
                </button>
              ))}
            </div>
          )}
          {target.pages.length === 0 && target.servers.length === 0 && (
            <p className="p-4 text-center text-xs text-muted-foreground">No matches</p>
          )}
        </div>
      </div>
    </div>
  );
}

export function AppShell({ children }: { children: React.ReactNode }) {
  const { me, loading, logout } = useAuth();
  const pathname = usePathname();
  const qc = useQueryClient();
  const router = useRouter();
  const [drawer, setDrawer] = React.useState(false);
  const [palette, setPalette] = React.useState(false);
  const [userMenu, setUserMenu] = React.useState(false);
  const [clientMenu, setClientMenu] = React.useState(false);
  const [clientId, setClientId] = React.useState('');
  const { data: clients } = useQuery({ queryKey: ['clients'], queryFn: api.clients, enabled: !!me });
  const { data: overview } = useQuery({
    queryKey: ['overview'],
    queryFn: api.overview,
    enabled: !!me && pathname !== '/login',
  });

  React.useEffect(() => setDrawer(false), [pathname]);
  React.useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setPalette(true);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

  if (pathname === '/login') return <>{children}</>;

  if (loading) {
    return (
      <div className="flex min-h-screen items-center justify-center">
        <div className="skeleton h-8 w-40" />
      </div>
    );
  }
  if (!me) return null;

  const driftCount = overview?.stats.drift_count ?? 0;

  const chooseClient = (id: string) => {
    setClientId(id);
    setClientMenu(false);
    qc.invalidateQueries();
    if (id) {
      try {
        window.localStorage.setItem('gbackup.client', id);
      } catch {
        /* ignore */
      }
    }
  };

  const navItemClass = (active: boolean) =>
    cn(
      'relative flex items-center gap-2.5 rounded-[6px] px-2.5 py-[7px] text-[13px] transition-colors',
      active ? 'bg-primary-soft font-medium text-foreground' : 'text-muted-foreground hover:bg-surface-muted hover:text-foreground',
    );

  const side = (
    <nav aria-label="Main navigation" className="flex h-full flex-col">
      <div className="flex items-center gap-2.5 border-b border-border px-4 py-3.5">
        <BrandMark className="h-8 w-8" />
        <div className="min-w-0">
          <p className="font-display text-[17px] font-semibold leading-none tracking-[-0.02em]">GBackup</p>
          <p className="mt-1 font-mono text-[10px] uppercase tracking-[0.16em] text-muted-foreground">Fleet register</p>
        </div>
      </div>
      <div className="flex-1 overflow-auto px-2 pb-2">
        {NAV_SECTIONS.map((section) => (
          <div key={section.label} className="pt-4">
            <p className="px-2.5 pb-1 font-mono text-[10px] font-medium uppercase tracking-[0.16em] text-muted-foreground">
              {section.label}
            </p>
            <div className="space-y-0.5">
              {section.items.map((item) => {
                const active = item.href === '/' ? pathname === '/' : pathname === item.href || pathname.startsWith(item.href + '/');
                const Icon = item.icon;
                return (
                  <Link key={item.href} href={item.href} aria-current={active ? 'page' : undefined} className={navItemClass(active)}>
                    {active && <span className="absolute bottom-1.5 left-0 top-1.5 w-[2.5px] rounded-full bg-primary" aria-hidden />}
                    <Icon className={cn('h-4 w-4 shrink-0', active ? 'text-primary' : 'text-muted-foreground/85')} aria-hidden />
                    <span className="flex-1">{item.label}</span>
                    {item.href === '/drift' && driftCount > 0 && (
                      <Badge tone="warn" className="tabular">{driftCount}</Badge>
                    )}
                  </Link>
                );
              })}
            </div>
          </div>
        ))}
      </div>
      <div className="border-t border-border p-2">
        <Link href="/settings" aria-current={pathname === '/settings' ? 'page' : undefined} className={navItemClass(pathname === '/settings')}>
          {pathname === '/settings' && <span className="absolute bottom-1.5 left-0 top-1.5 w-[2.5px] rounded-full bg-primary" aria-hidden />}
          <Settings className={cn('h-4 w-4 shrink-0', pathname === '/settings' ? 'text-primary' : 'text-muted-foreground/85')} aria-hidden />
          Settings
        </Link>
        <p className="px-2.5 pt-2 font-mono text-[10px] uppercase tracking-[0.1em] text-muted-foreground">
          v{me.hub_version}
          {me.protocol ? ` · protocol ${me.protocol}` : ''}
        </p>
      </div>
    </nav>
  );

  const initial = (me.user.username || '?').slice(0, 1).toUpperCase();

  return (
    <div className="flex min-h-screen">
      <aside className="hidden w-[230px] shrink-0 border-r border-border bg-surface lg:block">
        <div className="sticky top-0 h-screen">{side}</div>
      </aside>
      {drawer && (
        <div className="fixed inset-0 z-40 lg:hidden" role="dialog" aria-modal="true" aria-label="Navigation">
          <div className="absolute inset-0 bg-[#070c16]/55" onClick={() => setDrawer(false)} />
          <div className="absolute left-0 top-0 h-full w-[264px] border-r border-border bg-surface">
            <Button variant="ghost" size="icon" className="absolute right-2 top-2" aria-label="Close navigation" onClick={() => setDrawer(false)}>
              <X className="h-4 w-4" />
            </Button>
            {side}
          </div>
        </div>
      )}
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="sticky top-0 z-30 flex h-14 items-center gap-2 border-b border-border bg-background/85 px-3 backdrop-blur sm:px-5">
          <Button variant="ghost" size="icon" className="bg-surface lg:hidden" aria-label="Open navigation" onClick={() => setDrawer(true)}>
            <Menu className="h-4 w-4" />
          </Button>
          {/* Client filter */}
          <div className="relative">
            <Button
              variant="outline"
              size="sm"
              onClick={() => setClientMenu((v) => !v)}
              aria-haspopup="menu"
              aria-expanded={clientMenu}
              className="max-w-[200px] bg-surface"
            >
              <span className="font-mono text-[10px] uppercase tracking-[0.08em] text-muted-foreground">Client</span>
              <span className="truncate">
                {clientId ? clients?.clients.find((c) => c.id === clientId)?.name ?? '—' : 'All'}
              </span>
              <ChevronDown className="h-3.5 w-3.5 text-muted-foreground" aria-hidden />
            </Button>
            {clientMenu && (
              <div
                role="menu"
                className="absolute left-0 top-9 z-40 w-56 rounded-[8px] border border-border bg-surface p-1 shadow-xl"
                onMouseLeave={() => setClientMenu(false)}
              >
                <button role="menuitem" type="button" className="w-full rounded-[4px] px-2 py-1.5 text-left text-[13px] hover:bg-surface-muted" onClick={() => chooseClient('')}>
                  All clients
                </button>
                {(clients?.clients ?? []).map((c) => (
                  <button
                    key={c.id}
                    role="menuitem"
                    type="button"
                    className={cn('w-full rounded-[4px] px-2 py-1.5 text-left text-[13px] hover:bg-surface-muted', clientId === c.id && 'bg-surface-muted font-medium')}
                    onClick={() => chooseClient(c.id)}
                  >
                    {c.name}
                  </button>
                ))}
              </div>
            )}
          </div>

          <button
            type="button"
            onClick={() => setPalette(true)}
            className="ml-1 hidden h-8 flex-1 items-center gap-2 rounded-[6px] border border-border bg-surface px-2.5 text-left text-xs text-muted-foreground transition-colors hover:border-primary/50 sm:flex sm:max-w-[320px]"
          >
            <Search className="h-3.5 w-3.5" aria-hidden />
            <span className="flex-1">Search servers and pages…</span>
            <kbd className="rounded-[3px] border border-border bg-surface-muted px-1.5 py-0.5 font-mono text-[10px]">Ctrl K</kbd>
          </button>
          <div className="flex-1 sm:hidden" />
          <Button variant="ghost" size="icon" aria-label="Search" onClick={() => setPalette(true)} className="bg-surface sm:hidden">
            <Search className="h-4 w-4" />
          </Button>
          <div className="flex-1" />
          <ThemeToggle />
          <div className="relative">
            <Button variant="ghost" size="sm" onClick={() => setUserMenu((v) => !v)} aria-haspopup="menu" aria-expanded={userMenu}>
              <span className="grid h-6 w-6 place-items-center rounded-[4px] bg-primary-soft font-mono text-[11px] font-semibold text-primary" aria-hidden>
                {initial}
              </span>
              <span className="hidden sm:inline">{me.user.username}</span>
              <Badge tone={me.user.role === 'admin' ? 'ok' : 'muted'}>{me.user.role}</Badge>
            </Button>
            {userMenu && (
              <div role="menu" className="absolute right-0 top-9 z-40 w-52 rounded-[8px] border border-border bg-surface p-1 shadow-xl" onMouseLeave={() => setUserMenu(false)}>
                <div className="px-2 py-1.5 text-xs text-muted-foreground">
                  Signed in as <span className="font-medium text-foreground">{me.user.username}</span>
                </div>
                <button
                  role="menuitem"
                  type="button"
                  className="flex w-full items-center gap-2 rounded-[4px] px-2 py-1.5 text-left text-[13px] hover:bg-surface-muted"
                  onClick={() => {
                    setUserMenu(false);
                    router.push('/settings');
                  }}
                >
                  <Settings className="h-4 w-4" aria-hidden /> Account settings
                </button>
                <button
                  role="menuitem"
                  type="button"
                  className="flex w-full items-center gap-2 rounded-[4px] px-2 py-1.5 text-left text-[13px] hover:bg-surface-muted"
                  onClick={() => void logout()}
                >
                  <LogOut className="h-4 w-4" aria-hidden /> Sign out
                </button>
              </div>
            )}
          </div>
        </header>
        <main className="mx-auto w-full min-w-0 max-w-[1440px] flex-1 p-4 sm:p-6">{children}</main>
      </div>
      <CommandPalette open={palette} onClose={() => setPalette(false)} />
      <DownloadWatcher />
      <div className="pointer-events-none fixed bottom-1 right-2 z-40 select-none text-[10px] text-muted-foreground/60">
        build {process.env.NEXT_PUBLIC_BUILD_SHA ?? 'dev'}
      </div>
    </div>
  );
}
