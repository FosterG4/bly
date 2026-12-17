import * as React from 'react';
import Link from 'next/link';
import { ArrowRight } from 'lucide-react';
import type { Server } from '@/lib/types';
import { fmtAgo } from '@/lib/utils';
import { cn } from '@/lib/utils';
import { Card, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';

// The Fleet pulse: the dashboard's thesis. Every registered server is one
// tile on the register, exceptions first, read like instrument labels.
// State is carried by the left rail plus the visible state word (never colour
// alone), and the disk gauge shows free space directly.

type PulseState = 'offline' | 'check' | 'reporting' | 'disabled';

const RAIL: Record<PulseState, string> = {
  offline: 'bg-danger',
  check: 'bg-warning',
  reporting: 'bg-ok',
  disabled: 'bg-muted-foreground/30',
};

const STATE_TEXT: Record<PulseState, string> = {
  offline: 'text-danger',
  check: 'text-warning',
  reporting: 'text-muted-foreground',
  disabled: 'text-muted-foreground/80',
};

function lowestFreePercent(s: Server): number | null {
  let lowest: number | null = null;
  for (const d of s.disk ?? []) {
    if (d.total_bytes > 0) {
      const pct = (d.free_bytes / d.total_bytes) * 100;
      lowest = lowest === null ? pct : Math.min(lowest, pct);
    }
  }
  return lowest;
}

function pulseState(s: Server): PulseState {
  if (s.status === 'disabled') return 'disabled';
  if (!s.heartbeat_healthy) return 'offline';
  const free = lowestFreePercent(s);
  if (free !== null && free < 10) return 'check';
  if ((s.errors?.length ?? 0) > 0) return 'check';
  if (s.restic && !s.restic.ok) return 'check';
  return 'reporting';
}

const RANK: Record<PulseState, number> = { offline: 0, check: 1, reporting: 2, disabled: 3 };

function PulseTile({ server }: { server: Server }) {
  const state = pulseState(server);
  const freePct = lowestFreePercent(server);
  return (
    <Link
      href={`/servers/${server.id}`}
      className="group relative flex min-h-[86px] flex-col justify-between gap-2 border-b border-r border-border bg-surface p-3 pl-4 transition-colors hover:bg-surface-muted"
    >
      <span className={cn('absolute inset-y-0 left-0 w-[3px]', RAIL[state])} aria-hidden />
      <div className="flex items-start justify-between gap-2">
        <p className="min-w-0 truncate text-[13px] font-medium leading-tight transition-colors group-hover:text-primary">
          {server.name}
        </p>
        <span className="tabular shrink-0 font-mono text-[10px] leading-tight text-muted-foreground">
          {fmtAgo(server.last_seen_at)}
        </span>
      </div>
      <div className="flex items-center justify-between gap-2 font-mono text-[10px]">
        <span className="min-w-0 truncate text-muted-foreground">{server.client_name}</span>
        <span className={cn('shrink-0 uppercase tracking-[0.08em]', STATE_TEXT[state])}>{state}</span>
      </div>
      <div className="flex items-center gap-2">
        {freePct === null ? (
          <span className="font-mono text-[10px] text-muted-foreground">no disk report</span>
        ) : (
          <>
            <span className="h-[3px] flex-1 overflow-hidden rounded-full bg-surface-muted" aria-hidden>
              <span
                className={cn(
                  'block h-full rounded-full',
                  freePct < 10 ? 'bg-danger' : freePct < 25 ? 'bg-warning' : 'bg-primary/70',
                )}
                style={{ width: `${Math.max(3, Math.min(100, freePct))}%` }}
              />
            </span>
            <span
              className={cn(
                'tabular shrink-0 font-mono text-[10px]',
                freePct < 10 ? 'font-medium text-danger' : 'text-muted-foreground',
              )}
            >
              {freePct.toFixed(0)}% free
            </span>
          </>
        )}
      </div>
    </Link>
  );
}

// 11 tiles + the "more" tile fill the grid exactly on 2, 3 and 4 columns.
const MAX_TILES = 11;

export function FleetPulse({ servers }: { servers: Server[] }) {
  const ordered = React.useMemo(
    () =>
      [...servers].sort((a, b) => {
        const d = RANK[pulseState(a)] - RANK[pulseState(b)];
        return d !== 0 ? d : a.name.localeCompare(b.name);
      }),
    [servers],
  );
  const counts: Record<PulseState, number> = { offline: 0, check: 0, reporting: 0, disabled: 0 };
  for (const s of servers) counts[pulseState(s)]++;
  const visible = ordered.slice(0, MAX_TILES);
  const hidden = ordered.length - visible.length;

  return (
    <Card className="overflow-hidden">
      <CardHeader className="flex-wrap">
        <div>
          <CardTitle>Fleet pulse</CardTitle>
          <CardDescription>Every registered server, exceptions first</CardDescription>
        </div>
        {servers.length > 0 && (
          <p className="flex flex-wrap items-center gap-x-2.5 gap-y-1 font-mono text-[10.5px] uppercase tracking-[0.08em] text-muted-foreground">
            <span>
              <span className="text-foreground">{counts.reporting}</span> reporting
            </span>
            {counts.check > 0 && (
              <>
                <span aria-hidden className="text-muted-foreground/50">·</span>
                <span className="text-warning">{counts.check} check</span>
              </>
            )}
            {counts.offline > 0 && (
              <>
                <span aria-hidden className="text-muted-foreground/50">·</span>
                <span className="text-danger">{counts.offline} offline</span>
              </>
            )}
            {counts.disabled > 0 && (
              <>
                <span aria-hidden className="text-muted-foreground/50">·</span>
                <span>{counts.disabled} disabled</span>
              </>
            )}
          </p>
        )}
      </CardHeader>
      {servers.length === 0 ? (
        <div className="border-t border-border px-4 py-8 text-center">
          <p className="text-sm font-medium">No servers registered yet</p>
          <p className="mt-1 text-xs text-muted-foreground">
            Add a client, register a server and issue an agent bundle to see it here.
          </p>
          <Link href="/servers" className="mt-3 inline-flex items-center gap-1 text-xs font-medium text-primary hover:underline">
            Go to servers <ArrowRight className="h-3.5 w-3.5" aria-hidden />
          </Link>
        </div>
      ) : (
        // Hairlines are drawn by each tile's right/bottom border and pulled 1px
        // past the card's edge (clipped by overflow-hidden), so partially
        // filled rows leave plain surface rather than a gap-coloured block.
        <div className="-mb-px -mr-px grid grid-cols-1 border-t border-border sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
          {visible.map((s) => (
            <PulseTile key={s.id} server={s} />
          ))}
          {hidden > 0 && (
            <Link
              href="/servers"
              className="group flex min-h-[86px] items-center justify-between gap-2 border-b border-r border-border bg-surface-muted px-4 py-3 text-[13px] font-medium text-muted-foreground transition-colors hover:bg-background hover:text-foreground"
            >
              {hidden} more {hidden === 1 ? 'server' : 'servers'}
              <ArrowRight className="h-4 w-4 transition-transform group-hover:translate-x-0.5" aria-hidden />
            </Link>
          )}
        </div>
      )}
    </Card>
  );
}
