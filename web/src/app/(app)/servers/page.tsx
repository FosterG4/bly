'use client';

import * as React from 'react';
import Link from 'next/link';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useForm } from 'react-hook-form';
import { zodResolver } from '@hookform/resolvers/zod';
import { z } from 'zod';
import { Plus, Server as ServerIcon } from 'lucide-react';
import { api, ApiError } from '@/lib/api';
import { fmtAgo, fmtPct, hasRole } from '@/lib/utils';
import { useAuth } from '@/components/auth-provider';
import { PageHeader } from '@/components/page-header';
import { StatusPill } from '@/components/status-pill';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Input, Label, Select } from '@/components/ui/input';
import { Dialog, DialogContent, DialogTrigger } from '@/components/ui/dialog';
import { EmptyState, ErrorState, LoadingBlock, Notice } from '@/components/ui/feedback';
import { CopyCommand } from '@/components/install-command';
import type { InstallCommand, Server } from '@/lib/types';

const formSchema = z.object({
  name: z.string().trim().min(1, 'Name is required').max(120),
  hostname: z.string().trim().max(255),
  panel: z.string(),
  tags: z.string().max(400),
  notes: z.string().max(500),
});
type FormValues = z.infer<typeof formSchema>;

function AddServerDialog({ onDone }: { onDone: () => void }) {
  const [open, setOpen] = React.useState(false);
  const [serverError, setServerError] = React.useState('');
  const [install, setInstall] = React.useState<InstallCommand | null>(null);
  const {
    register,
    handleSubmit,
    reset,
    formState: { errors },
  } = useForm<FormValues>({
    resolver: zodResolver(formSchema),
    defaultValues: { name: '', hostname: '', panel: 'auto', tags: '', notes: '' },
  });
  const create = useMutation({
    mutationFn: (v: FormValues) =>
      api.createServer({
        name: v.name,
        hostname: v.hostname || undefined,
        panel: v.panel === 'auto' ? undefined : v.panel,
        tags: v.tags.split(',').map((t) => t.trim()).filter(Boolean),
        notes: v.notes || undefined,
      }),
    onSuccess: (res) => {
      setServerError('');
      setInstall(res.install);
      reset();
      onDone();
    },
    onError: (e) => setServerError(e instanceof ApiError ? e.message : 'Failed to add server'),
  });
  const close = (v: boolean) => {
    setOpen(v);
    if (!v) {
      setServerError('');
      setInstall(null);
    }
  };
  // While the install command is visible, refresh the list so the server turns
  // Online by itself when the agent enrolls (no manual page refresh).
  React.useEffect(() => {
    if (!open || !install) return;
    const t = window.setInterval(() => onDone(), 3000);
    return () => window.clearInterval(t);
  }, [open, install, onDone]);

  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogTrigger asChild>
        <Button>
          <Plus className="h-4 w-4" aria-hidden /> Add server
        </Button>
      </DialogTrigger>
      <DialogContent
        title={install ? 'Install the agent' : 'Add server'}
        description={
          install
            ? 'Run this one command on the server as root. The status changes to Online by itself.'
            : 'Register the server, then copy one command to install the agent.'
        }
      >
        {serverError && <Notice tone="err" className="mb-3">{serverError}</Notice>}
        {install ? (
          <div className="space-y-3">
            <CopyCommand command={install.command} label="Install command (run as root on the server)" />
            <p className="text-xs text-muted-foreground">
              One-time token, expires {new Date(install.expires_at).toLocaleString()}. The installer checks the OS,
              panel and Backuply, installs the agent as a systemd service and enrolls it. Re-running with a new command
              repairs or upgrades the agent on the same server.
            </p>
            <div className="space-y-2 border-t border-border pt-3">
              <p className="text-xs font-medium uppercase tracking-wide text-muted-foreground">Uninstall the agent</p>
              <CopyCommand command={install.local_uninstall_command} label="On the server, no network needed" />
              <CopyCommand command={install.uninstall_command} label="Or via the hub" />
            </div>
            <div className="flex justify-end gap-2 pt-1">
              <Button onClick={() => close(false)}>Done</Button>
            </div>
          </div>
        ) : (
          <form className="space-y-3" onSubmit={handleSubmit((v) => create.mutate(v))} noValidate>
            <div className="grid gap-3 sm:grid-cols-2">
              <div>
                <Label htmlFor="name">Name</Label>
                <Input id="name" placeholder="web-01" {...register('name')} />
                {errors.name && <p className="mt-1 text-xs text-danger">{errors.name.message}</p>}
              </div>
              <div>
                <Label htmlFor="hostname">Hostname or IP</Label>
                <Input id="hostname" placeholder="web-01.example.com" {...register('hostname')} />
              </div>
            </div>
            <div className="grid gap-3 sm:grid-cols-2">
              <div>
                <Label htmlFor="panel">Control panel</Label>
                <Select id="panel" {...register('panel')}>
                  <option value="auto">Auto-detect</option>
                  <option value="cpanel">cPanel / WHM</option>
                  <option value="directadmin">DirectAdmin</option>
                  <option value="webuzo">Webuzo</option>
                </Select>
              </div>
              <div>
                <Label htmlFor="tags">Tags (optional, comma separated)</Label>
                <Input id="tags" placeholder="prod, eu" {...register('tags')} />
              </div>
            </div>
            <div>
              <Label htmlFor="notes">Notes (optional)</Label>
              <Input id="notes" placeholder="Anything worth remembering" {...register('notes')} />
            </div>
            <div className="flex justify-end gap-2 pt-2">
              <Button type="button" variant="outline" onClick={() => close(false)}>Cancel</Button>
              <Button type="submit" disabled={create.isPending}>{create.isPending ? 'Saving…' : 'Save'}</Button>
            </div>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}

export default function ServersPage() {
  const { me } = useAuth();
  const qc = useQueryClient();
  const [clientId, setClientId] = React.useState('');
  const [groupId, setGroupId] = React.useState('');
  const [status, setStatus] = React.useState('');
  const [search, setSearch] = React.useState('');
  const [sortKey, setSortKey] = React.useState<'' | 'cpu' | 'mem' | 'disk' | 'io'>('');
  const [sortDir, setSortDir] = React.useState<'asc' | 'desc'>('desc');
  const clients = useQuery({ queryKey: ['clients'], queryFn: api.clients });
  const groups = useQuery({ queryKey: ['groups', clientId], queryFn: () => api.groups(clientId || undefined) });
  const servers = useQuery({
    queryKey: ['servers', clientId, groupId, status],
    queryFn: () => api.servers({ client_id: clientId || undefined, group_id: groupId || undefined, status: status || undefined }),
    // Poll while any server is still waiting for its agent to enroll.
    refetchInterval: (query) => {
      const d = query.state.data as { servers: Server[] } | undefined;
      if (d?.servers?.some((s) => !s.last_seen_at && s.status !== 'disabled')) return 3000;
      return d?.servers?.some((s) => !!s.last_seen_at) ? 15000 : false;
    },
  });
  const isAdmin = hasRole(me?.user.role, 'admin');

  const list = React.useMemo(() => {
    const t = search.trim().toLowerCase();
    const filtered = (servers.data?.servers ?? []).filter(
      (s) => !t || s.name.toLowerCase().includes(t) || s.hostname.toLowerCase().includes(t) || s.client_name.toLowerCase().includes(t),
    );
    if (!sortKey) return filtered;
    const value = (s: Server): number => {
      const m = s.metrics;
      if (!m) return -1;
      switch (sortKey) {
        case 'cpu':
          return m.cpu_pct ?? -1;
        case 'mem':
          return m.mem_avail_pct === undefined ? -1 : 100 - m.mem_avail_pct;
        case 'disk':
          return m.disk_max_pct ?? -1;
        case 'io':
          return m.io_busy_pct ?? -1;
      }
    };
    return [...filtered].sort((a, b) => (sortDir === 'desc' ? value(b) - value(a) : value(a) - value(b)));
  }, [servers.data, search, sortKey, sortDir]);
  const toggleSort = (k: 'cpu' | 'mem' | 'disk' | 'io') => {
    if (sortKey === k) {
      setSortDir((d) => (d === 'desc' ? 'asc' : 'desc'));
    } else {
      setSortKey(k);
      setSortDir('desc');
    }
  };

  return (
    <>
      <PageHeader
        title="Servers"
        description="Backuply servers reporting to this hub"
        actions={isAdmin && <AddServerDialog onDone={() => void qc.invalidateQueries({ queryKey: ['servers'] })} />}
      />

      <Card className="mb-4">
        <CardContent className="flex flex-wrap items-end gap-3 p-4">
          <div className="min-w-[140px]">
            <Label htmlFor="f-client">Client</Label>
            <Select id="f-client" value={clientId} onChange={(e) => { setClientId(e.target.value); setGroupId(''); }}>
              <option value="">All clients</option>
              {(clients.data?.clients ?? []).map((c) => (
                <option key={c.id} value={c.id}>{c.name}</option>
              ))}
            </Select>
          </div>
          <div className="min-w-[140px]">
            <Label htmlFor="f-group">Group</Label>
            <Select id="f-group" value={groupId} onChange={(e) => setGroupId(e.target.value)}>
              <option value="">All groups</option>
              {(groups.data?.groups ?? []).map((g) => (
                <option key={g.id} value={g.id}>{g.name}</option>
              ))}
            </Select>
          </div>
          <div className="min-w-[130px]">
            <Label htmlFor="f-status">Status</Label>
            <Select id="f-status" value={status} onChange={(e) => setStatus(e.target.value)}>
              <option value="">Any status</option>
              <option value="healthy">Healthy</option>
              <option value="offline">Offline</option>
              <option value="disabled">Disabled</option>
            </Select>
          </div>
          <div className="min-w-[180px] flex-1">
            <Label htmlFor="f-search">Search</Label>
            <Input id="f-search" placeholder="Name, hostname or client" value={search} onChange={(e) => setSearch(e.target.value)} />
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardContent className="p-0">
          {servers.isLoading ? (
            <LoadingBlock />
          ) : servers.isError ? (
            <div className="p-4">
              <ErrorState message={servers.error instanceof Error ? servers.error.message : 'Failed to load servers'} onRetry={() => void servers.refetch()} />
            </div>
          ) : list.length === 0 ? (
            <EmptyState
              title={search || clientId || groupId || status ? 'No servers match the filters' : 'No servers registered yet'}
              description={isAdmin ? 'Use "Add server" to register your first server.' : undefined}
              action={<ServerIcon className="h-6 w-6 text-muted-foreground" aria-hidden />}
            />
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-sm">
                <thead>
                  <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                    <th className="px-4 py-2.5 font-medium">Server</th>
                    <th className="px-3 py-2.5 font-medium">Client / group</th>
                    <th className="px-3 py-2.5 font-medium">Status</th>
                    <th className="px-3 py-2.5 font-medium">Agent</th>
                    <th className="px-3 py-2.5 font-medium">Backuply</th>
                    <th className="px-3 py-2.5 font-medium">License</th>
                    <th className="px-3 py-2.5 font-medium">Last seen</th>
                    <th className="px-3 py-2.5 font-medium">Disk free</th>
                    <th className="px-3 py-2.5 font-medium">
                      <span className="mr-1">Load</span>
                      {(['cpu', 'mem', 'disk', 'io'] as const).map((k) => (
                        <button
                          key={k}
                          type="button"
                          onClick={() => toggleSort(k)}
                          className={`ml-1 rounded px-1 py-0.5 text-[10px] uppercase tracking-wide ${sortKey === k ? 'bg-primary/15 text-foreground' : 'text-muted-foreground hover:text-foreground'}`}
                          aria-label={`Sort by ${k === 'mem' ? 'memory' : k}`}
                          title={`Sort by ${k === 'cpu' ? 'CPU usage' : k === 'mem' ? 'available RAM (lowest first)' : k === 'disk' ? 'disk used %' : 'disk busy %'}`}
                        >
                          {k === 'mem' ? 'RAM' : k}{sortKey === k ? (sortDir === 'desc' ? ' ▼' : ' ▲') : ''}
                        </button>
                      ))}
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {list.map((s) => (
                    <tr key={s.id} className="border-b border-border last:border-0 hover:bg-surface-muted/50">
                      <td className="px-4 py-2.5">
                        <Link href={`/servers/${s.id}`} className="font-medium hover:underline">{s.name}</Link>
                        {s.hostname && <p className="text-[11px] text-muted-foreground">{s.hostname}</p>}
                      </td>
                      <td className="px-3 py-2.5 text-muted-foreground">
                        {s.client_name}
                        {s.group_name && <span className="text-[11px]"> · {s.group_name}</span>}
                      </td>
                      <td className="px-3 py-2.5">
                        {s.status === 'disabled' ? <StatusPill status="disabled" /> : !s.last_seen_at ? <StatusPill status="pending" label="Waiting for agent" /> : s.heartbeat_healthy ? <StatusPill status="healthy" /> : <StatusPill status="offline" />}
                      </td>
                      <td className="px-3 py-2.5 tabular">{s.agent_version || '—'}</td>
                      <td className="px-3 py-2.5 tabular">{s.backuply_version || '—'}</td>
                      <td className="px-3 py-2.5">{s.license_status ? `${s.license_type} · ${s.license_status}` : '—'}</td>
                      <td className="px-3 py-2.5 tabular whitespace-nowrap">{fmtAgo(s.last_seen_at)}</td>
                      <td className="px-3 py-2.5 tabular">
                        {s.disk.length === 0 ? '—' : s.disk.map((d) => `${fmtPct(d.free_bytes, d.total_bytes)}`).join(' · ')}
                      </td>
                      <td className="px-3 py-2.5">
                        {!s.metrics ? (
                          <span className="text-xs text-muted-foreground">—</span>
                        ) : (
                          <div className="flex flex-wrap gap-1.5 text-[11px] tabular">
                            <span title="CPU usage" className={`rounded px-1.5 py-0.5 ${(s.metrics.cpu_pct ?? 0) >= 85 ? 'bg-danger/15 text-danger' : 'bg-surface-muted'}`}>
                              CPU {s.metrics.cpu_pct !== undefined ? `${s.metrics.cpu_pct.toFixed(0)}%` : '—'}
                            </span>
                            <span title="Available RAM" className={`rounded px-1.5 py-0.5 ${(s.metrics.mem_avail_pct ?? 100) < 15 ? 'bg-danger/15 text-danger' : 'bg-surface-muted'}`}>
                              RAM {s.metrics.mem_avail_pct !== undefined ? `${s.metrics.mem_avail_pct.toFixed(0)}% free` : '—'}
                            </span>
                            <span title="Max disk used" className={`rounded px-1.5 py-0.5 ${(s.metrics.disk_max_pct ?? 0) >= 85 ? 'bg-warning/15 text-warning' : 'bg-surface-muted'}`}>
                              Disk {s.metrics.disk_max_pct !== undefined ? `${s.metrics.disk_max_pct.toFixed(0)}%` : '—'}
                            </span>
                            <span title="Max disk busy" className={`rounded px-1.5 py-0.5 ${(s.metrics.io_busy_pct ?? 0) >= 85 ? 'bg-warning/15 text-warning' : 'bg-surface-muted'}`}>
                              IO {s.metrics.io_busy_pct !== undefined ? `${s.metrics.io_busy_pct.toFixed(0)}%` : '—'}
                            </span>
                          </div>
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
    </>
  );
}
