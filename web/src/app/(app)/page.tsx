'use client';

import * as React from 'react';
import Link from 'next/link';
import { Activity, AlertTriangle, CheckCircle2, HardDrive, GitCompareArrows, XCircle } from 'lucide-react';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { fmtAgo, fmtBytes, fmtPct } from '@/lib/utils';
import { PageHeader } from '@/components/page-header';
import { StatCard } from '@/components/stat-card';
import { FleetPulse } from '@/components/fleet-pulse';
import { RunsChart } from '@/components/charts/runs-chart';
import { StatusPill } from '@/components/status-pill';
import { Card, CardContent, CardHeader, CardTitle, CardDescription } from '@/components/ui/card';
import { Badge } from '@/components/ui/badge';
import { EmptyState, ErrorState, LoadingBlock, Notice } from '@/components/ui/feedback';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';

export default function OverviewPage() {
  const overview = useQuery({ queryKey: ['overview'], queryFn: api.overview });
  const stats14 = useQuery({ queryKey: ['stats-runs', 14], queryFn: () => api.statsRuns(14) });
  const sortedAlerts = React.useMemo(() => {
    const list = overview.data?.alerts ?? [];
    // Open incidents first, worst (error) before warnings; other alerts after.
    const rank = (a: { kind: string; level: string }) =>
      (a.kind.startsWith('incident:') ? 0 : 10) + (a.level === 'error' ? 0 : 1);
    return [...list].sort((a, b) => rank(a) - rank(b));
  }, [overview.data?.alerts]);

  if (overview.isLoading) {
    return (
      <>
        <PageHeader eyebrow="Fleet register" title="Overview" description="Fleet health, backup freshness and drift" />
        <LoadingBlock />
      </>
    );
  }
  if (overview.isError) {
    return (
      <>
        <PageHeader eyebrow="Fleet register" title="Overview" />
        <ErrorState message={overview.error instanceof Error ? overview.error.message : 'Failed to load overview'} onRetry={() => void overview.refetch()} />
      </>
    );
  }
  const d = overview.data!;
  const s = d.stats;
  const alerts = sortedAlerts;
  const servers = d.servers ?? [];
  const recentRuns = d.recent_runs ?? [];
  const stale = overview.isStale;

  return (
    <>
      <PageHeader
        eyebrow="Fleet register"
        title="Overview"
        description={`Checked ${fmtAgo(d.checked_at)} · auto-refreshes every 30s`}
        actions={
          <Button variant="outline" size="sm" onClick={() => { void overview.refetch(); void stats14.refetch(); }}>
            <Activity className="h-3.5 w-3.5" /> Refresh
          </Button>
        }
      />
      {stale && (
        <Notice tone="warn" className="mb-4">
          Data may be stale — last received {fmtAgo(d.checked_at)}.
        </Notice>
      )}

      <FleetPulse servers={servers} />

      <Card className="mt-4 overflow-hidden">
        <div className="grid grid-cols-2 gap-px bg-border lg:grid-cols-4">
          <StatCard
            label="Servers healthy"
            value={`${s.servers_healthy}/${s.servers_total}`}
            hint={s.servers_offline ? `${s.servers_offline} offline` : 'all reporting'}
            icon={CheckCircle2}
            tone={s.servers_offline > 0 ? 'warn' : 'ok'}
            href="/servers"
          />
          <StatCard label="Failed runs (24h)" value={s.failed_runs_24h} hint="backup jobs" icon={XCircle} tone={s.failed_runs_24h > 0 ? 'bad' : 'default'} href="/runs" />
          <StatCard label="Drift" value={s.drift_count} hint="desired vs actual" icon={GitCompareArrows} tone={s.drift_count > 0 ? 'warn' : 'default'} href="/drift" />
          <StatCard label="Disk low" value={s.disk_low_count} hint="under 10% free" icon={HardDrive} tone={s.disk_low_count > 0 ? 'bad' : 'default'} href="/servers" />
        </div>
      </Card>

      <div className="mt-4 grid gap-4 lg:grid-cols-3">
        <Card className="lg:col-span-2">
          <CardHeader className="flex-wrap">
            <div>
              <CardTitle>Backup results, 14 days</CardTitle>
              <CardDescription>Runs by status per day</CardDescription>
            </div>
            <div className="flex items-center gap-3 font-mono text-[10px] uppercase tracking-[0.08em] text-muted-foreground">
              <span className="flex items-center gap-1.5"><span className="h-[7px] w-[7px] rounded-[1px] bg-ok" aria-hidden /> Success</span>
              <span className="flex items-center gap-1.5"><span className="h-[7px] w-[7px] rounded-[1px] bg-danger" aria-hidden /> Failed</span>
              <span className="flex items-center gap-1.5"><span className="h-[7px] w-[7px] rounded-[1px] bg-warning" aria-hidden /> Running</span>
            </div>
          </CardHeader>
          <CardContent>
            {stats14.isLoading ? (
              <div className="skeleton h-[220px] w-full" />
            ) : stats14.isError ? (
              <ErrorState message="Could not load run statistics" onRetry={() => void stats14.refetch()} />
            ) : (stats14.data?.series ?? []).every((x) => x.total === 0) ? (
              <EmptyState title="No backup runs recorded yet" description="Runs appear after agents report backup status or commands execute." />
            ) : (
              <RunsChart series={stats14.data!.series} />
            )}
          </CardContent>
        </Card>
        <Card className="flex min-h-0 flex-col">
          <CardHeader>
            <CardTitle>Needs action</CardTitle>
            <Badge tone={alerts.length ? 'warn' : 'ok'}>{alerts.length} alert{alerts.length === 1 ? '' : 's'}</Badge>
            <Link href="/incidents" className="ml-auto font-mono text-[10.5px] uppercase tracking-[0.08em] text-primary hover:underline">
              Incidents
            </Link>
          </CardHeader>
          <CardContent className="max-h-[268px] overflow-auto">
            {alerts.length === 0 ? (
              <EmptyState title="All clear" description="No active alerts." />
            ) : (
              <ul className="space-y-1.5">
                {alerts.map((a, i) => (
                  <li
                    key={i}
                    className="relative overflow-hidden rounded-[6px] border border-border bg-surface py-2 pl-3.5 pr-2.5 text-xs"
                  >
                    <span
                      className={cn('absolute inset-y-0 left-0 w-[2px]', a.level === 'error' ? 'bg-danger' : 'bg-warning')}
                      aria-hidden
                    />
                    <div className="flex items-start gap-1.5">
                      {a.level === 'error' ? (
                        <XCircle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-danger" aria-hidden />
                      ) : (
                        <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-warning" aria-hidden />
                      )}
                      <div className="min-w-0">
                        <p className="font-medium">
                          {a.server ? (
                            <Link href={`/servers/${a.server_id}`} className="hover:text-primary hover:underline">{a.server}</Link>
                          ) : (
                            'Fleet'
                          )}{' '}
                          <span className="font-mono text-[10px] font-normal text-muted-foreground">· {a.kind}</span>
                        </p>
                        <p className="mt-0.5 text-muted-foreground">{a.message}</p>
                      </div>
                    </div>
                  </li>
                ))}
              </ul>
            )}
          </CardContent>
        </Card>
      </div>

      <Card className="mt-4">
        <CardHeader>
          <div>
            <CardTitle>Servers</CardTitle>
            <CardDescription>Status, last backup and disk for every registered server</CardDescription>
          </div>
          <Link href="/servers" className="font-mono text-[10.5px] uppercase tracking-[0.08em] text-primary hover:underline">
            View all
          </Link>
        </CardHeader>
        <CardContent className="p-0">
          {servers.length === 0 ? (
            <EmptyState
              title="No servers yet"
              description="Add a client, register a server and issue an agent bundle."
              action={<Link href="/servers" className="text-xs text-primary hover:underline">Go to servers</Link>}
            />
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-sm">
                <thead>
                  <tr className="border-y border-border text-left text-muted-foreground">
                    <th className="px-4 py-2 font-medium">Server</th>
                    <th className="px-3 py-2 font-medium">Client</th>
                    <th className="px-3 py-2 font-medium">Status</th>
                    <th className="px-3 py-2 font-medium">Backuply</th>
                    <th className="px-3 py-2 font-medium">License</th>
                    <th className="px-3 py-2 font-medium">Last seen</th>
                    <th className="px-3 py-2 font-medium">Disk free</th>
                  </tr>
                </thead>
                <tbody>
                  {servers.map((srv) => (
                    <tr key={srv.id} className="border-b border-border last:border-0 hover:bg-surface-muted/60">
                      <td className="px-4 py-2.5">
                        <Link href={`/servers/${srv.id}`} className="font-medium hover:text-primary hover:underline">{srv.name}</Link>
                        {srv.hostname && <p className="font-mono text-[10.5px] text-muted-foreground">{srv.hostname}</p>}
                      </td>
                      <td className="px-3 py-2.5 text-muted-foreground">{srv.client_name}</td>
                      <td className="px-3 py-2.5">
                        {srv.status === 'disabled' ? (
                          <StatusPill status="disabled" />
                        ) : srv.heartbeat_healthy ? (
                          <StatusPill status="healthy" />
                        ) : (
                          <StatusPill status="offline" />
                        )}
                      </td>
                      <td className="tabular px-3 py-2.5 font-mono text-xs">{srv.backuply_version || '—'}</td>
                      <td className="px-3 py-2.5">{srv.license_status ? `${srv.license_type} · ${srv.license_status}` : '—'}</td>
                      <td className="tabular px-3 py-2.5 font-mono text-xs whitespace-nowrap">{fmtAgo(srv.last_seen_at)}</td>
                      <td className="tabular px-3 py-2.5 font-mono text-xs">
                        {srv.disk.length === 0
                          ? '—'
                          : srv.disk.map((dk) => `${dk.path} ${fmtPct(dk.free_bytes, dk.total_bytes)} (${fmtBytes(dk.free_bytes)})`).join(' · ')}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </CardContent>
      </Card>

      <Card className="mt-4">
        <CardHeader>
          <div>
            <CardTitle>Recent runs</CardTitle>
            <CardDescription>Newest backup activity across the fleet</CardDescription>
          </div>
          <Link href="/runs" className="font-mono text-[10.5px] uppercase tracking-[0.08em] text-primary hover:underline">
            All runs
          </Link>
        </CardHeader>
        <CardContent className="p-0">
          {recentRuns.length === 0 ? (
            <EmptyState title="No runs yet" />
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-sm">
                <thead>
                  <tr className="border-y border-border text-left text-muted-foreground">
                    <th className="px-4 py-2 font-medium">Started</th>
                    <th className="px-3 py-2 font-medium">Server</th>
                    <th className="px-3 py-2 font-medium">User</th>
                    <th className="px-3 py-2 font-medium">Job</th>
                    <th className="px-3 py-2 font-medium">Status</th>
                    <th className="px-3 py-2 font-medium">Size</th>
                  </tr>
                </thead>
                <tbody>
                  {recentRuns.map((r) => (
                    <tr key={r.id} className="border-b border-border last:border-0 hover:bg-surface-muted/60">
                      <td className="tabular px-4 py-2.5 font-mono text-xs whitespace-nowrap">{fmtAgo(r.started_at)}</td>
                      <td className="px-3 py-2.5"><Link className="font-medium hover:text-primary hover:underline" href={`/servers/${r.server_id}`}>{r.server_name}</Link></td>
                      <td className="px-3 py-2.5 font-mono text-xs">{r.user_name}</td>
                      <td className="px-3 py-2.5">{r.job_name}</td>
                      <td className="px-3 py-2.5"><StatusPill status={r.status} /></td>
                      <td className="tabular px-3 py-2.5 font-mono text-xs">{r.size}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </CardContent>
      </Card>
    </>
  );
}
