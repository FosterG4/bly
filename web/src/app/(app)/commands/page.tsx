'use client';

import * as React from 'react';
import Link from 'next/link';
import { Check, Eye, Plus, X } from 'lucide-react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { api, ApiError } from '@/lib/api';
import type { Command, CommandInput } from '@/lib/types';
import { fmtDate, hasRole } from '@/lib/utils';
import { useAuth } from '@/components/auth-provider';
import { PageHeader } from '@/components/page-header';
import { StatusPill } from '@/components/status-pill';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Input, Label, Select } from '@/components/ui/input';
import { Dialog, DialogContent } from '@/components/ui/dialog';
import { EmptyState, ErrorState, LoadingBlock, Notice, Spinner } from '@/components/ui/feedback';

const STATUS_TABS: { value: string; label: string }[] = [
  { value: 'all', label: 'All' },
  { value: 'awaiting_confirm', label: 'Awaiting confirm' },
  { value: 'pending', label: 'Pending' },
  { value: 'dispatched', label: 'Dispatched' },
  { value: 'succeeded', label: 'Succeeded' },
  { value: 'failed', label: 'Failed' },
  { value: 'rejected', label: 'Rejected' },
  { value: 'cancelled', label: 'Cancelled' },
];

const JOB_TYPES = ['enable_job', 'disable_job', 'delete_job'];

const EMPTY_COMMANDS: Command[] = [];

function compactArgs(c: Command): string {
  if (c.args_raw) return c.args_raw;
  try {
    return JSON.stringify(c.args ?? {});
  } catch {
    return '';
  }
}

type PendingAction = { kind: 'confirm' | 'cancel'; cmd: Command };

export default function CommandsPage() {
  const { me } = useAuth();
  const qc = useQueryClient();
  const [statusTab, setStatusTab] = React.useState('all');
  const [serverId, setServerId] = React.useState('');
  const [search, setSearch] = React.useState('');
  const [viewCmd, setViewCmd] = React.useState<Command | null>(null);
  const [pendingAction, setPendingAction] = React.useState<PendingAction | null>(null);
  const [queueOpen, setQueueOpen] = React.useState(false);

  const commandsQuery = useQuery({
    queryKey: ['commands'],
    queryFn: () => api.commands(),
  });
  const serversQuery = useQuery({
    queryKey: ['servers', 'all'],
    queryFn: () => api.servers(),
  });

  const allCommands = commandsQuery.data?.commands ?? EMPTY_COMMANDS;
  const role = me?.user.role;
  const isAdmin = hasRole(role, 'admin');
  const canQueue = hasRole(role, 'operator');

  const counts = React.useMemo(() => {
    const map: Record<string, number> = { all: allCommands.length };
    for (const c of allCommands) map[c.status] = (map[c.status] ?? 0) + 1;
    return map;
  }, [allCommands]);

  const filtered = React.useMemo(() => {
    const t = search.trim().toLowerCase();
    return allCommands.filter((c) => {
      if (statusTab !== 'all' && c.status !== statusTab) return false;
      if (serverId && c.server_id !== serverId) return false;
      if (t) {
        const hay = `${c.type}\n${c.server_name}\n${compactArgs(c)}`.toLowerCase();
        if (!hay.includes(t)) return false;
      }
      return true;
    });
  }, [allCommands, statusTab, serverId, search]);

  const confirmMutation = useMutation({
    mutationFn: (id: string) => api.confirmCommand(id),
    onSuccess: () => {
      toast.success('Command confirmed and queued');
      setPendingAction(null);
      void qc.invalidateQueries({ queryKey: ['commands'] });
    },
    onError: (e) => {
      toast.error(e instanceof ApiError ? e.message : 'Could not confirm command');
    },
  });

  const cancelMutation = useMutation({
    mutationFn: (id: string) => api.cancelCommand(id),
    onSuccess: () => {
      toast.success('Command cancelled');
      setPendingAction(null);
      void qc.invalidateQueries({ queryKey: ['commands'] });
    },
    onError: (e) => {
      toast.error(e instanceof ApiError ? e.message : 'Could not cancel command');
    },
  });

  const actionPending = confirmMutation.isPending || cancelMutation.isPending;

  return (
    <>
      <PageHeader
        title="Commands"
        description="Queued agent commands, confirmation queue and execution output"
        actions={
          canQueue ? (
            <Button onClick={() => setQueueOpen(true)}>
              <Plus className="h-4 w-4" aria-hidden /> Queue command
            </Button>
          ) : undefined
        }
      />

      <Card className="mb-4">
        <CardContent className="space-y-3 p-4">
          <div className="flex flex-wrap gap-1.5" role="tablist" aria-label="Filter commands by status">
            {STATUS_TABS.map((tab) => {
              const active = statusTab === tab.value;
              return (
                <button
                  key={tab.value}
                  type="button"
                  role="tab"
                  aria-selected={active}
                  onClick={() => setStatusTab(tab.value)}
                  className={
                    active
                      ? 'inline-flex items-center gap-1.5 rounded-full border border-primary/40 bg-primary-soft px-3 py-1 text-xs font-medium text-foreground'
                      : 'inline-flex items-center gap-1.5 rounded-full border border-border bg-background px-3 py-1 text-xs text-muted-foreground hover:bg-surface-muted hover:text-foreground'
                  }
                >
                  {tab.label}
                  <span className="tabular text-[10px] opacity-80">{counts[tab.value] ?? 0}</span>
                </button>
              );
            })}
          </div>
          <div className="flex flex-wrap items-end gap-3">
            <div className="min-w-[160px]">
              <Label htmlFor="c-server">Server</Label>
              <Select id="c-server" value={serverId} onChange={(e) => setServerId(e.target.value)}>
                <option value="">All servers</option>
                {(serversQuery.data?.servers ?? []).map((s) => (
                  <option key={s.id} value={s.id}>{s.name}</option>
                ))}
              </Select>
            </div>
            <div className="min-w-[200px] flex-1">
              <Label htmlFor="c-search">Search</Label>
              <Input
                id="c-search"
                placeholder="Command type, server or args"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
              />
            </div>
            <div className="ml-auto pb-1 text-xs text-muted-foreground tabular">
              {filtered.length} command{filtered.length === 1 ? '' : 's'}
            </div>
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardContent className="p-0">
          {commandsQuery.isLoading ? (
            <LoadingBlock label="Loading commands" />
          ) : commandsQuery.isError ? (
            <div className="p-4">
              <ErrorState
                message={commandsQuery.error instanceof Error ? commandsQuery.error.message : 'Failed to load commands'}
                onRetry={() => void commandsQuery.refetch()}
              />
            </div>
          ) : allCommands.length === 0 ? (
            <EmptyState
              title="No commands yet"
              description={canQueue ? 'Queue a command from the button above to run an action on an agent.' : 'Commands queued by operators and admins will appear here.'}
            />
          ) : filtered.length === 0 ? (
            <EmptyState
              title="No commands match the filters"
              description="Try another status tab, server or search term."
            />
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-sm">
                <thead>
                  <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                    <th className="px-3 py-2.5 font-medium">Created</th>
                    <th className="px-3 py-2.5 font-medium">Server</th>
                    <th className="px-3 py-2.5 font-medium">Type</th>
                    <th className="px-3 py-2.5 font-medium">Args</th>
                    <th className="px-3 py-2.5 font-medium">Status</th>
                    <th className="px-3 py-2.5 font-medium">Exit code</th>
                    <th className="px-3 py-2.5 font-medium">Requested by</th>
                    <th className="px-3 py-2.5 text-right font-medium">Actions</th>
                  </tr>
                </thead>
                <tbody>
                  {filtered.map((c) => {
                    const args = compactArgs(c);
                    const canConfirm = c.status === 'awaiting_confirm' && isAdmin;
                    const canCancel = (c.status === 'awaiting_confirm' || c.status === 'pending') && isAdmin;
                    return (
                      <tr key={c.id} className="border-b border-border last:border-0 hover:bg-surface-muted/50">
                        <td className="px-3 py-2.5 whitespace-nowrap tabular" title={fmtDate(c.created_at)}>
                          {fmtDate(c.created_at)}
                        </td>
                        <td className="px-3 py-2.5 whitespace-nowrap">
                          <Link href={`/servers/${encodeURIComponent(c.server_id)}`} className="hover:underline">
                            {c.server_name || c.server_id}
                          </Link>
                        </td>
                        <td className="px-3 py-2.5 whitespace-nowrap">
                          <span className="font-mono text-xs">{c.type}</span>
                          {c.destructive && (
                            <span className="ml-1.5 rounded border border-warning/50 bg-warning-soft px-1 py-0.5 text-[10px] font-medium text-warning">
                              destructive
                            </span>
                          )}
                        </td>
                        <td className="max-w-[240px] px-3 py-2.5">
                          <span className="block truncate font-mono text-[11px] text-muted-foreground" title={args}>
                            {args || '—'}
                          </span>
                        </td>
                        <td className="px-3 py-2.5">
                          <StatusPill status={c.status} />
                        </td>
                        <td className="px-3 py-2.5 tabular">
                          {c.exit_code === null || c.exit_code === undefined ? '—' : c.exit_code}
                        </td>
                        <td className="px-3 py-2.5">{c.requested_by || '—'}</td>
                        <td className="px-3 py-2.5">
                          <div className="flex flex-wrap items-center justify-end gap-1.5">
                            {canConfirm && (
                              <Button
                                size="sm"
                                onClick={() => setPendingAction({ kind: 'confirm', cmd: c })}
                              >
                                <Check className="h-3.5 w-3.5" aria-hidden /> Confirm
                              </Button>
                            )}
                            {canCancel && (
                              <Button
                                variant="destructive"
                                size="sm"
                                onClick={() => setPendingAction({ kind: 'cancel', cmd: c })}
                              >
                                <X className="h-3.5 w-3.5" aria-hidden /> Cancel
                              </Button>
                            )}
                            <Button variant="outline" size="sm" onClick={() => setViewCmd(c)}>
                              <Eye className="h-3.5 w-3.5" aria-hidden /> View output
                            </Button>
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

      {/* View output dialog */}
      <Dialog open={!!viewCmd} onOpenChange={(open) => !open && setViewCmd(null)}>
        <DialogContent
          title="Command output"
          description={viewCmd ? `${viewCmd.type} · ${viewCmd.server_name || viewCmd.server_id}` : undefined}
          className="w-[min(820px,94vw)]"
        >
          {viewCmd && <CommandOutput cmd={viewCmd} />}
        </DialogContent>
      </Dialog>

      {/* Confirm / cancel dialog */}
      <Dialog
        open={!!pendingAction}
        onOpenChange={(open) => {
          if (!open && !actionPending) setPendingAction(null);
        }}
      >
        <DialogContent
          title={pendingAction?.kind === 'confirm' ? 'Confirm command' : 'Cancel command'}
          description={
            pendingAction?.kind === 'confirm'
              ? 'This dispatches the command to the agent on its next poll.'
              : 'The command will not be dispatched.'
          }
        >
          {pendingAction && (
            <div className="space-y-4">
              <div className="rounded-[8px] border border-border bg-background p-3 text-xs">
                <p>
                  <span className="text-muted-foreground">Server:</span>{' '}
                  <span className="font-medium">{pendingAction.cmd.server_name || pendingAction.cmd.server_id}</span>
                </p>
                <p className="mt-1">
                  <span className="text-muted-foreground">Command:</span>{' '}
                  <span className="font-mono">{pendingAction.cmd.type}</span>
                  {pendingAction.cmd.destructive && (
                    <span className="ml-1.5 rounded border border-warning/50 bg-warning-soft px-1 py-0.5 text-[10px] font-medium text-warning">
                      destructive
                    </span>
                  )}
                </p>
                <div className="mt-2">
                  <p className="mb-1 text-muted-foreground">Arguments</p>
                  <pre className="max-h-48 overflow-auto rounded-[6px] border border-border bg-surface p-2 font-mono text-[11px] whitespace-pre-wrap break-words">
                    {pendingAction.cmd.args_raw || JSON.stringify(pendingAction.cmd.args ?? {}, null, 2)}
                  </pre>
                </div>
              </div>
              {pendingAction.kind === 'confirm' ? (
                <>
                  <Notice tone="warn">Confirming will run this command as root on the agent&apos;s host.</Notice>
                  <div className="flex justify-end gap-2">
                    <Button variant="outline" disabled={actionPending} onClick={() => setPendingAction(null)}>
                      Cancel
                    </Button>
                    <Button
                      disabled={actionPending}
                      onClick={() => confirmMutation.mutate(pendingAction.cmd.id)}
                    >
                      {actionPending ? <Spinner /> : <Check className="h-4 w-4" aria-hidden />} Confirm
                    </Button>
                  </div>
                </>
              ) : (
                <div className="flex justify-end gap-2">
                  <Button variant="outline" disabled={actionPending} onClick={() => setPendingAction(null)}>
                    Keep command
                  </Button>
                  <Button
                    variant="danger"
                    disabled={actionPending}
                    onClick={() => cancelMutation.mutate(pendingAction.cmd.id)}
                  >
                    {actionPending ? <Spinner /> : <X className="h-4 w-4" aria-hidden />} Cancel command
                  </Button>
                </div>
              )}
            </div>
          )}
        </DialogContent>
      </Dialog>

      {/* Queue command dialog */}
      {canQueue && (
        <QueueCommandDialog
          open={queueOpen}
          onOpenChange={setQueueOpen}
          commandTypes={isAdmin ? (me?.command_types ?? []) : (me?.operator_commands ?? [])}
        />
      )}
    </>
  );
}

function CommandOutput({ cmd }: { cmd: Command }) {
  const args = cmd.args_raw || JSON.stringify(cmd.args ?? {}, null, 2);
  return (
    <div className="space-y-3 text-xs">
      <div className="grid gap-x-6 gap-y-1.5 rounded-[8px] border border-border bg-background p-3 sm:grid-cols-2">
        <Meta label="Status" value={<StatusPill status={cmd.status} />} />
        <Meta
          label="Server"
          value={
            <Link href={`/servers/${encodeURIComponent(cmd.server_id)}`} className="hover:underline">
              {cmd.server_name || cmd.server_id}
            </Link>
          }
        />
        <Meta label="Type" value={<span className="font-mono">{cmd.type}</span>} />
        <Meta label="Requested by" value={cmd.requested_by || '—'} />
        <Meta label="Created" value={<span className="tabular">{fmtDate(cmd.created_at)}</span>} />
        <Meta label="Issued" value={<span className="tabular">{fmtDate(cmd.issued_at)}</span>} />
        <Meta label="Dispatched" value={<span className="tabular">{fmtDate(cmd.dispatched_at)}</span>} />
        <Meta label="Finished" value={<span className="tabular">{fmtDate(cmd.finished_at)}</span>} />
        <Meta
          label="Exit code"
          value={<span className="tabular">{cmd.exit_code === null || cmd.exit_code === undefined ? '—' : cmd.exit_code}</span>}
        />
        <Meta label="Command ID" value={<span className="font-mono text-[11px] break-all">{cmd.id}</span>} />
      </div>

      <div>
        <p className="mb-1 font-medium text-muted-foreground">Arguments</p>
        <pre className="max-h-40 overflow-auto rounded-[8px] border border-border bg-background p-2.5 font-mono text-[11px] whitespace-pre-wrap break-words">
          {args}
        </pre>
      </div>

      {cmd.error && (
        <div>
          <p className="mb-1 font-medium text-danger">Error</p>
          <pre className="max-h-[40vh] overflow-auto rounded-[8px] border border-danger/40 bg-danger-soft/40 p-2.5 font-mono text-[11px] whitespace-pre-wrap break-words text-foreground">
            {cmd.error}
          </pre>
        </div>
      )}

      <div>
        <p className="mb-1 font-medium text-muted-foreground">Output</p>
        {cmd.output ? (
          <pre className="max-h-[45vh] overflow-auto rounded-[8px] border border-border bg-background p-2.5 font-mono text-[11px] whitespace-pre-wrap break-words">
            {cmd.output}
          </pre>
        ) : (
          <p className="rounded-[8px] border border-border bg-background p-2.5 text-muted-foreground">No output recorded.</p>
        )}
      </div>
    </div>
  );
}

function Meta({ label, value }: { label: string; value: React.ReactNode }) {
  return (
    <div className="flex items-baseline gap-2">
      <span className="w-24 shrink-0 text-muted-foreground">{label}</span>
      <span className="min-w-0 flex-1">{value}</span>
    </div>
  );
}

function QueueCommandDialog({
  open,
  onOpenChange,
  commandTypes,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  commandTypes: string[];
}) {
  const qc = useQueryClient();
  const [serverId, setServerId] = React.useState('');
  const [type, setType] = React.useState(commandTypes[0] ?? '');
  const [user, setUser] = React.useState('');
  const [filename, setFilename] = React.useState('');
  const [jobName, setJobName] = React.useState('');
  const [templateId, setTemplateId] = React.useState('');
  const [softEmail, setSoftEmail] = React.useState('');
  const [backupDataPath, setBackupDataPath] = React.useState('');
  const [error, setError] = React.useState('');

  const serversQuery = useQuery({
    queryKey: ['servers', 'all'],
    queryFn: () => api.servers(),
    enabled: open,
  });
  const templatesQuery = useQuery({
    queryKey: ['templates', 'all'],
    queryFn: () => api.templates(),
    enabled: open && type === 'apply_template',
  });

  const servers = serversQuery.data?.servers ?? [];
  const selectedServer = servers.find((s) => s.id === serverId);
  const templates = React.useMemo(() => {
    const list = templatesQuery.data?.templates ?? [];
    if (!selectedServer) return list;
    return list.filter((t) => !t.client_id || t.client_id === selectedServer.client_id);
  }, [templatesQuery.data, selectedServer]);

  // Keep the selected type valid if the available list changes.
  React.useEffect(() => {
    if (!open) return;
    if (commandTypes.length > 0 && !commandTypes.includes(type)) {
      setType(commandTypes[0]);
    }
  }, [open, commandTypes, type]);

  React.useEffect(() => {
    if (!open) {
      setError('');
    }
  }, [open]);

  const reset = () => {
    setServerId('');
    setType(commandTypes[0] ?? '');
    setUser('');
    setFilename('');
    setJobName('');
    setTemplateId('');
    setSoftEmail('');
    setBackupDataPath('');
    setError('');
  };

  const createMutation = useMutation({
    mutationFn: ({ serverId: sid, input }: { serverId: string; input: CommandInput }) =>
      api.createCommand(sid, input),
    onSuccess: (res) => {
      const cmd = res?.command;
      if (cmd?.status === 'awaiting_confirm') {
        toast.success('Command created — confirm it below before it is dispatched');
      } else {
        toast.success('Command queued');
      }
      void qc.invalidateQueries({ queryKey: ['commands'] });
      reset();
      onOpenChange(false);
    },
    onError: (e) => {
      setError(e instanceof ApiError ? e.message : 'Could not queue command');
    },
  });

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    if (!serverId) {
      setError('Select a server.');
      return;
    }
    if (!type) {
      setError('Select a command type.');
      return;
    }
    const input: CommandInput = { type };
    if (type === 'backup_now' || type === 'restore_check' || type === 'restore') {
      if (!user.trim()) {
        setError('User is required for ' + type + '.');
        return;
      }
      input.user = user.trim();
      if ((type === 'restore_check' || type === 'restore') && filename.trim()) input.filename = filename.trim();
    } else if (JOB_TYPES.includes(type)) {
      if (!jobName.trim()) {
        setError('Job name is required for ' + type + '.');
        return;
      }
      input.job_name = jobName.trim();
    } else if (type === 'apply_template') {
      if (!templateId) {
        setError('Select a template.');
        return;
      }
      input.template_id = templateId;
    } else if (type === 'settings_update') {
      if (!softEmail.trim()) {
        setError('Soft email is required for settings_update.');
        return;
      }
      input.soft_email = softEmail.trim();
      input.backup_data_path = backupDataPath.trim();
    }
    createMutation.mutate({ serverId, input });
  };

  return (
    <Dialog
      open={open}
      onOpenChange={(v) => {
        if (!createMutation.isPending) onOpenChange(v);
      }}
    >
      <DialogContent
        title="Queue command"
        description="Send a whitelisted command to an agent. The agent runs it on its next poll."
      >
        {commandTypes.length === 0 ? (
          <Notice tone="warn">Your role has no queueable command types.</Notice>
        ) : (
          <form className="space-y-3" onSubmit={submit} noValidate>
            {error && <Notice tone="err">{error}</Notice>}
            {serversQuery.isError && (
              <Notice tone="err">Could not load servers. Close this dialog and try again.</Notice>
            )}
            <div className="grid gap-3 sm:grid-cols-2">
              <div>
                <Label htmlFor="q-server">Server</Label>
                <Select
                  id="q-server"
                  value={serverId}
                  onChange={(e) => {
                    setServerId(e.target.value);
                    setTemplateId('');
                  }}
                >
                  <option value="">— select server —</option>
                  {servers.map((s) => (
                    <option key={s.id} value={s.id}>
                      {s.name}
                      {s.client_name ? ` · ${s.client_name}` : ''}
                    </option>
                  ))}
                </Select>
              </div>
              <div>
                <Label htmlFor="q-type">Command type</Label>
                <Select
                  id="q-type"
                  value={type}
                  onChange={(e) => {
                    setType(e.target.value);
                    setError('');
                  }}
                >
                  {commandTypes.map((t) => (
                    <option key={t} value={t}>{t}</option>
                  ))}
                </Select>
              </div>
            </div>

            {(type === 'backup_now' || type === 'restore_check' || type === 'restore') && (
              <div className="grid gap-3 sm:grid-cols-2">
                <div>
                  <Label htmlFor="q-user">User</Label>
                  <Input
                    id="q-user"
                    placeholder="cPanel / Backuply user"
                    value={user}
                    onChange={(e) => setUser(e.target.value)}
                  />
                </div>
                {(type === 'restore_check' || type === 'restore') && (
                  <div>
                    <Label htmlFor="q-filename">
                      {type === 'restore' ? 'Filename (optional — blank restores newest)' : 'Filename (optional)'}
                    </Label>
                    <Input
                      id="q-filename"
                      placeholder="Backup archive filename"
                      value={filename}
                      onChange={(e) => setFilename(e.target.value)}
                    />
                  </div>
                )}
              </div>
            )}

            {JOB_TYPES.includes(type) && (
              <div>
                <Label htmlFor="q-job">Job name</Label>
                <Input
                  id="q-job"
                  placeholder="Exact Backuply job name"
                  value={jobName}
                  onChange={(e) => setJobName(e.target.value)}
                />
              </div>
            )}

            {type === 'apply_template' && (
              <div>
                <Label htmlFor="q-template">Template</Label>
                <Select
                  id="q-template"
                  value={templateId}
                  onChange={(e) => setTemplateId(e.target.value)}
                  disabled={templatesQuery.isLoading}
                >
                  <option value="">
                    {templatesQuery.isLoading ? 'Loading templates…' : templates.length === 0 ? '— no templates for this client —' : '— select template —'}
                  </option>
                  {templates.map((t) => (
                    <option key={t.id} value={t.id}>
                      {t.name}
                      {t.client_name ? ` · ${t.client_name}` : ''}
                    </option>
                  ))}
                </Select>
              </div>
            )}

            {type === 'settings_update' && (
              <div className="grid gap-3 sm:grid-cols-2">
                <div>
                  <Label htmlFor="q-soft-email">Soft email</Label>
                  <Input
                    id="q-soft-email"
                    type="email"
                    placeholder="alerts@example.com"
                    value={softEmail}
                    onChange={(e) => setSoftEmail(e.target.value)}
                  />
                </div>
                <div>
                  <Label htmlFor="q-data-path">Backup data path</Label>
                  <Input
                    id="q-data-path"
                    placeholder="/var/backuply"
                    value={backupDataPath}
                    onChange={(e) => setBackupDataPath(e.target.value)}
                  />
                </div>
              </div>
            )}

            <Notice tone="warn">
              Destructive commands (update, apply_template, delete_job) are created as awaiting confirmation and are not
              sent to the agent until an admin confirms them in a separate step.
            </Notice>

            <div className="flex justify-end gap-2 pt-1">
              <Button
                variant="outline"
                disabled={createMutation.isPending}
                onClick={() => onOpenChange(false)}
              >
                Cancel
              </Button>
              <Button type="submit" disabled={createMutation.isPending || serversQuery.isLoading}>
                {createMutation.isPending ? <Spinner /> : <Plus className="h-4 w-4" aria-hidden />} Queue command
              </Button>
            </div>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}
