'use client';

import * as React from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { fmtBytes, fmtDate } from '@/lib/utils';
import type { AlertSettingsResponse, MetricPoint, MetricsResponse, MonitorRules, ProcSample, Server } from '@/lib/types';

type OverlayRun = { id: string; kind: string; status: string; started_at: string | null; finished_at: string | null };
import { Badge } from './ui/badge';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from './ui/card';
import { EmptyState, ErrorState, LoadingBlock, Notice } from './ui/feedback';
import { Button } from './ui/button';
import { Input } from './ui/input';

const RANGES = ['1h', '24h', '7d', '90d'] as const;
type RangeKey = (typeof RANGES)[number];

type ChartSeries = { at: string; avg?: number; max?: number; min?: number };

function LineChart({
  title,
  series,
  unit,
  maxHint,
  minHint,
  invert,
  runs,
}: {
  title: string;
  series: ChartSeries[];
  unit: string;
  maxHint?: number;
  minHint?: number;
  invert?: boolean;
  runs?: OverlayRun[];
}) {
  const pts = series.filter((p) => p.avg !== undefined || p.max !== undefined);
  if (pts.length === 0) {
    return (
      <div className="rounded-[8px] border border-border p-3">
        <p className="mb-2 text-xs font-medium text-muted-foreground">{title}</p>
        <p className="text-xs text-muted-foreground">No history yet for this range.</p>
      </div>
    );
  }
  const vals: number[] = [];
  for (const p of pts) {
    for (const v of [p.avg, p.max, p.min]) if (typeof v === 'number' && isFinite(v)) vals.push(v);
  }
  const dataMax = Math.max(...vals);
  const top = maxHint !== undefined ? Math.max(maxHint, dataMax) : Math.max(dataMax * 1.1, 1);
  const bottom = minHint !== undefined ? minHint : 0;
  const W = 520;
  const H = 130;
  const PAD = 6;
  const x = (i: number) => (pts.length === 1 ? W / 2 : PAD + (i / (pts.length - 1)) * (W - 2 * PAD));
  const y = (v: number) => H - PAD - ((v - bottom) / Math.max(top - bottom, 1e-9)) * (H - 2 * PAD);
  const path = (key: 'avg' | 'max' | 'min') => {
    let d = '';
    let open = false;
    pts.forEach((p, i) => {
      const v = p[key];
      if (typeof v !== 'number' || !isFinite(v)) {
        open = false;
        return;
      }
      d += `${open ? 'L' : 'M'}${x(i).toFixed(1)},${y(v).toFixed(1)}`;
      open = true;
    });
    return d;
  };
  const last = pts[pts.length - 1];
  const t0 = new Date(pts[0].at).getTime();
  const t1 = new Date(pts[pts.length - 1].at).getTime();
  const overlays = (runs ?? []).filter((r) => {
    if (!r.started_at) return false;
    const a = new Date(r.started_at).getTime();
    const b = r.finished_at ? new Date(r.finished_at).getTime() : a + 60000;
    return b >= t0 && a <= t1 && t1 > t0;
  });
  const fmt = (v?: number) => (typeof v === 'number' ? `${v.toFixed(unit === 'B/s' ? 0 : 1)} ${unit}` : '—');
  return (
    <div className="rounded-[8px] border border-border p-3">
      <div className="mb-1 flex flex-wrap items-baseline justify-between gap-2">
        <p className="text-xs font-medium text-muted-foreground">{title}</p>
        <p className="text-xs tabular text-muted-foreground">
          latest <span className="font-medium text-foreground">{fmt(last?.avg)}</span>
          {typeof last?.max === 'number' && last.max !== last.avg ? ` · max ${fmt(last.max)}` : ''}
          {typeof last?.min === 'number' && last.min !== last.avg ? ` · min ${fmt(last.min)}` : ''}
        </p>
      </div>
      <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" className="h-32 w-full" role="img" aria-label={`${title} chart`}>
        {[0, 0.5, 1].map((f) => (
          <line key={f} x1={0} x2={W} y1={PAD + f * (H - 2 * PAD)} y2={PAD + f * (H - 2 * PAD)} stroke="var(--border)" strokeWidth="0.6" />
        ))}
        {overlays.map((r) => {
          const a = new Date(r.started_at as string).getTime();
          const b = r.finished_at ? new Date(r.finished_at).getTime() : a + 60000;
          const xa = PAD + ((Math.max(a, t0) - t0) / (t1 - t0)) * (W - 2 * PAD);
          const xb = PAD + ((Math.min(Math.max(b, a + 1000), t1) - t0) / (t1 - t0)) * (W - 2 * PAD);
          const color = /restore/i.test(r.kind) ? '#d97706' : /backup/i.test(r.kind) ? '#2563eb' : '#6b7280';
          return <rect key={r.id} x={xa} y={PAD} width={Math.max(2, xb - xa)} height={H - 2 * PAD} fill={color} opacity="0.16" />;
        })}
        <path d={path('max')} fill="none" stroke="var(--muted-foreground)" strokeOpacity="0.55" strokeWidth="1" strokeDasharray="3 3" />
        {pts.some((p) => typeof p.min === 'number') && (
          <path d={path('min')} fill="none" stroke="var(--muted-foreground)" strokeOpacity="0.7" strokeWidth="1" />
        )}
        <path d={path('avg')} fill="none" stroke={invert ? 'var(--warning, #d97706)' : 'var(--primary)'} strokeWidth="1.6" />
      </svg>
      <div className="flex justify-between text-[10px] text-muted-foreground">
        <span>{fmtDate(pts[0].at)}</span>
        <span>{top.toFixed(unit === 'B/s' ? 0 : 0)} {unit} scale</span>
        <span>{fmtDate(pts[pts.length - 1].at)}</span>
      </div>
    </div>
  );
}

function series(points: MetricPoint[], avgKey: keyof MetricPoint, maxKey: keyof MetricPoint): ChartSeries[] {
  return points.map((p) => ({
    at: p.at,
    avg: typeof p[avgKey] === 'number' ? (p[avgKey] as number) : undefined,
    max: typeof p[maxKey] === 'number' ? (p[maxKey] as number) : undefined,
  }));
}

function seriesMin(points: MetricPoint[], avgKey: keyof MetricPoint, minKey: keyof MetricPoint): ChartSeries[] {
  return points.map((p) => ({
    at: p.at,
    avg: typeof p[avgKey] === 'number' ? (p[avgKey] as number) : undefined,
    min: typeof p[minKey] === 'number' ? (p[minKey] as number) : undefined,
  }));
}

function bps(v?: number): string {
  if (typeof v !== 'number') return 'not available';
  if (v < 1024) return `${v.toFixed(0)} B/s`;
  if (v < 1024 * 1024) return `${(v / 1024).toFixed(1)} KB/s`;
  return `${(v / (1024 * 1024)).toFixed(2)} MB/s`;
}

function StatCard({ label, value, sub }: { label: string; value: React.ReactNode; sub?: React.ReactNode }) {
  return (
    <Card className="p-4">
      <p className="text-xs text-muted-foreground">{label}</p>
      <p className="mt-1 text-xl font-semibold tabular">{value}</p>
      {sub && <p className="mt-1 text-[11px] text-muted-foreground">{sub}</p>}
    </Card>
  );
}

function ProcTable({ title, list, metric }: { title: string; list: ProcSample[]; metric: 'cpu' | 'mem' | 'io' }) {
  return (
    <div className="rounded-[8px] border border-border">
      <p className="border-b border-border px-3 py-2 text-xs font-medium text-muted-foreground">{title}</p>
      {list.length === 0 ? (
        <p className="p-3 text-xs text-muted-foreground">not available</p>
      ) : (
        <table className="w-full text-[12px]">
          <tbody>
            {list.slice(0, 10).map((p) => (
              <tr key={p.pid} className="border-b border-border last:border-0">
                <td className="px-3 py-1.5 font-mono text-[11px] text-muted-foreground">{p.pid}</td>
                <td className="max-w-[140px] truncate px-1 py-1.5">{p.name}</td>
                <td className="px-3 py-1.5 text-right tabular">
                  {metric === 'cpu'
                    ? `${p.cpu_pct.toFixed(1)}%`
                    : metric === 'mem'
                      ? `${(p.mem_pct ?? 0).toFixed(1)}% · ${fmtBytes(p.rss_bytes ?? 0)}`
                      : bps(p.io_bps)}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  );
}

const RULE_FIELDS: { key: keyof MonitorRules; label: string; step?: string }[] = [
  { key: 'cpu_warn_pct', label: 'CPU warn %' },
  { key: 'cpu_crit_pct', label: 'CPU critical %' },
  { key: 'cpu_for_sec', label: 'CPU duration (s)', step: '10' },
  { key: 'mem_warn_pct', label: 'RAM available warn %' },
  { key: 'mem_crit_pct', label: 'RAM available critical %' },
  { key: 'mem_for_sec', label: 'RAM duration (s)', step: '10' },
  { key: 'disk_warn_pct', label: 'Disk/inode warn %' },
  { key: 'disk_crit_pct', label: 'Disk/inode critical %' },
  { key: 'disk_for_sec', label: 'Disk duration (s)', step: '10' },
  { key: 'io_warn_pct', label: 'Disk busy warn %' },
  { key: 'io_crit_pct', label: 'Disk busy critical %' },
  { key: 'io_for_sec', label: 'Disk busy duration (s)', step: '10' },
  { key: 'load_warn', label: 'Load/thread warn', step: '0.1' },
  { key: 'load_crit', label: 'Load/thread critical', step: '0.1' },
  { key: 'load_for_sec', label: 'Load duration (s)', step: '10' },
];

function AlertSettingsCard({ server }: { server: Server }) {
  const qc = useQueryClient();
  const q = useQuery({ queryKey: ['alert-settings', server.id], queryFn: () => api.alertSettings(server.id) });
  const [draft, setDraft] = React.useState<Record<string, string>>({});
  const [msg, setMsg] = React.useState<{ tone: 'ok' | 'err'; text: string } | null>(null);
  const data: AlertSettingsResponse | undefined = q.data;
  React.useEffect(() => {
    if (data) {
      const d: Record<string, string> = {};
      for (const f of RULE_FIELDS) d[f.key] = String(data.effective[f.key]);
      setDraft(d);
    }
  }, [data]);
  const save = useMutation({
    mutationFn: (body: { settings: Record<string, unknown>; muted_until?: string | null }) => api.updateAlertSettings(server.id, body),
    onSuccess: (res) => {
      qc.setQueryData(['alert-settings', server.id], res);
      setMsg({ tone: 'ok', text: res.muted ? `Saved. Alerts muted until ${fmtDate(res.muted_until ?? undefined)}.` : 'Saved alert thresholds.' });
      void qc.invalidateQueries({ queryKey: ['alerts'] });
    },
    onError: (e) => setMsg({ tone: 'err', text: e instanceof Error ? e.message : 'Could not save alert settings' }),
  });
  if (q.isLoading) return null;
  if (q.isError || !data) return null;
  const mute = (minutes: number | null) => {
    // The PUT replaces the stored settings object, so always send the full
    // effective threshold set (edited values) to keep existing overrides.
    const settings: Record<string, unknown> = {};
    for (const f of RULE_FIELDS) {
      const n = Number(draft[f.key]);
      if (draft[f.key] === '' || Number.isNaN(n)) {
        setMsg({ tone: 'err', text: `${f.label} must be a number` });
        return;
      }
      settings[f.key] = n;
    }
    const mutedUntil = minutes === null ? null : new Date(Date.now() + minutes * 60000).toISOString();
    setMsg(null);
    save.mutate({ settings, muted_until: mutedUntil });
  };
  const saveThresholds = () => {
    const settings: Record<string, unknown> = {};
    for (const f of RULE_FIELDS) {
      const n = Number(draft[f.key]);
      if (draft[f.key] === '' || Number.isNaN(n)) {
        setMsg({ tone: 'err', text: `${f.label} must be a number` });
        return;
      }
      settings[f.key] = n;
    }
    setMsg(null);
    save.mutate({ settings, muted_until: data.muted_until ?? null });
  };
  return (
    <Card>
      <CardHeader>
        <div>
          <CardTitle>Monitoring alerts</CardTitle>
          <CardDescription>
            Defaults: CPU 85/95% 10 min · available RAM &lt;15/5% 5 min · disk and inodes 85/95% 5 min · disk busy 85/95% 10 min ·
            load per thread 1.5/3 10 min · SMART/RAID at once. Alerts open and resolve through the same channels as backup alerts.
          </CardDescription>
        </div>
        {data.muted && <Badge tone="warn">Muted until {fmtDate(data.muted_until ?? undefined)}</Badge>}
      </CardHeader>
      <CardContent className="space-y-3">
        {msg && <Notice tone={msg.tone === 'ok' ? 'ok' : 'err'}>{msg.text}</Notice>}
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-xs text-muted-foreground">Mute this server:</span>
          <Button size="sm" variant="outline" onClick={() => mute(60)} disabled={save.isPending}>1 hour</Button>
          <Button size="sm" variant="outline" onClick={() => mute(6 * 60)} disabled={save.isPending}>6 hours</Button>
          <Button size="sm" variant="outline" onClick={() => mute(24 * 60)} disabled={save.isPending}>24 hours</Button>
          <Button size="sm" variant="ghost" onClick={() => mute(null)} disabled={save.isPending || !data.muted}>Unmute</Button>
        </div>
        <details>
          <summary className="cursor-pointer text-xs font-medium text-muted-foreground">Edit thresholds for this server</summary>
          <div className="mt-3 grid gap-2 sm:grid-cols-3 lg:grid-cols-5">
            {RULE_FIELDS.map((f) => (
              <label key={f.key} className="block text-[11px] text-muted-foreground">
                {f.label}
                <Input
                  className="mt-1 h-8 text-xs"
                  type="number"
                  step={f.step ?? '1'}
                  value={draft[f.key] ?? ''}
                  onChange={(e) => setDraft((d) => ({ ...d, [f.key]: e.target.value }))}
                />
              </label>
            ))}
          </div>
          <div className="mt-3 flex justify-end">
            <Button size="sm" onClick={saveThresholds} disabled={save.isPending}>{save.isPending ? 'Saving…' : 'Save thresholds'}</Button>
          </div>
        </details>
      </CardContent>
    </Card>
  );
}

export function MonitoringTab({ server, runs }: { server: Server; runs?: OverlayRun[] }) {
  const [range, setRange] = React.useState<RangeKey>('1h');
  const [nowMs, setNowMs] = React.useState(0);
  React.useEffect(() => {
    const id = window.setInterval(() => setNowMs(Date.now()), 3000);
    return () => window.clearInterval(id);
  }, []);
  const q = useQuery({
    queryKey: ['metrics', server.id, range],
    queryFn: () => api.serverMetrics(server.id, range),
    refetchInterval: 3000,
    retry: 1,
  });
  const data: MetricsResponse | undefined = q.data;

  if (q.isLoading && !data) return <LoadingBlock />;
  if (q.isError && !data) {
    return <ErrorState message={q.error instanceof Error ? q.error.message : 'Failed to load monitoring data'} onRetry={() => void q.refetch()} />;
  }
  const cur = data?.current;
  const points = data?.points ?? [];
  const specs = data?.specs;

  if (!data || (!cur && !specs && points.length === 0)) {
    return (
      <Card>
        <CardContent className="p-4">
          <EmptyState
            title={server.last_seen_at ? 'No monitoring data yet' : 'Waiting for the agent'}
            description="The agent sends server specs and 10-second samples once the new monitoring agent is running."
          />
        </CardContent>
      </Card>
    );
  }

  const cpuSeries = series(points, 'cpu_pct', 'cpu_max');
  const memSeries = seriesMin(points, 'mem_avail_pct', 'mem_avail_min');
  const diskSeries = series(points, 'disk_max_pct', 'disk_max_pct_max');
  const ioSeries = series(points, 'io_busy_pct', 'io_busy_pct_max');
  const rxSeries = series(points, 'net_rx_bps', 'net_rx_bps_max');
  const txSeries = series(points, 'net_tx_bps', 'net_tx_bps_max');
  const memPct = cur && cur.mem.total_bytes > 0 ? (cur.mem.available_bytes / cur.mem.total_bytes) * 100 : undefined;
  const diskMax = cur?.disks && cur.disks.length > 0 ? Math.max(...cur.disks.map((d) => d.used_pct)) : undefined;
  const ioMax = cur?.io && cur.io.length > 0 ? Math.max(...cur.io.map((d) => d.busy_pct)) : undefined;
  const loadPerThread = cur && specs && specs.threads && specs.threads > 0 ? cur.cpu.load1 / specs.threads : undefined;
  const stale = data.current_at ? (nowMs > 0 && nowMs - new Date(data.current_at).getTime() > 45000) : true;

  return (
    <div className="space-y-4">
      {stale && (
        <Notice tone="warn">
          No fresh sample in the last 45 seconds{data.current_at ? ` (last: ${fmtDate(data.current_at)})` : ''}. Values below are the
          last known sample; history continues when the agent reconnects.
        </Notice>
      )}

      <Card>
        <CardHeader>
          <div>
            <CardTitle>Monitoring</CardTitle>
            <CardDescription>
              Read-only system telemetry from the agent (10 s samples, refreshed every 3 s while this tab is open).
            </CardDescription>
          </div>
          <div className="flex items-center gap-1" role="group" aria-label="History range">
            {RANGES.map((r) => (
              <button
                key={r}
                type="button"
                onClick={() => setRange(r)}
                className={`rounded-[6px] border px-2.5 py-1 text-xs ${range === r ? 'border-primary bg-primary/10 font-medium text-foreground' : 'border-border text-muted-foreground hover:text-foreground'}`}
                aria-pressed={range === r}
              >
                {r}
              </button>
            ))}
          </div>
        </CardHeader>
        <CardContent className="pt-0">
          <p className="text-[11px] text-muted-foreground">
            Source: {data.source} · bucket {data.bucket_sec}s · {points.length} points · latest sample{' '}
            {data.current_at ? fmtDate(data.current_at) : 'not available'}
          </p>
        </CardContent>
      </Card>

      <AlertSettingsCard server={server} />

      {cur ? (
        <>
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-6">
            <StatCard
              label="CPU usage"
              value={`${cur.cpu.usage_pct.toFixed(1)}%`}
              sub={`iowait ${cur.cpu.iowait_pct.toFixed(1)}% · steal ${cur.cpu.steal_pct.toFixed(1)}% · ${cur.cpu.procs} procs`}
            />
            <StatCard
              label="Available memory"
              value={memPct !== undefined ? `${memPct.toFixed(1)}%` : 'not available'}
              sub={`${fmtBytes(cur.mem.available_bytes)} available of ${fmtBytes(cur.mem.total_bytes)} (${
                cur.mem.cache_bytes > 0 ? `cache ${fmtBytes(cur.mem.cache_bytes)}` : 'cache unknown'
              })`}
            />
            <StatCard
              label="Disk space (max mount)"
              value={diskMax !== undefined ? `${diskMax.toFixed(1)}% used` : 'not available'}
              sub={cur.disks && cur.disks.length > 0 ? `${cur.disks.length} filesystem${cur.disks.length === 1 ? '' : 's'}` : 'no local mounts read'}
            />
            <StatCard
              label="Disk busy (max device)"
              value={ioMax !== undefined ? `${ioMax.toFixed(1)}%` : 'not available'}
              sub={cur.io && cur.io.length > 0 ? cur.io.map((d) => `${d.device} r/w ${(d.read_bps / 1048576).toFixed(2)}/${(d.write_bps / 1048576).toFixed(2)} MB/s`).join(' · ') : 'diskstats not available'}
            />
            <StatCard
              label="Network"
              value={cur.net && cur.net.length > 0 ? bps(cur.net.reduce((a, n) => a + n.rx_bps, 0)) : 'not available'}
              sub={cur.net && cur.net.length > 0 ? `in · out ${bps(cur.net.reduce((a, n) => a + n.tx_bps, 0))} · ${cur.net.length} iface` : 'netdev not available'}
            />
            <StatCard
              label="Load average"
              value={`${cur.cpu.load1.toFixed(2)} / ${cur.cpu.load5.toFixed(2)} / ${cur.cpu.load15.toFixed(2)}`}
              sub={loadPerThread !== undefined ? `${loadPerThread.toFixed(2)} per thread · uptime ${Math.floor(cur.uptime_sec / 86400)}d ${Math.floor((cur.uptime_sec % 86400) / 3600)}h` : `uptime ${Math.floor(cur.uptime_sec / 86400)}d`}
            />
          </div>

          {cur.health && ((cur.health.smart && cur.health.smart.length > 0) || (cur.health.raid && cur.health.raid.present)) && (
            <Card className="p-4">
              <p className="mb-2 text-xs font-medium text-muted-foreground">Disk health</p>
              <div className="flex flex-wrap items-center gap-2">
                {(cur.health.smart ?? []).map((d) => (
                  <Badge key={d.device} tone={d.passed === true ? 'ok' : d.passed === false ? 'bad' : 'muted'}>
                    {d.device}: {d.passed === true ? 'SMART passed' : d.passed === false ? 'SMART FAILED' : 'SMART not available'}
                  </Badge>
                ))}
                {cur.health.raid?.present && (
                  <Badge tone={cur.health.raid.degraded ? 'bad' : 'ok'}>RAID {cur.health.raid.degraded ? 'degraded' : 'healthy'}</Badge>
                )}
              </div>
              {cur.health.raid?.detail && <pre className="mt-2 max-h-24 overflow-auto text-[11px] text-muted-foreground">{cur.health.raid.detail}</pre>}
            </Card>
          )}

          <div className="grid gap-3 lg:grid-cols-2">
            <LineChart title="CPU usage % (avg solid, max dashed)" series={cpuSeries} unit="%" maxHint={100}  runs={runs} />
            <LineChart title="Available memory % (avg solid, min solid)" series={memSeries} unit="%" maxHint={100}  runs={runs} />
            <LineChart title="Disk space used % (max mount)" series={diskSeries} unit="%" maxHint={100}  runs={runs} />
            <LineChart title="Disk busy % (max device)" series={ioSeries} unit="%" maxHint={100}  runs={runs} />
            <LineChart title="Network received" series={rxSeries} unit="B/s"  runs={runs} />
            <LineChart title="Network sent" series={txSeries} unit="B/s"  runs={runs} />
          </div>

          <div className="grid gap-4 lg:grid-cols-2">
            <Card>
              <CardHeader>
                <CardTitle>Filesystems</CardTitle>
                <CardDescription>Live usage from statfs; inodes shown when available.</CardDescription>
              </CardHeader>
              <CardContent className="p-0">
                {!cur.disks || cur.disks.length === 0 ? (
                  <EmptyState title="No local filesystems read" />
                ) : (
                  <div className="overflow-x-auto">
                    <table className="w-full text-sm">
                      <thead>
                        <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                          <th className="px-3 py-2 font-medium">Mount</th>
                          <th className="px-3 py-2 font-medium">Used</th>
                          <th className="px-3 py-2 font-medium">Free</th>
                          <th className="px-3 py-2 font-medium">Used %</th>
                          <th className="px-3 py-2 font-medium">Inodes</th>
                        </tr>
                      </thead>
                      <tbody>
                        {cur.disks.map((d) => (
                          <tr key={d.mountpoint} className="border-b border-border last:border-0">
                            <td className="px-3 py-2">
                              <span className="font-mono text-[12px]">{d.mountpoint}</span>
                              <span className="block text-[10px] text-muted-foreground">{d.device} · {d.fstype}</span>
                            </td>
                            <td className="px-3 py-2 tabular">{fmtBytes(d.used_bytes)}</td>
                            <td className="px-3 py-2 tabular">{fmtBytes(d.free_bytes)}</td>
                            <td className="px-3 py-2 tabular">{d.used_pct.toFixed(1)}%</td>
                            <td className="px-3 py-2 tabular">{d.inodes_valid ? `${d.inodes_pct?.toFixed(1)}%` : 'not available'}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                )}
              </CardContent>
            </Card>

            <Card>
              <CardHeader>
                <CardTitle>Disk I/O</CardTitle>
                <CardDescription>From /proc/diskstats (per physical disk).</CardDescription>
              </CardHeader>
              <CardContent className="p-0">
                {!cur.io || cur.io.length === 0 ? (
                  <EmptyState title="No disk I/O data" description="diskstats could not be read or no physical disks matched." />
                ) : (
                  <div className="overflow-x-auto">
                    <table className="w-full text-sm">
                      <thead>
                        <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                          <th className="px-3 py-2 font-medium">Device</th>
                          <th className="px-3 py-2 font-medium">Read</th>
                          <th className="px-3 py-2 font-medium">Write</th>
                          <th className="px-3 py-2 font-medium">IOPS</th>
                          <th className="px-3 py-2 font-medium">Latency</th>
                          <th className="px-3 py-2 font-medium">Busy</th>
                        </tr>
                      </thead>
                      <tbody>
                        {cur.io.map((d) => (
                          <tr key={d.device} className="border-b border-border last:border-0">
                            <td className="px-3 py-2 font-mono text-[12px]">{d.device}</td>
                            <td className="px-3 py-2 tabular">{bps(d.read_bps)}</td>
                            <td className="px-3 py-2 tabular">{bps(d.write_bps)}</td>
                            <td className="px-3 py-2 tabular">{(d.read_iops + d.write_iops).toFixed(1)}</td>
                            <td className="px-3 py-2 tabular">{d.latency_ms.toFixed(2)} ms</td>
                            <td className="px-3 py-2 tabular">{d.busy_pct.toFixed(1)}%</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                )}
              </CardContent>
            </Card>
          </div>

          <div className="grid gap-4 lg:grid-cols-3">
            <ProcTable title="Top processes by CPU" list={cur.top_cpu ?? []} metric="cpu" />
            <ProcTable title="Top processes by RAM" list={cur.top_mem ?? []} metric="mem" />
            <ProcTable title="Top processes by disk I/O" list={cur.top_io ?? []} metric="io" />
          </div>

          <Card>
            <CardHeader>
              <CardTitle>Services</CardTitle>
              <CardDescription>Detected installed services (systemctl), checked every 30 s by the agent.</CardDescription>
            </CardHeader>
            <CardContent>
              {!cur.services || cur.services.length === 0 ? (
                <p className="text-sm text-muted-foreground">not available (systemctl unavailable or no known units installed)</p>
              ) : (
                <div className="flex flex-wrap gap-2">
                  {cur.services.map((sv) => (
                    <Badge key={sv.name} tone={sv.active ? 'ok' : 'bad'}>
                      {sv.name} · {sv.status}
                    </Badge>
                  ))}
                </div>
              )}
            </CardContent>
          </Card>
        </>
      ) : (
        <Notice tone="warn">No live sample has arrived yet; only server specs are available so far.</Notice>
      )}

      <Card>
        <CardHeader>
          <CardTitle>Server specifications</CardTitle>
          <CardDescription>
            Collected at agent start, once a day and on refresh{data.specs_at ? ` · last ${fmtDate(data.specs_at)}` : ''}.
          </CardDescription>
        </CardHeader>
        <CardContent>
          {!specs ? (
            <p className="text-sm text-muted-foreground">not available yet</p>
          ) : (
            <div className="space-y-4">
              <div className="grid gap-x-6 gap-y-2 text-sm sm:grid-cols-2 lg:grid-cols-3">
                <div><span className="text-muted-foreground">Hostname: </span>{specs.hostname || 'not available'}</div>
                <div><span className="text-muted-foreground">OS: </span>{specs.os || 'not available'}</div>
                <div><span className="text-muted-foreground">Kernel: </span>{specs.kernel || 'not available'}</div>
                <div><span className="text-muted-foreground">Virtualization: </span>{specs.virt || 'not available'}</div>
                <div><span className="text-muted-foreground">Control panel: </span>{specs.panel || 'none detected'}</div>
                <div><span className="text-muted-foreground">IP addresses: </span>{specs.ips && specs.ips.length > 0 ? specs.ips.join(', ') : 'not available'}</div>
                <div className="sm:col-span-2"><span className="text-muted-foreground">CPU: </span>{specs.cpu_model || 'not available'}</div>
                <div>
                  <span className="text-muted-foreground">CPU layout: </span>
                  {specs.sockets || 0} socket(s) · {specs.cores || 0} cores · {specs.threads || 0} threads
                </div>
                <div><span className="text-muted-foreground">Total RAM: </span>{specs.mem_total_bytes ? fmtBytes(specs.mem_total_bytes) : 'not available'}</div>
                <div><span className="text-muted-foreground">Swap: </span>{specs.swap_total_bytes ? fmtBytes(specs.swap_total_bytes) : 'none / not available'}</div>
              </div>
              <div className="grid gap-4 lg:grid-cols-2">
                <div>
                  <p className="mb-1 text-xs font-medium text-muted-foreground">Disks</p>
                  {!specs.disks || specs.disks.length === 0 ? (
                    <p className="text-sm text-muted-foreground">not available</p>
                  ) : (
                    <table className="w-full text-sm">
                      <thead>
                        <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                          <th className="py-1.5 pr-2 font-medium">Name</th>
                          <th className="py-1.5 pr-2 font-medium">Model</th>
                          <th className="py-1.5 pr-2 font-medium">Size</th>
                          <th className="py-1.5 font-medium">Media</th>
                        </tr>
                      </thead>
                      <tbody>
                        {specs.disks.map((d) => (
                          <tr key={d.name} className="border-b border-border last:border-0">
                            <td className="py-1.5 pr-2 font-mono text-[12px]">{d.name}</td>
                            <td className="py-1.5 pr-2">{d.model || 'unknown'}</td>
                            <td className="py-1.5 pr-2 tabular">{d.size_bytes ? fmtBytes(d.size_bytes) : 'unknown'}</td>
                            <td className="py-1.5">{d.media}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  )}
                </div>
                <div>
                  <p className="mb-1 text-xs font-medium text-muted-foreground">Network interfaces</p>
                  {!specs.nics || specs.nics.length === 0 ? (
                    <p className="text-sm text-muted-foreground">not available</p>
                  ) : (
                    <ul className="space-y-1 text-sm">
                      {specs.nics.map((n) => (
                        <li key={n.name}>
                          <span className="font-mono text-[12px]">{n.name}</span>
                          <span className="text-muted-foreground"> · link speed {n.speed_mbps ? `${n.speed_mbps} Mb/s` : 'unknown'}</span>
                        </li>
                      ))}
                    </ul>
                  )}
                </div>
              </div>
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
