'use client';

import * as React from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Pencil, Plus, Trash2 } from 'lucide-react';
import { toast } from 'sonner';
import { api, ApiError } from '@/lib/api';
import type { Client, Group } from '@/lib/types';
import { useAuth } from '@/components/auth-provider';
import { fmtDate, hasRole } from '@/lib/utils';
import { PageHeader } from '@/components/page-header';
import { ConfirmActionDialog } from '@/components/server-actions';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Dialog, DialogContent } from '@/components/ui/dialog';
import { Input, Label, Select, Textarea } from '@/components/ui/input';
import { EmptyState, ErrorState, LoadingBlock, Notice, Spinner } from '@/components/ui/feedback';

function errMessage(err: unknown, fallback: string): string {
  if (err instanceof ApiError) {
    if (err.fields && Object.keys(err.fields).length) {
      return `${err.message} (${Object.entries(err.fields).map(([k, v]) => `${k}: ${v}`).join('; ')})`;
    }
    return err.message;
  }
  return err instanceof Error ? err.message : fallback;
}

function ClientDialog({
  open,
  onOpenChange,
  editing,
}: {
  open: boolean;
  onOpenChange: (v: boolean) => void;
  editing: Client | null;
}) {
  const qc = useQueryClient();
  const [name, setName] = React.useState('');
  const [notes, setNotes] = React.useState('');
  const [error, setError] = React.useState('');

  React.useEffect(() => {
    if (open) {
      setName(editing?.name ?? '');
      setNotes(editing?.notes ?? '');
      setError('');
    }
  }, [open, editing]);

  const save = useMutation({
    mutationFn: () => {
      if (!name.trim()) throw new ApiError(400, 'validation', 'Name is required');
      return editing ? api.updateClient(editing.id, name.trim(), notes.trim()) : api.createClient(name.trim(), notes.trim());
    },
    onSuccess: () => {
      toast.success(editing ? 'Client updated' : 'Client created');
      void qc.invalidateQueries({ queryKey: ['clients'] });
      onOpenChange(false);
    },
    onError: (e) => setError(errMessage(e, 'Failed to save client')),
  });

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title={editing ? 'Edit client' : 'New client'} description="Clients group their own servers, groups and templates.">
        {error && (
          <Notice tone="err" className="mb-3">
            {error}
          </Notice>
        )}
        <form
          className="space-y-3"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            save.mutate();
          }}
        >
          <div>
            <Label htmlFor="client-name">Name</Label>
            <Input id="client-name" value={name} onChange={(e) => setName(e.target.value)} maxLength={120} />
          </div>
          <div>
            <Label htmlFor="client-notes">Notes (optional)</Label>
            <Textarea id="client-notes" value={notes} onChange={(e) => setNotes(e.target.value)} rows={3} />
          </div>
          <div className="flex justify-end gap-2 pt-1">
            <Button variant="outline" onClick={() => onOpenChange(false)} disabled={save.isPending}>
              Cancel
            </Button>
            <Button type="submit" disabled={save.isPending}>
              {save.isPending && <Spinner />}
              {editing ? 'Save changes' : 'Create client'}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function GroupDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (v: boolean) => void }) {
  const qc = useQueryClient();
  const clients = useQuery({ queryKey: ['clients'], queryFn: api.clients, enabled: open });
  const [clientId, setClientId] = React.useState('');
  const [name, setName] = React.useState('');
  const [error, setError] = React.useState('');

  React.useEffect(() => {
    if (open) {
      setClientId('');
      setName('');
      setError('');
    }
  }, [open]);

  const create = useMutation({
    mutationFn: () => {
      if (!clientId) throw new ApiError(400, 'validation', 'Client is required');
      if (!name.trim()) throw new ApiError(400, 'validation', 'Name is required');
      return api.createGroup(clientId, name.trim());
    },
    onSuccess: () => {
      toast.success('Group created');
      void qc.invalidateQueries({ queryKey: ['groups'] });
      void qc.invalidateQueries({ queryKey: ['clients'] });
      onOpenChange(false);
    },
    onError: (e) => setError(errMessage(e, 'Failed to create group')),
  });

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title="New group" description="Groups target group-based template assignments.">
        {error && (
          <Notice tone="err" className="mb-3">
            {error}
          </Notice>
        )}
        <form
          className="space-y-3"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            create.mutate();
          }}
        >
          <div>
            <Label htmlFor="group-client">Client</Label>
            <Select id="group-client" value={clientId} onChange={(e) => setClientId(e.target.value)}>
              <option value="">— select client —</option>
              {(clients.data?.clients ?? []).map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </Select>
          </div>
          <div>
            <Label htmlFor="group-name">Group name</Label>
            <Input id="group-name" value={name} onChange={(e) => setName(e.target.value)} maxLength={120} />
          </div>
          <div className="flex justify-end gap-2 pt-1">
            <Button variant="outline" onClick={() => onOpenChange(false)} disabled={create.isPending}>
              Cancel
            </Button>
            <Button type="submit" disabled={create.isPending}>
              {create.isPending && <Spinner />}
              Create group
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}

export default function ClientsPage() {
  const { me } = useAuth();
  const qc = useQueryClient();
  const isAdmin = hasRole(me?.user.role, 'admin');
  const [clientDialog, setClientDialog] = React.useState(false);
  const [editingClient, setEditingClient] = React.useState<Client | null>(null);
  const [deleteClient, setDeleteClient] = React.useState<Client | null>(null);
  const [groupDialog, setGroupDialog] = React.useState(false);
  const [deleteGroup, setDeleteGroup] = React.useState<Group | null>(null);

  const clients = useQuery({ queryKey: ['clients'], queryFn: api.clients });
  const groups = useQuery({ queryKey: ['groups'], queryFn: () => api.groups() });

  const removeClient = useMutation({
    mutationFn: (id: string) => api.deleteClient(id),
    onSuccess: () => {
      toast.success('Client deleted');
      void qc.invalidateQueries({ queryKey: ['clients'] });
      void qc.invalidateQueries({ queryKey: ['groups'] });
      void qc.invalidateQueries({ queryKey: ['servers'] });
      void qc.invalidateQueries({ queryKey: ['templates'] });
      void qc.invalidateQueries({ queryKey: ['assignments'] });
    },
    onError: (e) => toast.error(errMessage(e, 'Failed to delete client')),
  });

  const removeGroup = useMutation({
    mutationFn: (id: string) => api.deleteGroup(id),
    onSuccess: () => {
      toast.success('Group deleted');
      void qc.invalidateQueries({ queryKey: ['groups'] });
      void qc.invalidateQueries({ queryKey: ['servers'] });
      void qc.invalidateQueries({ queryKey: ['assignments'] });
    },
    onError: (e) => toast.error(errMessage(e, 'Failed to delete group')),
  });

  const clientList = clients.data?.clients ?? [];
  const groupList = groups.data?.groups ?? [];

  return (
    <>
      <PageHeader
        title="Clients & groups"
        description="Tenants, their groups and note fields"
        actions={
          isAdmin ? (
            <>
              <Button variant="outline" onClick={() => setGroupDialog(true)}>
                <Plus className="h-4 w-4" aria-hidden /> New group
              </Button>
              <Button
                onClick={() => {
                  setEditingClient(null);
                  setClientDialog(true);
                }}
              >
                <Plus className="h-4 w-4" aria-hidden /> New client
              </Button>
            </>
          ) : (
            <Badge tone="muted">Read-only — admin role required to edit clients or groups</Badge>
          )
        }
      />

      <div className="space-y-5">
        <Card>
          <CardHeader>
            <div>
              <CardTitle>Clients</CardTitle>
              <CardDescription>Each client has isolated groups, servers, templates and assignments</CardDescription>
            </div>
          </CardHeader>
          <CardContent className="p-0">
            {clients.isLoading ? (
              <LoadingBlock label="Loading clients" />
            ) : clients.isError ? (
              <div className="p-4">
                <ErrorState
                  message={clients.error instanceof Error ? clients.error.message : 'Failed to load clients'}
                  onRetry={() => void clients.refetch()}
                />
              </div>
            ) : clientList.length === 0 ? (
              <EmptyState
                title="No clients yet"
                description={isAdmin ? 'Create a client before adding servers or groups.' : 'An admin can create clients.'}
                action={
                  isAdmin ? (
                    <Button
                      size="sm"
                      onClick={() => {
                        setEditingClient(null);
                        setClientDialog(true);
                      }}
                    >
                      <Plus className="h-4 w-4" aria-hidden /> New client
                    </Button>
                  ) : undefined
                }
              />
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-sm">
                  <thead>
                    <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                      <th className="px-4 py-2.5 font-medium">Name</th>
                      <th className="px-3 py-2.5 font-medium">Notes</th>
                      <th className="px-3 py-2.5 font-medium">Groups</th>
                      <th className="px-3 py-2.5 font-medium">Created</th>
                      {isAdmin && <th className="px-3 py-2.5 text-right font-medium">Actions</th>}
                    </tr>
                  </thead>
                  <tbody>
                    {clientList.map((c) => {
                      const groupCount = groupList.filter((g) => g.client_id === c.id).length;
                      return (
                        <tr key={c.id} className="border-b border-border last:border-0 hover:bg-surface-muted/50">
                          <td className="px-4 py-2.5">
                            <p className="font-medium">{c.name}</p>
                            <p className="font-mono text-[10px] text-muted-foreground">{c.id}</p>
                          </td>
                          <td className="max-w-[320px] px-3 py-2.5 text-muted-foreground">
                            <span className="line-clamp-2" title={c.notes || undefined}>
                              {c.notes || '—'}
                            </span>
                          </td>
                          <td className="px-3 py-2.5 tabular">{groupCount}</td>
                          <td className="px-3 py-2.5 tabular whitespace-nowrap text-muted-foreground">{fmtDate(c.created_at)}</td>
                          {isAdmin && (
                            <td className="px-3 py-2.5">
                              <div className="flex justify-end gap-1.5">
                                <Button
                                  variant="ghost"
                                  size="sm"
                                  onClick={() => {
                                    setEditingClient(c);
                                    setClientDialog(true);
                                  }}
                                >
                                  <Pencil className="h-3.5 w-3.5" aria-hidden /> Edit
                                </Button>
                                <Button variant="destructive" size="sm" onClick={() => setDeleteClient(c)}>
                                  <Trash2 className="h-3.5 w-3.5" aria-hidden /> Delete
                                </Button>
                              </div>
                            </td>
                          )}
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <div>
              <CardTitle>Groups</CardTitle>
              <CardDescription>Groups belong to one client and are used as assignment targets</CardDescription>
            </div>
          </CardHeader>
          <CardContent className="p-0">
            {groups.isLoading ? (
              <LoadingBlock label="Loading groups" />
            ) : groups.isError ? (
              <div className="p-4">
                <ErrorState
                  message={groups.error instanceof Error ? groups.error.message : 'Failed to load groups'}
                  onRetry={() => void groups.refetch()}
                />
              </div>
            ) : groupList.length === 0 ? (
              <EmptyState
                title="No groups yet"
                description={isAdmin ? 'Create a group inside a client.' : 'An admin can create groups.'}
                action={
                  isAdmin ? (
                    <Button size="sm" onClick={() => setGroupDialog(true)}>
                      <Plus className="h-4 w-4" aria-hidden /> New group
                    </Button>
                  ) : undefined
                }
              />
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-sm">
                  <thead>
                    <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                      <th className="px-4 py-2.5 font-medium">Group</th>
                      <th className="px-3 py-2.5 font-medium">Client</th>
                      {isAdmin && <th className="px-3 py-2.5 text-right font-medium">Actions</th>}
                    </tr>
                  </thead>
                  <tbody>
                    {groupList.map((g) => (
                      <tr key={g.id} className="border-b border-border last:border-0 hover:bg-surface-muted/50">
                        <td className="px-4 py-2.5">
                          <p className="font-medium">{g.name}</p>
                          <p className="font-mono text-[10px] text-muted-foreground">{g.id}</p>
                        </td>
                        <td className="px-3 py-2.5 text-muted-foreground">{g.client_name}</td>
                        {isAdmin && (
                          <td className="px-3 py-2.5">
                            <div className="flex justify-end gap-1.5">
                              <Button variant="destructive" size="sm" onClick={() => setDeleteGroup(g)}>
                                <Trash2 className="h-3.5 w-3.5" aria-hidden /> Delete
                              </Button>
                            </div>
                          </td>
                        )}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </CardContent>
        </Card>
      </div>

      <ClientDialog open={clientDialog} onOpenChange={setClientDialog} editing={editingClient} />
      <GroupDialog open={groupDialog} onOpenChange={setGroupDialog} />

      <ConfirmActionDialog
        open={deleteClient !== null}
        onOpenChange={(v) => {
          if (!v) setDeleteClient(null);
        }}
        title="Delete client"
        description={
          <div className="space-y-2">
            <Notice tone="warn">
              Deleting client <strong>{deleteClient?.name}</strong> cascades: its groups, servers, client-scoped
              templates and their assignments are permanently removed.
            </Notice>
            <p>This cannot be undone.</p>
          </div>
        }
        confirmLabel="Delete client"
        requireText={deleteClient?.name}
        onConfirm={async () => {
          if (deleteClient) await removeClient.mutateAsync(deleteClient.id);
        }}
      />

      <ConfirmActionDialog
        open={deleteGroup !== null}
        onOpenChange={(v) => {
          if (!v) setDeleteGroup(null);
        }}
        title="Delete group"
        description={
          <p>
            Delete group <strong>{deleteGroup?.name}</strong> ({deleteGroup?.client_name})? Servers in it become
            ungrouped and group assignments targeted at it are removed.
          </p>
        }
        confirmLabel="Delete group"
        requireText={deleteGroup?.name}
        onConfirm={async () => {
          if (deleteGroup) await removeGroup.mutateAsync(deleteGroup.id);
        }}
      />
    </>
  );
}
