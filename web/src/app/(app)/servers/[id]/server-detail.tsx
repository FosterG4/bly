'use client';

import * as React from 'react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  AlertTriangle,
  ArrowLeft,
  CircleCheck,
  CircleX,
  HardDrive,
  KeyRound,
  Play,
  RefreshCw,
  RotateCcw,
  Settings,
  ShieldAlert,
  Terminal,
  Trash2,
  Plus,
} from 'lucide-react';
import { toast } from 'sonner';
import { api, ApiError } from '@/lib/api';
import { fmtAgo, fmtBytes, fmtDate, fmtPct, hasRole } from '@/lib/utils';
import { useAuth } from '@/components/auth-provider';
import { PageHeader } from '@/components/page-header';
import { StatusPill } from '@/components/status-pill';
import { CommandDialog } from '@/components/command-dialog';
import { JobDialog, type JobDialogMode } from '@/components/job-dialog';
import { AddDestinationDialog } from '@/components/add-destination-dialog';
import { queuePendingDownload } from '@/components/download-watcher';
import { MonitoringTab } from '@/components/monitoring-tab';
import { BundleDialog, ConfirmActionDialog } from '@/components/server-actions';
import { CopyCommand } from '@/components/install-command';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Badge } from '@/components/ui/badge';
import { EmptyState, ErrorState, LoadingBlock, Notice } from '@/components/ui/feedback';
import { Dialog, DialogContent } from '@/components/ui/dialog';
import { Input, Label, Select } from '@/components/ui/input';
import type { ActualJob, BackuplyLogFile, Command, InstallCommand, Server } from '@/lib/types';

const TABS = ['overview', 'monitoring', 'services', 'users', 'backups', 'jobs', 'inventory', 'tasks', 'logs', 'runs', 'settings', 'commands'] as const;

// Human labels for the Backuply settings reported by the agent (act=settings /
// act=email). Keys are the Backuply field names; secrets are never collected.
const SETTING_ROWS: [string, string, 'text' | 'flag'][] = [
  ['soft_email', 'Backuply email (sender)', 'text'],
  ['from_email', 'From email', 'text'],
  ['timezone', 'Timezone', 'text'],
  ['language', 'Language', 'text'],
  ['off', 'Notifications off', 'flag'],
  ['off_subject', 'Off subject', 'text'],
  ['off_message', 'Off message', 'text'],
  ['off_panel_link', 'Off panel link', 'text'],
  ['gzip', 'Gzip', 'flag'],
  ['download_storage_limit', 'Download storage limit', 'text'],
  ['max_allowed_packet', 'Max allowed packet', 'text'],
  ['sftp_timeout', 'SFTP timeout', 'text'],
  ['mail', 'Mail mode (1 = PHP mail, 2 = SMTP)', 'text'],
  ['mail_server', 'Mail server', 'text'],
  ['mail_port', 'Mail port', 'text'],
  ['mail_user', 'Mail user', 'text'],
  ['notify_via_slack', 'Notify via Slack', 'flag'],
  ['notify_via_discord', 'Notify via Discord', 'flag'],
  ['notify_via_custom', 'Notify via custom webhook', 'flag'],
  ['notify_via_pushbullet', 'Notify via Pushbullet', 'flag'],
  ['webhook_slack', 'Slack webhook', 'text'],
  ['webhook_discord', 'Discord webhook', 'text'],
  ['webhook_custom', 'Custom webhook', 'text'],
];
type Tab = (typeof TABS)[number];

function taskWhen(v: string): string {
  return /^\d{4}-\d{2}-\d{2}T/.test(v) ? fmtDate(v) : v;
}

function BackupsTab({
  server,
  canRestore,
  onRestore,
  onDownload,
  downloading,
}: {
  server: Server;
  canRestore: boolean;
  onRestore: (user: string, filename: string) => void;
  onDownload?: (user: string, filename: string) => void;
  downloading?: string | null;
}) {
  const [user, setUser] = React.useState('');
  const [kind, setKind] = React.useState('');
  const [query, setQuery] = React.useState('');
  const q = query.trim().toLowerCase();
  const rps = React.useMemo(
    () =>
      [...server.restore_points]
        .filter((r) => (!user || r.user === user) && (!kind || (r.type ?? '') === kind) && (!q || r.filename.toLowerCase().includes(q)))
        .sort((a, b) => (b.date ?? '').localeCompare(a.date ?? '') || b.filename.localeCompare(a.filename)),
    [server.restore_points, user, kind, q],
  );
  const users = Array.from(new Set(server.restore_points.map((r) => r.user))).sort();
  const kinds = Array.from(new Set(server.restore_points.map((r) => r.type ?? '').filter(Boolean))).sort();

  if (server.restore_points.length === 0) {
    return (
      <Card>
        <CardContent className="p-4">
          <EmptyState
            title={server.last_seen_at ? 'No restore points reported' : 'Waiting for the agent'}
            description={
              server.last_seen_at
                ? 'Backuply has no backups for local accounts yet (backuply --list_accounts --json).'
                : 'Restore points appear after the first sync from the agent.'
            }
          />
        </CardContent>
      </Card>
    );
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>Backups</CardTitle>
        <CardDescription>
          Restore points for local accounts from <code>backuply --list_accounts --user=U --json</code> ({server.restore_points.length}{' '}
          reported). Restore asks for the username confirmation before it runs.
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        <div className="flex flex-wrap items-end gap-2">
          <div className="min-w-[150px]">
            <Label htmlFor="bk-user">User</Label>
            <Select id="bk-user" value={user} onChange={(e) => setUser(e.target.value)}>
              <option value="">All users</option>
              {users.map((u) => (
                <option key={u} value={u}>{u}</option>
              ))}
            </Select>
          </div>
          <div className="min-w-[130px]">
            <Label htmlFor="bk-kind">Type</Label>
            <Select id="bk-kind" value={kind} onChange={(e) => setKind(e.target.value)}>
              <option value="">Any type</option>
              {kinds.map((k) => (
                <option key={k} value={k}>{k}</option>
              ))}
            </Select>
          </div>
          <div className="min-w-[200px] flex-1">
            <Label htmlFor="bk-q">Search filename</Label>
            <Input id="bk-q" placeholder="backup filename…" value={query} onChange={(e) => setQuery(e.target.value)} />
          </div>
        </div>
        {rps.length === 0 ? (
          <p className="py-4 text-center text-sm text-muted-foreground">No restore points match the filters.</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-sm">
              <thead>
                <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                  <th className="px-3 py-2 font-medium">User</th>
                  <th className="px-3 py-2 font-medium">File</th>
                  <th className="px-3 py-2 font-medium">Type</th>
                  <th className="px-3 py-2 font-medium">Method</th>
                  <th className="px-3 py-2 font-medium">Date</th>
                  <th className="px-3 py-2 font-medium">Size</th>
                  <th className="px-3 py-2 font-medium">Actions</th>
                </tr>
              </thead>
              <tbody>
                {rps.map((r) => (
                  <tr key={`${r.user}/${r.filename}`} className="border-b border-border last:border-0">
                    <td className="px-3 py-2 font-medium">{r.user}</td>
                    <td className="px-3 py-2 font-mono text-[11px] break-all">{r.filename}</td>
                    <td className="px-3 py-2">{r.type || '—'}</td>
                    <td className="px-3 py-2">{r.backup_method || '—'}</td>
                    <td className="px-3 py-2 whitespace-nowrap text-[12px]">{r.date || '—'}</td>
                    <td className="px-3 py-2 whitespace-nowrap tabular">{r.size_human || (r.size ? fmtBytes(r.size) : '—')}</td>
                    <td className="px-3 py-2">
                      {canRestore ? (
                        <div className="flex items-center gap-1.5">
                          <Button size="sm" variant="outline" onClick={() => onRestore(r.user, r.filename)} disabled={!server.last_seen_at}>
                            Restore
                          </Button>
                          {onDownload && (
                            <Button
                              size="sm"
                              variant="outline"
                              onClick={() => onDownload(r.user, r.filename)}
                              disabled={!server.last_seen_at || !!downloading}
                            >
                              {downloading === r.filename ? 'Queuing…' : 'Download'}
                            </Button>
                          )}
                        </div>
                      ) : (
                        <span className="text-xs text-muted-foreground">admin only</span>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </CardContent>
    </Card>
  );
}

const RESTARTABLE = new Set(['httpd', 'apache2', 'nginx', 'lsws', 'mysqld', 'mariadb', 'postgresql', 'dovecot', 'exim', 'postfix', 'crond', 'cron', 'named', 'pure-ftpd', 'proftpd']);

function fmtUptime(sec?: number): string {
  if (sec === undefined) return '—';
  if (sec < 60) return `${sec}s`;
  if (sec < 3600) return `${Math.floor(sec / 60)}m ${sec % 60}s`;
  if (sec < 86400) return `${Math.floor(sec / 3600)}h ${Math.floor((sec % 3600) / 60)}m`;
  return `${Math.floor(sec / 86400)}d ${Math.floor((sec % 86400) / 3600)}h`;
}

function ServicesTab({ server, canAdmin, canWrite }: { server: Server; canAdmin: boolean; canWrite: boolean }) {
  const qc = useQueryClient();
  const q = useQuery({ queryKey: ['services', server.id], queryFn: () => api.serverServices(server.id), refetchInterval: 10000 });
  const inc = useQuery({ queryKey: ['incidents', 'open', server.id], queryFn: () => api.incidents({ state: 'open', server_id: server.id }), refetchInterval: 10000 });
  const [restartSvc, setRestartSvc] = React.useState<string | null>(null);
  const [actionErr, setActionErr] = React.useState('');
  const [logsFor, setLogsFor] = React.useState<string | null>(null);
  const [logsCmdId, setLogsCmdId] = React.useState<string | null>(null);
  const logsCmd = useQuery({
    queryKey: ['service-logs', server.id, logsCmdId],
    queryFn: async () => {
      const res = await api.commands(server.id);
      return res.commands.find((c) => c.id === logsCmdId) ?? null;
    },
    enabled: !!logsCmdId,
    refetchInterval: (q) => {
      const st = q.state.data?.status;
      return st && !['pending', 'dispatched', 'awaiting_confirm'].includes(st) ? false : 1000;
    },
  });
  const logsMut = useMutation({
    mutationFn: async (svc: string) => {
      const res = await api.createCommand(server.id, { type: 'service_logs', service: svc });
      return res.command;
    },
    onSuccess: (cmd, svc) => {
      setActionErr('');
      setLogsFor(svc);
      setLogsCmdId(cmd.id);
    },
    onError: (e) => setActionErr(e instanceof ApiError ? e.message : 'Could not read service logs'),
  });
  const closeLogs = () => { setLogsFor(null); setLogsCmdId(null); };
  const watchMut = useMutation({
    mutationFn: (v: { services: string[]; autoRestart: string[] }) => api.setServiceWatch(server.id, v.services, v.autoRestart),
    onSuccess: () => {
      setActionErr('');
      void qc.invalidateQueries({ queryKey: ['services', server.id] });
    },
    onError: (e) => setActionErr(e instanceof ApiError ? e.message : 'Could not update the watch list'),
  });
  const restartMut = useMutation({
    mutationFn: async (svc: string) => {
      const res = await api.createCommand(server.id, { type: 'restart_service', service: svc });
      if (res.command.status === 'awaiting_confirm') await api.confirmCommand(res.command.id);
      return svc;
    },
    onSuccess: (svc) => {
      setActionErr('');
      setRestartSvc(null);
      toast.success(`Restart queued for ${svc} — follow it on the Commands tab and Audit log.`);
      void qc.invalidateQueries({ queryKey: ['commands'] });
      void qc.invalidateQueries({ queryKey: ['server', server.id] });
      void qc.invalidateQueries({ queryKey: ['services', server.id] });
    },
    onError: (e) => setActionErr(e instanceof ApiError ? e.message : 'Restart failed'),
  });
  const data = q.data;
  const watchedSet = new Set((data?.watched ?? []).map((w) => w.service));
  const watchedBy = new Map((data?.watched ?? []).map((w) => [w.service, w]));
  const toggleWatch = (svc: string) => {
    const cur = (data?.watched ?? []).map((w) => w.service);
    const next = cur.includes(svc) ? cur.filter((x) => x !== svc) : [...cur, svc];
    const auto = (data?.watched ?? []).filter((w) => w.auto_restart && next.includes(w.service)).map((w) => w.service);
    watchMut.mutate({ services: next, autoRestart: auto });
  };
  const toggleAuto = (svc: string) => {
    const cur = (data?.watched ?? []).map((w) => w.service);
    const auto = new Set((data?.watched ?? []).filter((w) => w.auto_restart).map((w) => w.service));
    if (auto.has(svc)) auto.delete(svc); else auto.add(svc);
    watchMut.mutate({ services: cur, autoRestart: [...auto] });
  };
  if (q.isLoading) return <LoadingBlock />;
  if (q.isError) return <ErrorState message={q.error instanceof Error ? q.error.message : 'Failed to load services'} onRetry={() => void q.refetch()} />;
  if (!data || data.detected.length === 0) {
    return (
      <Card>
        <CardContent className="p-4">
          <EmptyState
            title={server.last_seen_at ? 'No installed services detected' : 'Waiting for the agent'}
            description={server.last_seen_at ? 'systemctl returned no known service units on this server.' : 'Services appear after the next sample from the agent (within ~30 s).'}
          />
        </CardContent>
      </Card>
    );
  }
  const openIncs = inc.data?.incidents ?? [];
  return (
    <div className="space-y-4">
      {actionErr && <Notice tone="err">{actionErr}</Notice>}
      {openIncs.length > 0 && (
        <Card>
          <CardHeader>
            <CardTitle>Open incidents</CardTitle>
            <CardDescription>Opened after 2 failed checks and resolved after 2 good checks.</CardDescription>
          </CardHeader>
          <CardContent className="space-y-2">
            {openIncs.map((i) => (
              <div key={i.id} className="flex flex-wrap items-center gap-2 rounded-[8px] border border-border px-3 py-2 text-sm">
                <Badge tone={i.severity === 'error' ? 'bad' : 'warn'}>{i.severity}</Badge>
                <span className="font-mono text-[12px]">{i.kind}{i.service ? `:${i.service}` : ''}</span>
                <span className="text-muted-foreground">{i.reason}</span>
                <span className="ml-auto text-xs text-muted-foreground">{fmtAgo(i.started_at)}</span>
              </div>
            ))}
          </CardContent>
        </Card>
      )}
      <Card>
        <CardHeader>
          <div>
            <CardTitle>Services</CardTitle>
            <CardDescription>
              Installed services detected by the agent (systemctl show). Watched services open incidents when stopped (2 failed checks, 1 min). Restart is admin-only, allowlisted and audited; auto-restart is off.
            </CardDescription>
          </div>
        </CardHeader>
        <CardContent className="p-0">
          <div className="overflow-x-auto">
            <table className="w-full text-sm">
              <thead>
                <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                  <th className="px-4 py-2 font-medium">Service</th>
                  <th className="px-3 py-2 font-medium">State</th>
                  <th className="px-3 py-2 font-medium">Uptime</th>
                  <th className="px-3 py-2 font-medium">Restarts</th>
                  <th className="px-3 py-2 font-medium">Last status</th>
                  <th className="px-3 py-2 font-medium">Watch</th>
                  <th className="px-3 py-2 font-medium" title="Off by default. When enabled, a stopped service is restarted automatically: at most 3 tries in 10 minutes, then it stops and alerts.">Auto-restart</th>
                  <th className="px-3 py-2 font-medium">Actions</th>
                </tr>
              </thead>
              <tbody>
                {data.detected.map((d) => {
                  const w = watchedBy.get(d.name);
                  const watched = watchedSet.has(d.name);
                  return (
                    <tr key={d.name} className="border-b border-border last:border-0">
                      <td className="px-4 py-2">
                        <span className="font-medium">{d.name}</span>
                        {d.group && <span className="ml-1 text-[11px] text-muted-foreground">{d.group}</span>}
                      </td>
                      <td className="px-3 py-2">
                        <Badge tone={d.active ? 'ok' : 'bad'}>{d.status}{d.sub_state ? ` · ${d.sub_state}` : ''}</Badge>
                      </td>
                      <td className="px-3 py-2 tabular">{fmtUptime(w?.active_for_sec)}</td>
                      <td className="px-3 py-2 tabular">{d.restarts ?? 0}</td>
                      <td className="px-3 py-2 text-[12px] text-muted-foreground">{w?.last_status || '—'}</td>
                      <td className="px-3 py-2">
                        <input
                          type="checkbox"
                          aria-label={`Watch ${d.name}`}
                          checked={watched}
                          disabled={!canAdmin || watchMut.isPending}
                          onChange={() => toggleWatch(d.name)}
                        />
                      </td>
                      <td className="px-3 py-2">
                        <input
                          type="checkbox"
                          aria-label={`Auto-restart ${d.name}`}
                          title="Off by default"
                          checked={!!w?.auto_restart}
                          disabled={!canAdmin || !watched || watchMut.isPending}
                          onChange={() => toggleAuto(d.name)}
                        />
                      </td>
                      <td className="px-3 py-2">
                        <div className="flex items-center gap-1.5">
                          {canWrite && RESTARTABLE.has(d.name) && (
                            <Button size="sm" variant="ghost" disabled={!server.last_seen_at || logsMut.isPending} onClick={() => logsMut.mutate(d.name)}>
                              Logs
                            </Button>
                          )}
                          {canAdmin && RESTARTABLE.has(d.name) ? (
                            <Button size="sm" variant="outline" disabled={!server.last_seen_at || restartMut.isPending} onClick={() => setRestartSvc(d.name)}>
                              <RotateCcw className="h-3.5 w-3.5" aria-hidden /> Restart
                            </Button>
                          ) : (
                            <span className="text-xs text-muted-foreground">{RESTARTABLE.has(d.name) ? 'admin only' : 'read-only'}</span>
                          )}
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </CardContent>
      </Card>
      {logsFor && (
        <Card>
          <CardHeader>
            <div>
              <CardTitle>Logs — {logsFor} (last 50 lines)</CardTitle>
              <CardDescription>Read with journalctl -u {logsFor} -n 50 through the signed read-only command channel.</CardDescription>
            </div>
            <Button size="sm" variant="ghost" onClick={closeLogs}>Close</Button>
          </CardHeader>
          <CardContent>
            {logsCmd.isLoading || (logsCmd.data && ['pending', 'dispatched'].includes(logsCmd.data.status)) ? (
              <LoadingBlock label="Reading service logs…" />
            ) : logsCmd.isError ? (
              <ErrorState message={logsCmd.error instanceof Error ? logsCmd.error.message : 'Could not load logs'} onRetry={() => void logsCmd.refetch()} />
            ) : logsCmd.data ? (
              <div className="space-y-2">
                {logsCmd.data.error && <Notice tone="err">{logsCmd.data.error}</Notice>}
                <Pre text={logsCmd.data.output || '(no log output)'} />
              </div>
            ) : (
              <EmptyState title="Log output not available yet" description="The agent has not reported the command result." />
            )}
          </CardContent>
        </Card>
      )}
      {restartSvc && (
        <ConfirmActionDialog
          open={!!restartSvc}
          onOpenChange={(v) => { if (!v) setRestartSvc(null); }}
          title={`Restart ${restartSvc}`}
          description={`This runs systemctl restart ${restartSvc} on ${server.name} as root through the signed command channel. The action is audited.`}
          confirmLabel="Restart service"
          requireText={restartSvc}
          onConfirm={() => { restartMut.mutate(restartSvc); }}
        />
      )}
    </div>
  );
}

function UsersTab({ server, canWrite, onViewBackups }: { server: Server; canWrite: boolean; onViewBackups: () => void }) {
  const qc = useQueryClient();
  const [query, setQuery] = React.useState('');
  const [selected, setSelected] = React.useState<string[]>([]);
  const q = query.trim().toLowerCase();
  const accounts = server.accounts.filter((a) => !q || a.username.toLowerCase().includes(q));
  const lastBackup = React.useMemo(() => {
    const m = new Map<string, string>();
    for (const rp of server.restore_points) {
      const d = rp.date ?? '';
      if (d && d > (m.get(rp.user) ?? '')) m.set(rp.user, d);
    }
    return m;
  }, [server.restore_points]);

  const backupMut = useMutation({
    mutationFn: async (users: string[]) => {
      for (const u of users) await api.createCommand(server.id, { type: 'backup_now', user: u });
      return users.length;
    },
    onSuccess: (n) => {
      toast.success(`Queued backup_now for ${n} user${n === 1 ? '' : 's'}`);
      setSelected([]);
      void qc.invalidateQueries({ queryKey: ['server', server.id] });
      void qc.invalidateQueries({ queryKey: ['commands'] });
    },
    onError: (e) => toast.error(e instanceof ApiError ? e.message : 'Could not queue backup_now'),
  });

  if (server.accounts.length === 0) {
    return (
      <Card>
        <CardContent className="p-4">
          <EmptyState
            title={server.last_seen_at ? 'No hosting accounts reported' : 'Waiting for the agent'}
            description={
              server.last_seen_at
                ? 'Backuply returned no system accounts on this server.'
                : 'Accounts appear after the first sync from the agent.'
            }
          />
        </CardContent>
      </Card>
    );
  }

  const online = !!server.last_seen_at;
  const disabled = !online || !canWrite || backupMut.isPending;
  const toggle = (u: string) => setSelected((s) => (s.includes(u) ? s.filter((x) => x !== u) : [...s, u]));
  const allChecked = accounts.length > 0 && accounts.every((a) => selected.includes(a.username));

  return (
    <Card>
      <CardHeader>
        <CardTitle>Users</CardTitle>
        <CardDescription>
          Accounts on this server from Backuply (<code>backuply --list_accounts --json</code>). Start a backup for one or many
          users; Backuply runs them as tasks you can follow on the Tasks tab.
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        <div className="flex flex-wrap items-center gap-2">
          <Input
            placeholder="Search users…"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            aria-label="Search users"
            className="max-w-xs"
          />
          {canWrite && (
            <Button size="sm" onClick={() => backupMut.mutate(selected)} disabled={disabled || selected.length === 0}>
              {backupMut.isPending ? 'Queuing…' : `Backup selected (${selected.length})`}
            </Button>
          )}
          {!online && <span className="text-xs text-muted-foreground">Server offline — actions are disabled until it reports again.</span>}
          {online && !canWrite && <span className="text-xs text-muted-foreground">Viewer role: read-only.</span>}
        </div>
        <div className="overflow-x-auto">
          <table className="w-full text-sm">
            <thead>
              <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                <th className="w-8 px-3 py-2">
                  <input
                    type="checkbox"
                    aria-label="Select all users"
                    checked={allChecked}
                    disabled={!canWrite}
                    onChange={() => setSelected(allChecked ? [] : accounts.map((a) => a.username))}
                  />
                </th>
                <th className="px-3 py-2 font-medium">User</th>
                <th className="px-3 py-2 font-medium">Status</th>
                <th className="px-3 py-2 font-medium">Backups</th>
                <th className="px-3 py-2 font-medium">Last backup</th>
                <th className="px-3 py-2 font-medium">Actions</th>
              </tr>
            </thead>
            <tbody>
              {accounts.length === 0 ? (
                <tr>
                  <td colSpan={6} className="px-3 py-6 text-center text-sm text-muted-foreground">
                    No users match &ldquo;{query}&rdquo;.
                  </td>
                </tr>
              ) : (
                accounts.map((a) => (
                  <tr key={a.username} className="border-b border-border last:border-0">
                    <td className="px-3 py-2">
                      <input
                        type="checkbox"
                        aria-label={`Select ${a.username}`}
                        checked={selected.includes(a.username)}
                        disabled={!canWrite}
                        onChange={() => toggle(a.username)}
                      />
                    </td>
                    <td className="px-3 py-2 font-medium">{a.username}</td>
                    <td className="px-3 py-2">
                      <Badge tone={/active/i.test(a.status ?? '') ? 'ok' : 'muted'}>{a.status || 'unknown'}</Badge>
                    </td>
                    <td className="px-3 py-2 tabular">{a.backups_count}</td>
                    <td className="px-3 py-2 whitespace-nowrap text-[12px]">{lastBackup.get(a.username) || '—'}</td>
                    <td className="px-3 py-2">
                      <div className="flex flex-wrap gap-2">
                        <Button size="sm" variant="outline" onClick={() => backupMut.mutate([a.username])} disabled={disabled}>
                          Backup now
                        </Button>
                        <Button size="sm" variant="ghost" onClick={onViewBackups}>
                          View backups
                        </Button>
                      </div>
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </CardContent>
    </Card>
  );
}

function LogsPanel({ logs, serverName, lastSeen }: { logs: BackuplyLogFile[]; serverName: string; lastSeen: string | null }) {
  const [query, setQuery] = React.useState('');
  const q = query.trim().toLowerCase();
  if (!lastSeen) {
    return (
      <Card>
        <CardContent className="p-4">
          <EmptyState title="Waiting for the agent" description="Logs appear after the first sync." />
        </CardContent>
      </Card>
    );
  }
  if (logs.length === 0) {
    return (
      <Card>
        <CardContent className="p-4">
          <EmptyState title="No log files reported" description="Backuply has no readable *.log files in its log directory yet." />
        </CardContent>
      </Card>
    );
  }
  return (
    <Card>
      <CardHeader>
        <CardTitle>Backuply logs</CardTitle>
        <CardDescription>
          Tails of the files in Backuply&apos;s log directory (error, backup, restore, download, sync, task DB). Bounded to the
          last 200 lines / 16 KiB per file and refreshed with the server status.
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        <Input placeholder="Search log text…" value={query} onChange={(e) => setQuery(e.target.value)} aria-label="Search logs" />
        {logs.map((f) => {
          const lines = f.tail.split('\n');
          const shown = q ? lines.filter((l) => l.toLowerCase().includes(q)) : lines;
          const download = () => {
            const url = URL.createObjectURL(new Blob([f.tail], { type: 'text/plain' }));
            const a = document.createElement('a');
            a.href = url;
            a.download = `${serverName}-${f.name}`;
            a.click();
            URL.revokeObjectURL(url);
          };
          return (
            <details key={f.name} open className="rounded-[8px] border border-border">
              <summary className="flex cursor-pointer flex-wrap items-center gap-2 px-3 py-2 text-sm">
                <span className="font-mono font-medium">{f.name}</span>
                <span className="text-xs text-muted-foreground">
                  {fmtBytes(f.size)}
                  {f.modified ? ` · ${fmtDate(f.modified)}` : ''}
                  {f.truncated ? ' · tail (truncated)' : ''}
                  {q ? ` · ${shown.length} of ${lines.length} lines match` : ` · ${lines.length} lines`}
                </span>
                <Button
                  size="sm"
                  variant="ghost"
                  type="button"
                  className="ml-auto"
                  onClick={(e) => {
                    e.preventDefault();
                    download();
                  }}
                >
                  Download
                </Button>
              </summary>
              <pre className="max-h-80 overflow-auto border-t border-border bg-background p-3 font-mono text-[11px] whitespace-pre-wrap break-words">
                {shown.length ? shown.join('\n') : '(no matching lines)'}
              </pre>
            </details>
          );
        })}
      </CardContent>
    </Card>
  );
}

function Pre({ text }: { text: string }) {
  return (
    <pre className="max-h-72 overflow-auto rounded-[8px] border border-border bg-background p-3 font-mono text-[11px] whitespace-pre-wrap break-words">
      {text || '(no output)'}
    </pre>
  );
}

function EditServerDialog({
  open,
  onOpenChange,
  server,
  groups,
}: {
  open: boolean;
  onOpenChange: (v: boolean) => void;
  server: Server;
  groups: { id: string; name: string }[];
}) {
  const qc = useQueryClient();
  const [name, setName] = React.useState(server.name);
  const [groupId, setGroupId] = React.useState(server.group_id ?? '');
  const [error, setError] = React.useState('');
  React.useEffect(() => {
    if (open) {
      setName(server.name);
      setGroupId(server.group_id ?? '');
      setError('');
    }
  }, [open, server]);
  const save = useMutation({
    mutationFn: () => api.updateServer(server.id, { name: name.trim(), group_id: groupId }),
    onSuccess: () => {
      toast.success('Server updated');
      void qc.invalidateQueries({ queryKey: ['server', server.id] });
      void qc.invalidateQueries({ queryKey: ['servers'] });
      onOpenChange(false);
    },
    onError: (e) => setError(e instanceof ApiError ? e.message : 'Failed to update server'),
  });
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title="Edit server">
        <div className="space-y-3">
          {error && <Notice tone="err">{error}</Notice>}
          <div>
            <Label htmlFor="edit-name">Name</Label>
            <Input id="edit-name" value={name} onChange={(e) => setName(e.target.value)} />
          </div>
          <div>
            <Label htmlFor="edit-group">Group</Label>
            <Select id="edit-group" value={groupId} onChange={(e) => setGroupId(e.target.value)}>
              <option value="">— none —</option>
              {groups.filter((g) => g.id).map((g) => (
                <option key={g.id} value={g.id}>{g.name}</option>
              ))}
            </Select>
          </div>
          <div className="flex justify-end gap-2">
            <Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
            <Button onClick={() => save.mutate()} disabled={save.isPending || !name.trim()}>Save</Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}

function CommandOutputDialog({
  command,
  onClose,
}: {
  command: Command | null;
  onClose: () => void;
}) {
  if (!command) return null;
  return (
    <Dialog open={!!command} onOpenChange={(v) => !v && onClose()}>
      <DialogContent title={`${command.type} · ${command.status.replace(/_/g, ' ')}`} description={`${command.server_name} · requested by ${command.requested_by} · ${fmtDate(command.created_at)}`}>
        <div className="space-y-3">
          <div>
            <p className="mb-1 text-xs font-medium text-muted-foreground">Arguments</p>
            <Pre text={command.args_raw} />
          </div>
          {command.error && (
            <Notice tone="err">
              <span className="font-mono break-words">{command.error}</span>
            </Notice>
          )}
          <div>
            <p className="mb-1 text-xs font-medium text-muted-foreground">
              Output {command.exit_code !== null ? `(exit ${command.exit_code})` : ''}
            </p>
            <Pre text={command.output} />
          </div>
          <div className="grid grid-cols-2 gap-2 text-[11px] text-muted-foreground sm:grid-cols-4">
            <span>Created: {fmtDate(command.created_at)}</span>
            <span>Issued: {fmtDate(command.issued_at)}</span>
            <span>Dispatched: {fmtDate(command.dispatched_at)}</span>
            <span>Finished: {fmtDate(command.finished_at)}</span>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}

function CommandRow({
  c,
  isAdmin,
  onView,
  onConfirm,
  onCancel,
}: {
  c: Command;
  isAdmin: boolean;
  onView: () => void;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  return (
    <tr className="border-b border-border last:border-0">
      <td className="px-3 py-2 tabular whitespace-nowrap text-xs">{fmtDate(c.created_at)}</td>
      <td className="px-3 py-2 font-medium">{c.type}</td>
      <td className="px-3 py-2 max-w-[220px] truncate font-mono text-[11px] text-muted-foreground" title={c.args_raw}>{c.args_raw}</td>
      <td className="px-3 py-2"><StatusPill status={c.status} /></td>
      <td className="px-3 py-2 tabular">{c.exit_code ?? '—'}</td>
      <td className="px-3 py-2 text-right whitespace-nowrap">
        {isAdmin && c.status === 'awaiting_confirm' && (
          <Button size="sm" onClick={onConfirm} className="mr-1">Confirm</Button>
        )}
        {isAdmin && (c.status === 'awaiting_confirm' || c.status === 'pending') && (
          <Button size="sm" variant="outline" onClick={onCancel} className="mr-1">Cancel</Button>
        )}
        <Button size="sm" variant="ghost" onClick={onView}>View</Button>
      </td>
    </tr>
  );
}

export function ServerDetail({ id }: { id: string }) {
  const { me } = useAuth();
  const router = useRouter();
  const qc = useQueryClient();
  const [tab, setTabState] = React.useState<Tab>('overview');
  // Keep the active tab in ?tab=... so a browser refresh (or shared link)
  // stays on the same tab instead of jumping back to Overview.
  React.useEffect(() => {
    const readTab = (): Tab | null => {
      const t = new URLSearchParams(window.location.search).get('tab');
      return t && (TABS as readonly string[]).includes(t) ? (t as Tab) : null;
    };
    const t = readTab();
    if (t) setTabState(t);
    const onPop = () => {
      const tt = readTab();
      if (tt) setTabState(tt);
    };
    window.addEventListener('popstate', onPop);
    return () => window.removeEventListener('popstate', onPop);
  }, []);
  const setTab = (t: Tab) => {
    setTabState(t);
    const u = new URL(window.location.href);
    if (t === 'overview') u.searchParams.delete('tab');
    else u.searchParams.set('tab', t);
    window.history.replaceState(null, '', u.pathname + u.search + u.hash);
  };
  const [cmdDialog, setCmdDialog] = React.useState(false);
  const [cmdDefaultType, setCmdDefaultType] = React.useState<string | undefined>(undefined);
  const [cmdDefaultUser, setCmdDefaultUser] = React.useState<string | undefined>(undefined);
  const [cmdDefaultFilename, setCmdDefaultFilename] = React.useState<string | undefined>(undefined);
  const [cmdDefaultJobName, setCmdDefaultJobName] = React.useState<string | undefined>(undefined);
  const [cmdDefaultDestId, setCmdDefaultDestId] = React.useState<string | undefined>(undefined);
  const [jobDialog, setJobDialog] = React.useState<{ open: boolean; mode: JobDialogMode; job?: ActualJob }>({ open: false, mode: 'create' });
  const [bundleDialog, setBundleDialog] = React.useState(false);
  const [editDialog, setEditDialog] = React.useState(false);
  const [deleteDialog, setDeleteDialog] = React.useState(false);
  const [selectedCommand, setSelectedCommand] = React.useState<Command | null>(null);
  const [confirmCommand, setConfirmCommand] = React.useState<{ cmd: Command; action: 'confirm' | 'cancel' } | null>(null);
  const [actionError, setActionError] = React.useState('');
  const [installInfo, setInstallInfo] = React.useState<InstallCommand | null>(null);
  const [agentDialog, setAgentDialog] = React.useState(false);

  const detail = useQuery({
    queryKey: ['server', id],
    queryFn: () => api.server(id),
    enabled: !!id,
    // Live status: poll every 3 s while the page is open so status, tab
    // counts, tasks, runs and commands update without a browser refresh.
    refetchInterval: 3000,
  });
  const groups = useQuery({ queryKey: ['groups'], queryFn: () => api.groups() });

  const role = me?.user.role ?? 'viewer';
  const isAdmin = hasRole(role, 'admin');
  const canOperate = hasRole(role, 'operator');

  const invalidate = () => {
    void qc.invalidateQueries({ queryKey: ['server', id] });
    void qc.invalidateQueries({ queryKey: ['overview'] });
    void qc.invalidateQueries({ queryKey: ['drift'] });
  };

  const confirmMut = useMutation({
    mutationFn: async ({ cmd, action }: { cmd: Command; action: 'confirm' | 'cancel' }) => {
      if (action === 'confirm') await api.confirmCommand(cmd.id);
      else await api.cancelCommand(cmd.id);
    },
    onSuccess: (_d, v) => {
      toast.success(v.action === 'confirm' ? 'Command confirmed and queued' : 'Command cancelled');
      invalidate();
      void qc.invalidateQueries({ queryKey: ['commands'] });
    },
    onError: (e) => toast.error(e instanceof ApiError ? e.message : 'Action failed'),
  });

  const refreshMut = useMutation({
    mutationFn: () => api.refreshDrift(),
    onSuccess: () => {
      toast.success('Drift recomputed');
      invalidate();
    },
    onError: (e) => toast.error(e instanceof ApiError ? e.message : 'Refresh failed'),
  });

  const installMut = useMutation({
    mutationFn: () => api.issueInstallToken(id),
    onSuccess: (res) => {
      setInstallInfo(res.install);
      toast.success('Install command generated');
    },
    onError: (e) => toast.error(e instanceof ApiError ? e.message : 'Could not generate install command'),
  });

  const [downloading, setDownloading] = React.useState<string | null>(null);
  const [addDestOpen, setAddDestOpen] = React.useState(false);
  const startDownload = async (user: string, filename: string) => {
    if (downloading) return;
    setDownloading(filename);
    try {
      const res = await api.createCommand(s.id, { type: 'download_backup', user, filename, server_id: '-1' });
      queuePendingDownload({ id: res.command.id, serverId: s.id, serverName: s.name, filename });
      toast.success('Download queued in the background', {
        description: `You can leave this page — we'll notify you when ${filename} is ready.`,
      });
      void qc.invalidateQueries({ queryKey: ['commands'] });
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : 'Could not start the download');
    } finally {
      setDownloading(null);
    }
  };

  const openCommand = (type: string, defaults?: { user?: string; filename?: string; jobName?: string; destinationId?: string }) => {
    setCmdDefaultType(type);
    setCmdDefaultUser(defaults?.user);
    setCmdDefaultFilename(defaults?.filename);
    setCmdDefaultJobName(defaults?.jobName);
    setCmdDefaultDestId(defaults?.destinationId);
    setCmdDialog(true);
  };

  if (detail.isLoading) {
    return (
      <>
        <PageHeader title="Server" />
        <LoadingBlock />
      </>
    );
  }
  if (detail.isError) {
    const ae = detail.error instanceof ApiError ? detail.error : null;
    return (
      <>
        <PageHeader title="Server" />
        {ae?.status === 404 ? (
          <Notice tone="err">Server not found. <Link href="/servers" className="underline">Back to servers</Link></Notice>
        ) : (
          <ErrorState message={detail.error instanceof Error ? detail.error.message : 'Failed to load server'} onRetry={() => void detail.refetch()} />
        )}
      </>
    );
  }
  const d = detail.data!;
  const s = d.server;
  // Backuply's Backup Servers page lists only remote servers; the built-in Local
  // storage (id -1) is implicit and only selectable in jobs, so keep it out of
  // this card to match WHM 1:1. JobDialog still receives the full list.
  const remoteDestinations = s.destinations.filter((dest) => dest.id !== '-1');
  const clientGroups = (groups.data?.groups ?? []).filter((g) => g.client_id === s.client_id);

  return (
    <>
      <div className="mb-3">
        <Link href="/servers" className="inline-flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground">
          <ArrowLeft className="h-3.5 w-3.5" aria-hidden /> Servers
        </Link>
      </div>
      <PageHeader
        title={s.name}
        description={`${s.client_name}${s.group_name ? ` / ${s.group_name}` : ''} · ${s.hostname || 'no hostname'} · last seen ${fmtAgo(s.last_seen_at)}`}
        actions={
          <>
            {s.status === 'disabled' ? (
              <StatusPill status="disabled" />
            ) : !s.last_seen_at ? (
              <StatusPill status="pending" label="Waiting for agent" />
            ) : s.heartbeat_healthy ? (
              <StatusPill status="healthy" />
            ) : (
              <StatusPill status="offline" />
            )}
            {canOperate && (
              <>
                <Button size="sm" onClick={() => openCommand('backup_now')}>
                  <Play className="h-3.5 w-3.5" aria-hidden /> Backup now
                </Button>
                <Button size="sm" variant="outline" onClick={() => openCommand('restore_check')}>
                  <RotateCcw className="h-3.5 w-3.5" aria-hidden /> Restore check
                </Button>
                <Button size="sm" variant="outline" onClick={() => openCommand('collect_state')}>
                  <RefreshCw className="h-3.5 w-3.5" aria-hidden /> Collect state
                </Button>
              </>
            )}
            {isAdmin && (
              <>
                <Button size="sm" variant="outline" onClick={() => openCommand('restore')}>
                  <RotateCcw className="h-3.5 w-3.5" aria-hidden /> Restore backup
                </Button>
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    setAgentDialog(true);
                    if (!installInfo) installMut.mutate();
                  }}
                >
                  <Terminal className="h-3.5 w-3.5" aria-hidden /> Agent setup / uninstall
                </Button>
                <Button size="sm" variant="outline" onClick={() => setBundleDialog(true)}>
                  <KeyRound className="h-3.5 w-3.5" aria-hidden /> Issue bundle
                </Button>
                <Button size="sm" variant="ghost" onClick={() => setEditDialog(true)}>Edit</Button>
                <Button
                  size="sm"
                  variant="outline"
                  onClick={async () => {
                    const nextDisabled = s.status !== 'disabled';
                    try {
                      await api.updateServer(s.id, { disabled: nextDisabled });
                      toast.success(nextDisabled ? 'Server disabled' : 'Server enabled');
                      invalidate();
                    } catch (e) {
                      toast.error(e instanceof Error ? e.message : 'Failed to update server');
                    }
                  }}
                >
                  {s.status === 'disabled' ? 'Enable' : 'Disable'}
                </Button>
                <Button size="sm" variant="destructive" onClick={() => setDeleteDialog(true)}>
                  <Trash2 className="h-3.5 w-3.5" aria-hidden /> Delete
                </Button>
              </>
            )}
          </>
        }
      />

      {actionError && <Notice tone="err" className="mb-3">{actionError}</Notice>}

      <div className="mb-4 flex gap-1 border-b border-border" role="tablist" aria-label="Server sections">
        {TABS.map((t) => (
          <button
            key={t}
            role="tab"
            type="button"
            aria-selected={tab === t}
            onClick={() => setTab(t)}
            className={`-mb-px border-b-2 px-3 py-2 text-sm capitalize transition-colors ${
              tab === t ? 'border-primary font-medium text-foreground' : 'border-transparent text-muted-foreground hover:text-foreground'
            }`}
          >
            {t === 'monitoring'
                ? 'Monitoring'
            : t === 'services'
                ? 'Services'
            : t === 'users'
                ? `Users (${s.accounts.length})`
            : t === 'backups'
                  ? `Backups (${s.restore_points.length})`
                : t === 'jobs'
                  ? 'Jobs'
              : t === 'inventory'
                ? `Inventory (${remoteDestinations.length})`
                : t === 'tasks'
                  ? `Tasks (${s.tasks_total || s.tasks.length})`
                : t === 'logs'
                  ? 'Logs'
                  : t === 'runs'
                    ? 'Runs'
                    : t === 'settings'
                    ? 'Settings'
                    : t === 'commands'
                      ? `Commands (${d.commands.length})`
                      : 'Overview'}
          </button>
        ))}
      </div>

      {tab === 'overview' && (
        <>
          {!s.last_seen_at && (
            <Card className="mb-4">
              <CardHeader>
                <CardTitle>Install the agent</CardTitle>
                <CardDescription>
                  Run one command on the server as root. The installer checks the OS, panel and Backuply, installs the
                  agent as a systemd service and enrolls it; this page switches to Online by itself.
                </CardDescription>
              </CardHeader>
              <CardContent className="space-y-3">
                {s.status === 'disabled' && (
                  <Notice tone="warn">This server is disabled. Enable it before installing the agent.</Notice>
                )}
                {s.install_status === 'failed' && (
                  <Notice tone="err">
                    Installer failed{s.install_message ? `: ${s.install_message}` : ''}. Fix the cause and generate a new
                    command.
                  </Notice>
                )}
                {s.install_status && s.install_status !== 'failed' && (
                  <Notice tone="info">Installer status: {s.install_status}{s.install_message ? ` — ${s.install_message}` : ''}</Notice>
                )}
                {installInfo ? (
                  <>
                    <CopyCommand command={installInfo.command} label="Install command (run as root on the server)" />
                    <p className="text-xs text-muted-foreground">
                      One-time token, expires {new Date(installInfo.expires_at).toLocaleString()}. Generating a new command
                      invalidates this one.
                    </p>
                    <div className="space-y-2 border-t border-border pt-3">
                      <p className="text-xs font-medium uppercase tracking-wide text-muted-foreground">Uninstall the agent</p>
                      <CopyCommand command={installInfo.local_uninstall_command} label="On the server, no network needed" />
                      <CopyCommand command={installInfo.uninstall_command} label="Or via the hub" />
                    </div>
                  </>
                ) : (
                  <div className="flex flex-wrap items-center gap-3">
                    {isAdmin ? (
                      <Button size="sm" onClick={() => installMut.mutate()} disabled={installMut.isPending || s.status === 'disabled'}>
                        {s.install_status === 'waiting' ? 'Generate new install command' : 'Generate install command'}
                      </Button>
                    ) : (
                      <p className="text-sm text-muted-foreground">An admin can generate the install command.</p>
                    )}
                  </div>
                )}
              </CardContent>
            </Card>
          )}
          <div className="mb-4 grid grid-cols-2 gap-3 lg:grid-cols-4">
            <Card className="p-4">
              <p className="text-xs text-muted-foreground">Backuply</p>
              <p className="tabular text-lg font-semibold">{s.backuply_version || '—'}</p>
              <p className="text-[11px] text-muted-foreground">adapter {s.adapter_version} · {s.adapter_mode}</p>
            </Card>
            <Card className="p-4">
              <p className="text-xs text-muted-foreground">Panel</p>
              <p className="text-lg font-semibold capitalize">{s.panel || '—'}</p>
              <p className="text-[11px] text-muted-foreground">{s.panel_version || '—'} · {s.os || '—'}</p>
            </Card>
            <Card className="p-4">
              <p className="text-xs text-muted-foreground">License</p>
              <p className="text-lg font-semibold">{s.license_type || '—'}</p>
              <p className="text-[11px] text-muted-foreground">{s.license_status || '—'} · till {s.license_valid_till || '—'}</p>
            </Card>
            <Card className="p-4">
              <p className="text-xs text-muted-foreground">Backup path</p>
              <p className="truncate font-mono text-sm">{s.backup_data_path || '—'}</p>
              <p className="truncate text-[11px] text-muted-foreground">caps: {s.capabilities.join(', ') || '—'}</p>
            </Card>
          </div>

          <div className="mb-4 grid gap-4 lg:grid-cols-2">
            <Card>
              <CardHeader>
                <CardTitle>Disk usage</CardTitle>
                <HardDrive className="h-4 w-4 text-muted-foreground" aria-hidden />
              </CardHeader>
              <CardContent>
                {s.disk.length === 0 ? (
                  <EmptyState title="No disk telemetry yet" />
                ) : (
                  <table className="w-full text-sm">
                    <thead>
                      <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                        <th className="py-2 pr-2 font-medium">Path</th>
                        <th className="py-2 pr-2 font-medium">Total</th>
                        <th className="py-2 pr-2 font-medium">Used</th>
                        <th className="py-2 pr-2 font-medium">Free</th>
                        <th className="py-2 font-medium">Free %</th>
                      </tr>
                    </thead>
                    <tbody>
                      {s.disk.map((disk) => (
                        <tr key={disk.path} className="border-b border-border last:border-0">
                          <td className="py-2 pr-2 font-mono text-xs">{disk.path}</td>
                          <td className="py-2 pr-2 tabular">{fmtBytes(disk.total_bytes)}</td>
                          <td className="py-2 pr-2 tabular">{fmtBytes(disk.used_bytes)}</td>
                          <td className="py-2 pr-2 tabular">{fmtBytes(disk.free_bytes)}</td>
                          <td className="py-2 tabular">{fmtPct(disk.free_bytes, disk.total_bytes)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                )}
              </CardContent>
            </Card>
            <Card>
              <CardHeader>
                <CardTitle>Restic integrity</CardTitle>
              </CardHeader>
              <CardContent className="space-y-3">
                {s.restic ? (
                  <div className="space-y-2">
                    <div className="flex items-center gap-2">
                      {s.restic.ok ? <CircleCheck className="h-4 w-4 text-primary" aria-hidden /> : <CircleX className="h-4 w-4 text-danger" aria-hidden />}
                      <Badge tone={s.restic.ok ? 'ok' : 'bad'}>{s.restic.ok ? 'ok' : 'failed'}</Badge>
                      <span className="tabular text-xs text-muted-foreground">{s.restic.snapshots} snapshots · last check {fmtAgo(s.restic.last_check_at)}</span>
                    </div>
                    {s.restic.message && <Pre text={s.restic.message} />}
                  </div>
                ) : (
                  <p className="text-xs text-muted-foreground">Restic integrity checks are not configured on this agent.</p>
                )}
                <div>
                  <p className="mb-1 text-xs font-medium text-muted-foreground">Task database</p>
                  <Pre text={s.task_db_raw || '(no data)'} />
                </div>
              </CardContent>
            </Card>
          </div>

          <div className="mb-4 grid gap-4 lg:grid-cols-2">
            <Card>
              <CardHeader>
                <CardTitle>Desired jobs &amp; drift</CardTitle>
                <Badge tone={d.drift.length ? 'warn' : 'ok'}>{d.drift.length} drift</Badge>
              </CardHeader>
              <CardContent className="space-y-3">
                {d.desired.length === 0 ? (
                  <EmptyState title="No template assigned" description="Assign a template on the Jobs page." />
                ) : (
                  <table className="w-full text-sm">
                    <thead>
                      <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                        <th className="py-2 pr-2 font-medium">Template</th>
                        <th className="py-2 pr-2 font-medium">Job name</th>
                        <th className="py-2 font-medium">Schedule</th>
                      </tr>
                    </thead>
                    <tbody>
                      {d.desired.map((x) => (
                        <tr key={x.AssignmentID} className="border-b border-border last:border-0">
                          <td className="py-2 pr-2 font-medium">{x.TemplateName}</td>
                          <td className="py-2 pr-2 font-mono text-xs">{String(x.Spec.job_name ?? x.TemplateName)}</td>
                          <td className="py-2 font-mono text-xs text-muted-foreground">{String(x.Spec.cron ?? x.Spec.schedule ?? '—')}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                )}
                {d.drift.length > 0 && (
                  <div className="space-y-1.5">
                    {d.drift.map((x) => (
                      <div key={`${x.job_name}-${x.kind}`} className="flex items-start gap-2 rounded-[8px] border border-border p-2 text-xs">
                        <Badge tone={x.kind === 'missing' || x.kind === 'disabled' ? 'bad' : 'warn'}>{x.kind}</Badge>
                        <div className="min-w-0">
                          <p className="font-medium">{x.job_name}</p>
                          <p className="break-words font-mono text-[11px] text-muted-foreground">{JSON.stringify(x.detail)}</p>
                        </div>
                      </div>
                    ))}
                  </div>
                )}
                {isAdmin && (
                  <div className="flex gap-2 pt-1">
                    <Button size="sm" variant="outline" onClick={() => setCmdDialog(true)}>
                      <Terminal className="h-3.5 w-3.5" aria-hidden /> Queue command
                    </Button>
                    <Button size="sm" variant="ghost" onClick={() => refreshMut.mutate()} disabled={refreshMut.isPending}>
                      <RefreshCw className="h-3.5 w-3.5" aria-hidden /> Recompute drift
                    </Button>
                  </div>
                )}
              </CardContent>
            </Card>
            <Card>
              <CardHeader>
                <CardTitle>Errors &amp; warnings</CardTitle>
                <span className="tabular text-xs text-muted-foreground">{s.errors.length} error line(s)</span>
              </CardHeader>
              <CardContent className="space-y-3">
                {s.errors.length === 0 ? (
                  <EmptyState title="No error log lines captured" />
                ) : (
                  <ul className="max-h-56 space-y-1 overflow-auto text-xs">
                    {s.errors.map((e, i) => (
                      <li key={i} className="rounded-[8px] border border-border p-2">
                        <span className="font-mono text-[11px] text-muted-foreground">{e.source}</span>
                        <p className="break-words font-mono text-[11px]">{e.line}</p>
                      </li>
                    ))}
                  </ul>
                )}
                {s.warnings.length > 0 && (
                  <div>
                    <p className="mb-1 text-xs font-medium text-muted-foreground">Agent warnings</p>
                    <ul className="list-inside list-disc space-y-0.5 text-xs text-warning">
                      {s.warnings.map((w, i) => (
                        <li key={i} className="break-words">{w}</li>
                      ))}
                    </ul>
                  </div>
                )}
              </CardContent>
            </Card>
          </div>
        </>
      )}

      {tab === 'monitoring' && <MonitoringTab server={s} runs={detail.data?.runs ?? []} />}

      {tab === 'services' && <ServicesTab server={s} canAdmin={isAdmin} canWrite={(me?.user.role ?? '') !== 'viewer'} />}

      {tab === 'users' && <UsersTab server={s} canWrite={canOperate} onViewBackups={() => setTab('inventory')} />}

      {tab === 'backups' && (
        <BackupsTab
          server={s}
          canRestore={isAdmin}
          onRestore={(u, f) => openCommand('restore', { user: u, filename: f })}
          onDownload={isAdmin ? startDownload : undefined}
          downloading={downloading}
        />
      )}

      {tab === 'jobs' && (
        <Card>
          <CardHeader>
            <div>
              <CardTitle>Observed jobs</CardTitle>
              <CardDescription>Jobs reported by the agent (Backuply CLI API or read-only SQLite)</CardDescription>
            </div>
            {isAdmin && (
              <div className="flex flex-wrap gap-2">
                <Button size="sm" onClick={() => setJobDialog({ open: true, mode: 'create' })}>
                  <Plus className="h-3.5 w-3.5" aria-hidden /> New job
                </Button>
                <Button size="sm" variant="outline" onClick={() => openCommand('enable_job')}>Enable</Button>
                <Button size="sm" variant="outline" onClick={() => openCommand('disable_job')}>Disable</Button>
                <Button size="sm" variant="destructive" onClick={() => openCommand('delete_job')}>
                  <Trash2 className="h-3.5 w-3.5" aria-hidden /> Delete job
                </Button>
              </div>
            )}
          </CardHeader>
          <CardContent className="p-0">
            {s.jobs.length === 0 ? (
              <EmptyState title="No jobs reported" description="The agent reads jobs from `backuply --api act=backup` or read-only SQLite when configured." />
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-sm">
                  <thead>
                    <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                      <th className="px-4 py-2 font-medium">Name</th>
                      <th className="px-3 py-2 font-medium">Enabled</th>
                      <th className="px-3 py-2 font-medium">Source</th>
                      <th className="px-3 py-2 font-medium">Schedule</th>
                      <th className="px-3 py-2 font-medium">Method</th>
                      <th className="px-3 py-2 font-medium">Type</th>
                      <th className="px-3 py-2 font-medium">Retries</th>
                      <th className="px-3 py-2 font-medium">Excludes</th>
                      <th className="px-3 py-2 font-medium">Actions</th>
                    </tr>
                  </thead>
                  <tbody>
                    {s.jobs.map((j) => {
                      const spec = (j.spec ?? {}) as Record<string, unknown>;
                      return (
                        <tr key={j.key ?? j.name} className="border-b border-border last:border-0">
                          <td className="px-4 py-2 font-medium">{j.name}</td>
                          <td className="px-3 py-2">
                            <Badge tone={j.enabled ? 'ok' : 'bad'}>{j.enabled ? 'enabled' : 'disabled'}</Badge>
                          </td>
                          <td className="px-3 py-2 text-muted-foreground">{j.source ?? '—'}</td>
                          <td className="px-3 py-2 font-mono text-xs">{String(spec.cron ?? '—')}</td>
                          <td className="px-3 py-2">{String(spec.backup_method ?? '—')}</td>
                          <td className="px-3 py-2">{String(spec.type ?? spec.backup_type ?? '—')}</td>
                          <td className="px-3 py-2 tabular">{String(spec.retry_limit ?? spec.max_retries ?? '0')}</td>
                          <td className="px-3 py-2 max-w-[220px] truncate font-mono text-[11px]" title={String(spec.exclude_files ?? '')}>
                            {String(spec.exclude_files ?? spec.exclude_paths ?? '—')}
                          </td>
                          <td className="px-3 py-2">
                            <div className="flex flex-wrap gap-1.5">
                              {canOperate && (
                                <Button
                                  size="sm"
                                  variant="outline"
                                  disabled={!s.last_seen_at}
                                  onClick={() => openCommand('run_job', { jobName: j.name })}
                                >
                                  <Play className="h-3.5 w-3.5" aria-hidden /> Run now
                                </Button>
                              )}
                              {isAdmin && (
                                <>
                                  <Button size="sm" variant="ghost" onClick={() => setJobDialog({ open: true, mode: 'edit', job: j })}>
                                    Edit
                                  </Button>
                                  <Button size="sm" variant="ghost" onClick={() => setJobDialog({ open: true, mode: 'clone', job: j })}>
                                    Clone
                                  </Button>
                                </>
                              )}
                              {!canOperate && !isAdmin && <span className="text-xs text-muted-foreground">read-only</span>}
                            </div>
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            )}
          </CardContent>
        </Card>
      )}

      {tab === 'inventory' && (
        <div className="space-y-4">
          <Card>
            <CardHeader>
              <CardTitle>Accounts</CardTitle>
              <CardDescription>Accounts reported by Backuply (backuply --list_accounts --json)</CardDescription>
            </CardHeader>
            <CardContent className="p-0">
              {s.accounts.length === 0 ? (
                <EmptyState title="No accounts reported" description="The agent lists accounts with `backuply --list_accounts --json`." />
              ) : (
                <div className="overflow-x-auto">
                  <table className="w-full text-sm">
                    <thead>
                      <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                        <th className="px-4 py-2 font-medium">Username</th>
                        <th className="px-3 py-2 font-medium">Status</th>
                        <th className="px-3 py-2 text-right font-medium">Backups</th>
                      </tr>
                    </thead>
                    <tbody>
                      {s.accounts.map((a) => (
                        <tr key={a.username} className="border-b border-border last:border-0">
                          <td className="px-4 py-2 font-medium">{a.username}</td>
                          <td className="px-3 py-2">{a.status || '—'}</td>
                          <td className="px-3 py-2 text-right tabular">{a.backups_count}</td>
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
              <CardTitle>Destinations</CardTitle>
              <CardDescription>Remote Backuply backup servers — same list as Backuply&apos;s Backup Servers page (built-in Local storage is not a server; credentials are never collected)</CardDescription>
              {isAdmin && (
                <Button size="sm" variant="outline" className="ml-auto" onClick={() => setAddDestOpen(true)}>
                  Add backup server
                </Button>
              )}
            </CardHeader>
            <CardContent className="p-0">
              {remoteDestinations.length === 0 ? (
                <EmptyState title="No remote backup servers" description="No remote destinations are configured in Backuply yet. Use Add backup server to connect one." />
              ) : (
                <div className="overflow-x-auto">
                  <table className="w-full text-sm">
                    <thead>
                      <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                        <th className="px-4 py-2 font-medium">Name</th>
                        <th className="px-3 py-2 font-medium">Type</th>
                        <th className="px-3 py-2 font-medium">Location</th>
                        <th className="px-3 py-2 font-medium">ID</th>
                        <th className="px-3 py-2 font-medium">Actions</th>
                      </tr>
                    </thead>
                    <tbody>
                      {remoteDestinations.map((dst) => (
                        <tr key={`${dst.id}-${dst.location ?? dst.name}`} className="border-b border-border last:border-0">
                          <td className="px-4 py-2 font-medium">{dst.name}</td>
                          <td className="px-3 py-2"><Badge tone="muted">{dst.type || 'unknown'}</Badge></td>
                          <td className="px-3 py-2 font-mono text-xs">{dst.location || '—'}</td>
                          <td className="px-3 py-2 font-mono text-xs text-muted-foreground">{dst.id}</td>
                          <td className="px-3 py-2">
                            {dst.id !== '-1' && isAdmin ? (
                              <div className="flex items-center gap-1.5">
                                <Button size="sm" variant="outline" onClick={() => openCommand('test_destination', { destinationId: dst.id })}>
                                  Test
                                </Button>
                                <Button size="sm" variant="outline" onClick={() => openCommand('delete_destination', { destinationId: dst.id })}>
                                  Delete
                                </Button>
                              </div>
                            ) : (
                              <span className="text-xs text-muted-foreground">—</span>
                            )}
                          </td>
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
              <CardTitle>Restore points</CardTitle>
              <CardDescription>Backup archives Backuply reports for each account (backuply --list_accounts --user=U --json)</CardDescription>
            </CardHeader>
            <CardContent className="p-0">
              {s.restore_points.length === 0 ? (
                <EmptyState title="No restore points reported" description="Restore points come from the Backuply account backup list." />
              ) : (
                <div className="max-h-[480px] overflow-auto">
                  <table className="w-full text-sm">
                    <thead>
                      <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                        <th className="px-4 py-2 font-medium">Account</th>
                        <th className="px-3 py-2 font-medium">Filename</th>
                        <th className="px-3 py-2 font-medium">Type</th>
                        <th className="px-3 py-2 font-medium">Method</th>
                        <th className="px-3 py-2 font-medium">Date</th>
                        <th className="px-3 py-2 text-right font-medium">Size</th>
                        <th className="px-3 py-2 font-medium">Tech</th>
                      </tr>
                    </thead>
                    <tbody>
                      {s.restore_points.map((rp) => (
                        <tr key={`${rp.user}-${rp.filename}`} className="border-b border-border last:border-0">
                          <td className="px-4 py-2 font-medium">{rp.user}</td>
                          <td className="px-3 py-2 max-w-[320px] truncate font-mono text-[11px]" title={rp.filename}>{rp.filename}</td>
                          <td className="px-3 py-2">{rp.type || '—'}</td>
                          <td className="px-3 py-2">{rp.backup_method || '—'}</td>
                          <td className="px-3 py-2 tabular">{rp.date || '—'}</td>
                          <td className="px-3 py-2 text-right tabular">{rp.size_human || (rp.size ? fmtBytes(rp.size) : '—')}</td>
                          <td className="px-3 py-2">{rp.tech || '—'}</td>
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
              <CardTitle>Agent report (everything the agent sends)</CardTitle>
              <CardDescription>
                Raw Backuply status, inventory, warnings and errors exactly as reported by the agent (1:1 with the agent payload).
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-4">
              <div className="grid gap-2 text-xs sm:grid-cols-2">
                <div><span className="text-muted-foreground">Agent:</span> <span className="font-mono">{s.agent_version || '—'}</span></div>
                <div><span className="text-muted-foreground">Adapter:</span> <span className="font-mono">{s.adapter_version || '—'} ({s.adapter_mode || '—'})</span></div>
                <div><span className="text-muted-foreground">Backuply:</span> <span className="font-mono">{s.backuply_version || '—'}</span></div>
                <div><span className="text-muted-foreground">Panel:</span> <span className="font-mono">{s.panel || '—'} {s.panel_version || ''}</span></div>
                <div><span className="text-muted-foreground">Install:</span> <span className="font-mono">{s.install_status || '—'}</span></div>
                <div><span className="text-muted-foreground">Last seen:</span> <span className="font-mono">{s.last_seen_at ? fmtDate(s.last_seen_at) : '—'}</span></div>
              </div>
              <div>
                <p className="mb-1 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">Capabilities</p>
                <div className="flex flex-wrap gap-1.5">
                  {s.capabilities.length === 0 ? <span className="text-xs text-muted-foreground">—</span> : s.capabilities.map((c) => <Badge key={c} tone="muted">{c}</Badge>)}
                </div>
              </div>
              {s.warnings.length > 0 && (
                <div>
                  <p className="mb-1 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">Warnings ({s.warnings.length})</p>
                  <ul className="list-disc space-y-1 pl-5 text-xs">
                    {s.warnings.map((w, i) => <li key={i} className="break-words">{w}</li>)}
                  </ul>
                </div>
              )}
              {s.errors.length > 0 && (
                <div>
                  <p className="mb-1 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">Errors ({s.errors.length})</p>
                  <ul className="list-disc space-y-1 pl-5 text-xs">
                    {s.errors.map((e, i) => (
                      <li key={i} className="break-words">
                        {e.at ? `${fmtDate(e.at)} — ` : ''}{e.source ? `[${e.source}] ` : ''}{e.line}
                      </li>
                    ))}
                  </ul>
                </div>
              )}
              <div>
                <p className="mb-1 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">Backup status (raw, act=backup)</p>
                <Pre text={s.backup_status_raw || '(no data)'} />
              </div>
              <div>
                <p className="mb-1 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">Inventory (agent)</p>
                <Pre text={Object.keys(s.inventory ?? {}).length ? JSON.stringify(s.inventory, null, 2) : '(no data)'} />
              </div>
              <div>
                <p className="mb-1 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">Task database (raw)</p>
                <Pre text={s.task_db_raw || '(no data)'} />
              </div>
            </CardContent>
          </Card>
        </div>
      )}

      {tab === 'runs' && (
        <Card>
          <CardHeader>
            <CardTitle>Runs on this server</CardTitle>
          </CardHeader>
          <CardContent className="p-0">
            {d.runs.length === 0 ? (
              <EmptyState title="No runs recorded yet" />
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-sm">
                  <thead>
                    <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                      <th className="px-4 py-2 font-medium">Started</th>
                      <th className="px-3 py-2 font-medium">Kind</th>
                      <th className="px-3 py-2 font-medium">User</th>
                      <th className="px-3 py-2 font-medium">Job</th>
                      <th className="px-3 py-2 font-medium">Status</th>
                      <th className="px-3 py-2 font-medium">Size</th>
                      <th className="px-3 py-2 font-medium">Message</th>
                    </tr>
                  </thead>
                  <tbody>
                    {d.runs.map((r) => (
                      <tr key={r.id} className="border-b border-border last:border-0">
                        <td className="px-4 py-2 tabular whitespace-nowrap text-xs">{fmtDate(r.started_at)}</td>
                        <td className="px-3 py-2">{r.kind}</td>
                        <td className="px-3 py-2">{r.user_name || '—'}</td>
                        <td className="px-3 py-2">{r.job_name || '—'}</td>
                        <td className="px-3 py-2"><StatusPill status={r.status} /></td>
                        <td className="px-3 py-2 tabular">{r.size || '—'}</td>
                        <td className="px-3 py-2 max-w-[320px] truncate font-mono text-[11px] text-muted-foreground" title={r.message}>{r.message}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </CardContent>
        </Card>
      )}

      {tab === 'tasks' && (
        <Card>
          <CardHeader>
            <CardTitle>Backuply tasks</CardTitle>
            <CardDescription>
              All Backuply tasks from <code>backuply --api act=tasks</code>, including cron and panel tasks (newest{' '}
              {s.tasks.length} of {s.tasks_total || s.tasks.length}). Refreshes with the server status.
            </CardDescription>
          </CardHeader>
          <CardContent>
            {!s.last_seen_at ? (
              <EmptyState title="Waiting for the agent" description="Tasks appear after the first sync." />
            ) : s.tasks.length === 0 ? (
              <EmptyState title="No tasks reported" description="Backuply has not run any tasks yet, or the agent could not read them." />
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-sm">
                  <thead>
                    <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                      <th className="px-3 py-2 font-medium">#</th>
                      <th className="px-3 py-2 font-medium">Action</th>
                      <th className="px-3 py-2 font-medium">User</th>
                      <th className="px-3 py-2 font-medium">Status</th>
                      <th className="px-3 py-2 font-medium">Progress</th>
                      <th className="px-3 py-2 font-medium">Started</th>
                      <th className="px-3 py-2 font-medium">Ended</th>
                      <th className="px-3 py-2 font-medium">Log</th>
                    </tr>
                  </thead>
                  <tbody>
                    {s.tasks.map((t) => {
                      const failed = /fail|error/i.test(t.status_txt ?? '');
                      const running = /run|process/i.test(t.status_txt ?? '');
                      return (
                        <tr key={t.actid} className="border-b border-border align-top last:border-0">
                          <td className="px-3 py-2 tabular">{t.actid}</td>
                          <td className="px-3 py-2">
                            <span className="font-medium">{t.action_txt || t.action || '—'}</span>
                            {t.action && t.action_txt && (
                              <p className="font-mono text-[11px] text-muted-foreground">{t.action}</p>
                            )}
                          </td>
                          <td className="px-3 py-2">{t.display_user || t.user || '—'}</td>
                          <td className="px-3 py-2">
                            <Badge tone={failed ? 'bad' : running ? 'info' : 'ok'}>{t.status_txt || t.status || 'unknown'}</Badge>
                          </td>
                          <td className="px-3 py-2 tabular">{t.progress ? `${t.progress}%` : '—'}</td>
                          <td className="px-3 py-2 whitespace-nowrap text-[12px]">{t.started ? taskWhen(t.started) : '—'}</td>
                          <td className="px-3 py-2 whitespace-nowrap text-[12px]">{t.ended ? taskWhen(t.ended) : '—'}</td>
                          <td className="px-3 py-2">
                            {t.logs ? (
                              <details className="max-w-[320px]">
                                <summary className="cursor-pointer text-xs text-muted-foreground">view</summary>
                                <pre className="mt-1 max-h-56 overflow-auto rounded-[6px] border border-border bg-background p-2 font-mono text-[11px] whitespace-pre-wrap break-words">
                                  {t.logs}
                                </pre>
                              </details>
                            ) : (
                              <span className="text-muted-foreground">—</span>
                            )}
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            )}
          </CardContent>
        </Card>
      )}

      {tab === 'logs' && <LogsPanel logs={s.logs} serverName={s.name} lastSeen={s.last_seen_at} />}

      {tab === 'settings' && (
        <Card>
          <CardHeader>
            <CardTitle>Backuply settings</CardTitle>
            <CardDescription>
              Current values read from the server with <code>backuply --api act=settings</code> and <code>act=email</code> on
              every sync. Secrets are never collected: the mail password and Pushbullet token stay on the server.
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-3">
            <Notice tone="warn">
              Changing settings from the dashboard is not enabled yet: Backuply Server 1.3.8 rejects the documented CLI settings
              update (<code>act=settings editsettings=1</code>) with &quot;Please enter valid retention period !&quot; and a
              restricted-path error for <code>backup_data_path</code>. This tab is read-only until the write path is verified.
            </Notice>
            {s.last_seen_at === null ? (
              <Notice tone="info">Waiting for the first sync from the agent.</Notice>
            ) : SETTING_ROWS.filter(([key]) => key in (s.settings ?? {})).length === 0 ? (
              <p className="text-sm text-muted-foreground">
                No settings reported yet. The agent reports them on its next sync (about 10 seconds).
              </p>
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-sm">
                  <thead>
                    <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                      <th className="px-3 py-2 font-medium">Setting</th>
                      <th className="px-3 py-2 font-medium">Value</th>
                    </tr>
                  </thead>
                  <tbody>
                    {SETTING_ROWS.filter(([key]) => key in (s.settings ?? {})).map(([key, label, kind]) => {
                      const v = s.settings[key];
                      const text =
                        v === null || v === undefined || v === ''
                          ? '—'
                          : kind === 'flag'
                            ? Number(v)
                              ? 'On'
                              : 'Off'
                            : String(v);
                      return (
                        <tr key={key} className="border-b border-border last:border-0">
                          <td className="px-3 py-2">
                            <span className="font-medium">{label}</span>
                            <span className="ml-2 font-mono text-[11px] text-muted-foreground">{key}</span>
                          </td>
                          <td className="px-3 py-2 break-words">{text}</td>
                        </tr>
                      );
                    })}
                    {Object.entries(s.settings ?? {})
                      .filter(([key]) => !SETTING_ROWS.some(([k]) => k === key))
                      .map(([key, v]) => (
                        <tr key={key} className="border-b border-border last:border-0">
                          <td className="px-3 py-2">
                            <span className="font-medium">Reported by agent</span>
                            <span className="ml-2 font-mono text-[11px] text-muted-foreground">{key}</span>
                          </td>
                          <td className="px-3 py-2 break-words">
                            {v === null || v === undefined || v === '' ? '—' : typeof v === 'object' ? JSON.stringify(v) : String(v)}
                          </td>
                        </tr>
                      ))}
                  </tbody>
                </table>
              </div>
            )}
          </CardContent>
        </Card>
      )}

      {tab === 'commands' && (
        <Card>
          <CardHeader>
            <div>
              <CardTitle>Commands</CardTitle>
              <CardDescription>Destructive commands (update, apply_template, delete_job) stay awaiting confirm until you press Confirm.</CardDescription>
            </div>
            {isAdmin && (
              <Button size="sm" onClick={() => { setCmdDefaultType('collect_state'); setCmdDialog(true); }}>
                <Terminal className="h-3.5 w-3.5" aria-hidden /> Queue command
              </Button>
            )}
          </CardHeader>
          <CardContent className="p-0">
            {d.commands.length === 0 ? (
              <EmptyState title="No commands queued yet" />
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-sm">
                  <thead>
                    <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                      <th className="px-3 py-2 font-medium">Created</th>
                      <th className="px-3 py-2 font-medium">Type</th>
                      <th className="px-3 py-2 font-medium">Args</th>
                      <th className="px-3 py-2 font-medium">Status</th>
                      <th className="px-3 py-2 font-medium">Exit</th>
                      <th className="px-3 py-2 font-medium" />
                    </tr>
                  </thead>
                  <tbody>
                    {d.commands.map((c) => (
                      <CommandRow
                        key={c.id}
                        c={c}
                        isAdmin={isAdmin}
                        onView={() => setSelectedCommand(c)}
                        onConfirm={() => setConfirmCommand({ cmd: c, action: 'confirm' })}
                        onCancel={() => setConfirmCommand({ cmd: c, action: 'cancel' })}
                      />
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </CardContent>
        </Card>
      )}

      <div className="mt-4 rounded-[10px] border border-border bg-surface p-4 text-xs text-muted-foreground">
        <div className="mb-2 flex items-center gap-2 font-medium text-foreground"><Settings className="h-4 w-4" aria-hidden /> More actions</div>
        <div className="flex flex-wrap gap-2">
          {isAdmin && (
            <>
              <Button size="sm" variant="outline" onClick={() => openCommand('refresh_license')}><ShieldAlert className="h-3.5 w-3.5" aria-hidden /> Refresh license</Button>
              <Button size="sm" variant="outline" onClick={() => openCommand('settings_update')}><Settings className="h-3.5 w-3.5" aria-hidden /> Update settings</Button>
              <Button size="sm" variant="destructive" onClick={() => openCommand('update')}><AlertTriangle className="h-3.5 w-3.5" aria-hidden /> Update Backuply</Button>
            </>
          )}
          {!isAdmin && <span>Only admins can run maintenance commands.</span>}
        </div>
      </div>

      <Dialog open={agentDialog} onOpenChange={setAgentDialog}>
        <DialogContent
          title="Agent setup / uninstall"
          description={
            s.last_seen_at
              ? 'Repair or upgrade the agent, or remove it from the server.'
              : 'Run one command on the server as root, then this page turns Online by itself.'
          }
        >
          <div className="space-y-3">
            {!isAdmin ? (
              <Notice tone="info">Only admins can generate commands or uninstall the agent.</Notice>
            ) : (
              <>
                {installInfo ? (
                  <>
                    <CopyCommand
                      command={installInfo.command}
                      label={s.last_seen_at ? 'Repair / upgrade command (run as root on the server)' : 'Install command (run as root on the server)'}
                    />
                    <p className="text-xs text-muted-foreground">
                      One-time token, expires {new Date(installInfo.expires_at).toLocaleString()}. Running it on a server that
                      is already enrolled keeps the enrollment and only upgrades/repairs the agent (no duplicate server).
                    </p>
                  </>
                ) : (
                  <p className="text-sm text-muted-foreground">
                    {installMut.isPending ? 'Generating install command…' : 'No install command generated yet.'}
                  </p>
                )}
                <div className="flex flex-wrap gap-2">
                  <Button size="sm" onClick={() => installMut.mutate()} disabled={installMut.isPending || s.status === 'disabled'}>
                    {installInfo ? 'New install command' : 'Generate install command'}
                  </Button>
                </div>
                <div className="space-y-2 border-t border-border pt-3">
                  <p className="text-xs font-medium uppercase tracking-wide text-muted-foreground">Uninstall the agent</p>
                  <CopyCommand
                    command={installInfo?.local_uninstall_command ?? 'sudo gbackup-agent-uninstall'}
                    label="On the server (no network needed; installed by the installer)"
                  />
                  <CopyCommand
                    command={
                      installInfo?.uninstall_command ??
                      `curl -fsSL ${typeof window !== 'undefined' ? window.location.origin : ''}/install.sh | sudo bash -s -- --uninstall`
                    }
                    label="Or via the hub"
                  />
                  <p className="text-xs text-muted-foreground">
                    Uninstalling removes the agent, its systemd service and /etc/gbackup; backup archives are not touched. Delete
                    the server in the dashboard afterwards if you no longer need it.
                  </p>
                </div>
              </>
            )}
          </div>
        </DialogContent>
      </Dialog>

      <CommandDialog open={cmdDialog} onOpenChange={setCmdDialog} serverId={s.id} serverName={s.name} defaultType={cmdDefaultType} defaultUser={cmdDefaultUser} defaultFilename={cmdDefaultFilename} defaultJobName={cmdDefaultJobName} defaultDestinationId={cmdDefaultDestId} />
      <JobDialog
        open={jobDialog.open}
        onOpenChange={(v) => setJobDialog((d) => ({ ...d, open: v }))}
        server={s}
        job={jobDialog.job}
        mode={jobDialog.mode}
      />
      <BundleDialog open={bundleDialog} onOpenChange={setBundleDialog} server={s} />
      <AddDestinationDialog open={addDestOpen} onOpenChange={setAddDestOpen} serverId={s.id} serverName={s.name} />
      <EditServerDialog open={editDialog} onOpenChange={setEditDialog} server={s} groups={clientGroups} />
      <CommandOutputDialog command={selectedCommand} onClose={() => setSelectedCommand(null)} />
      <ConfirmActionDialog
        open={!!confirmCommand}
        onOpenChange={(v) => !v && setConfirmCommand(null)}
        title={confirmCommand?.action === 'confirm' ? 'Confirm command' : 'Cancel command'}
        description={
          confirmCommand ? (
            <>
              {confirmCommand.action === 'confirm' ? 'Confirm' : 'Cancel'}{' '}
              <strong className="text-foreground">{confirmCommand.cmd.type}</strong> on <strong className="text-foreground">{s.name}</strong>
              {confirmCommand.action === 'confirm' && confirmCommand.cmd.destructive && (
                <p className="mt-1 text-danger">This is a destructive command and will be signed and dispatched on the agent&apos;s next sync.</p>
              )}
              <pre className="mt-2 rounded bg-background p-2 font-mono text-[11px]">{confirmCommand.cmd.args_raw}</pre>
            </>
          ) : (
            ''
          )
        }
        confirmLabel={confirmCommand?.action === 'confirm' ? 'Confirm' : 'Cancel command'}
        danger={confirmCommand?.action !== 'confirm'}
        onConfirm={() => {
          if (confirmCommand) confirmMut.mutate(confirmCommand);
        }}
      />
      <ConfirmActionDialog
        open={deleteDialog}
        onOpenChange={setDeleteDialog}
        title={`Delete server ${s.name}`}
        description="This removes the server registration, its runs, commands, drift and agent credential from the hub. The agent on the host must be removed separately."
        confirmLabel="Delete server"
        requireText={s.name}
        onConfirm={async () => {
          try {
            await api.deleteServer(s.id);
            toast.success('Server deleted');
            void qc.invalidateQueries({ queryKey: ['servers'] });
            router.push('/servers');
          } catch (e) {
            setActionError(e instanceof Error ? e.message : 'Delete failed');
            throw e;
          }
        }}
      />
    </>
  );
}
