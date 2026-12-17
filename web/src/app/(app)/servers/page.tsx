'use client';

import * as React from 'react';
import Link from 'next/link';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useForm, useWatch } from 'react-hook-form';
import { zodResolver } from '@hookform/resolvers/zod';
import { z } from 'zod';
import { Plus, Server as ServerIcon } from 'lucide-react';
import { toast } from 'sonner';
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

const formSchema = z.object({
  client_id: z.string().min(1, 'Client is required'),
  group_id: z.string(),
  name: z.string().trim().min(1, 'Name is required').max(120),
  hostname: z.string().trim().max(255),
});
type FormValues = z.infer<typeof formSchema>;

function AddServerDialog({ onDone }: { onDone: () => void }) {
  const [open, setOpen] = React.useState(false);
  const [serverError, setServerError] = React.useState('');
  const clients = useQuery({ queryKey: ['clients'], queryFn: api.clients });
  const {
    register,
    handleSubmit,
    control,
    reset,
    formState: { errors },
  } = useForm<FormValues>({ resolver: zodResolver(formSchema), defaultValues: { client_id: '', group_id: '', name: '', hostname: '' } });
  const clientId = useWatch({ control, name: 'client_id' });
  const groups = useQuery({
    queryKey: ['groups', clientId],
    queryFn: () => api.groups(clientId),
    enabled: !!clientId,
  });
  const create = useMutation({
    mutationFn: (v: FormValues) =>
      api.createServer({
        client_id: v.client_id,
        group_id: v.group_id || undefined,
        name: v.name,
        hostname: v.hostname || undefined,
      }),
    onSuccess: () => {
      toast.success('Server registered');
      reset();
      setOpen(false);
      onDone();
    },
    onError: (e) => setServerError(e instanceof ApiError ? e.message : 'Failed to register server'),
  });
  return (
    <Dialog open={open} onOpenChange={(v) => { setOpen(v); setServerError(''); }}>
      <DialogTrigger asChild>
        <Button>
          <Plus className="h-4 w-4" aria-hidden /> Add server
        </Button>
      </DialogTrigger>
      <DialogContent title="Register a server" description="After registering, issue an agent bundle to onboard it.">
        {serverError && <Notice tone="err" className="mb-3">{serverError}</Notice>}
        <form
          className="space-y-3"
          onSubmit={handleSubmit((v) => create.mutate(v))}
          noValidate
        >
          <div className="grid gap-3 sm:grid-cols-2">
            <div>
              <Label htmlFor="client_id">Client</Label>
              <Select id="client_id" {...register('client_id')}>
                <option value="">— select client —</option>
                {(clients.data?.clients ?? []).map((c) => (
                  <option key={c.id} value={c.id}>{c.name}</option>
                ))}
              </Select>
              {errors.client_id && <p className="mt-1 text-xs text-danger">{errors.client_id.message}</p>}
            </div>
            <div>
              <Label htmlFor="group_id">Group (optional)</Label>
              <Select id="group_id" {...register('group_id')} disabled={!clientId}>
                <option value="">— none —</option>
                {(groups.data?.groups ?? []).map((g) => (
                  <option key={g.id} value={g.id}>{g.name}</option>
                ))}
              </Select>
            </div>
          </div>
          <div className="grid gap-3 sm:grid-cols-2">
            <div>
              <Label htmlFor="name">Server name</Label>
              <Input id="name" placeholder="web-01.example.com" {...register('name')} />
              {errors.name && <p className="mt-1 text-xs text-danger">{errors.name.message}</p>}
            </div>
            <div>
              <Label htmlFor="hostname">Hostname (optional)</Label>
              <Input id="hostname" placeholder="web-01.example.com" {...register('hostname')} />
            </div>
          </div>
          <div className="flex justify-end gap-2 pt-2">
            <Button variant="outline" onClick={() => setOpen(false)}>Cancel</Button>
            <Button type="submit" disabled={create.isPending}>Register server</Button>
          </div>
        </form>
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
  const clients = useQuery({ queryKey: ['clients'], queryFn: api.clients });
  const groups = useQuery({ queryKey: ['groups', clientId], queryFn: () => api.groups(clientId || undefined) });
  const servers = useQuery({
    queryKey: ['servers', clientId, groupId, status],
    queryFn: () => api.servers({ client_id: clientId || undefined, group_id: groupId || undefined, status: status || undefined }),
  });
  const isAdmin = hasRole(me?.user.role, 'admin');

  const list = React.useMemo(() => {
    const t = search.trim().toLowerCase();
    return (servers.data?.servers ?? []).filter(
      (s) => !t || s.name.toLowerCase().includes(t) || s.hostname.toLowerCase().includes(t) || s.client_name.toLowerCase().includes(t),
    );
  }, [servers.data, search]);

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
                        {s.status === 'disabled' ? <StatusPill status="disabled" /> : s.heartbeat_healthy ? <StatusPill status="healthy" /> : <StatusPill status="offline" />}
                      </td>
                      <td className="px-3 py-2.5 tabular">{s.agent_version || '—'}</td>
                      <td className="px-3 py-2.5 tabular">{s.backuply_version || '—'}</td>
                      <td className="px-3 py-2.5">{s.license_status ? `${s.license_type} · ${s.license_status}` : '—'}</td>
                      <td className="px-3 py-2.5 tabular whitespace-nowrap">{fmtAgo(s.last_seen_at)}</td>
                      <td className="px-3 py-2.5 tabular">
                        {s.disk.length === 0 ? '—' : s.disk.map((d) => `${fmtPct(d.free_bytes, d.total_bytes)}`).join(' · ')}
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
