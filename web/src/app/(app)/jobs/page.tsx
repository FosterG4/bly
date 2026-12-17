'use client';

import * as React from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useForm, useWatch, type Resolver } from 'react-hook-form';
import { zodResolver } from '@hookform/resolvers/zod';
import { Plus, Trash2, Pencil, Rocket } from 'lucide-react';
import { toast } from 'sonner';
import { api, ApiError } from '@/lib/api';
import {
  cronFromForm,
  describeCron,
  emptyTemplateForm,
  formFromTemplate,
  specFromForm,
  templateFormSchema,
  METHODS,
  TYPES,
  SCHEDULES,
  type TemplateFormValues,
} from '@/lib/spec';
import type { Assignment, Template } from '@/lib/types';
import { fmtDate, hasRole } from '@/lib/utils';
import { useAuth } from '@/components/auth-provider';
import { PageHeader } from '@/components/page-header';
import { ConfirmActionDialog } from '@/components/server-actions';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Dialog, DialogContent } from '@/components/ui/dialog';
import { Input, Label, Select, Textarea } from '@/components/ui/input';
import { EmptyState, ErrorState, LoadingBlock, Notice, Spinner } from '@/components/ui/feedback';

// ---------- helpers ----------

function fieldErrorList(err: unknown): string[] {
  if (!(err instanceof ApiError) || !err.fields) return [];
  return Object.entries(err.fields).map(([k, v]) => `${k}: ${v}`);
}

function errMessage(err: unknown, fallback: string): string {
  if (err instanceof ApiError) {
    const fields = fieldErrorList(err);
    return fields.length ? `${err.message} (${fields.join('; ')})` : err.message;
  }
  return err instanceof Error ? err.message : fallback;
}

// Derive the same effective cron the hub uses for drift, then describe it, so
// the table reads "Daily at 02:00" instead of raw "daily 0 2".
function scheduleSummary(t: Template): string {
  const s = t.spec ?? {};
  if (typeof s.cron === 'string' && s.cron.trim()) return describeCron(s.cron);
  const schedule = String(s.schedule ?? '').toLowerCase();
  if (!schedule) return '—';
  const minute = String(s.minute ?? '0');
  const hour = String(s.hour ?? '0');
  if (schedule === 'hourly') return describeCron(`${minute} * * * *`);
  if (schedule === 'weekly') return describeCron(`${minute} ${hour} * * ${String(s.weekday ?? '0')}`);
  if (schedule === 'monthly') return describeCron(`${minute} ${hour} ${String(s.day ?? '1')} * *`);
  if (schedule === 'daily') return describeCron(`${minute} ${hour} * * *`);
  return `${schedule} ${minute} ${hour}`.trim();
}

function methodsSummary(t: Template): string {
  const s = t.spec ?? {};
  const m = s.backup_method ? String(s.backup_method) : '';
  const ty = s.backup_type ? String(s.backup_type) : '';
  return [m, ty].filter(Boolean).join(' / ') || '—';
}

function assignmentState(a: Assignment): { label: string; tone: 'ok' | 'warn' | 'bad' | 'muted' } {
  if (!a.enabled) return { label: 'disabled', tone: 'bad' };
  if (a.rollout_canary && a.promoted) return { label: 'promoted', tone: 'ok' };
  if (a.rollout_canary && !a.promoted) return { label: 'canary only', tone: 'warn' };
  return { label: 'active', tone: 'ok' };
}

// ---------- Template form dialog ----------

function TemplateDialog({
  open,
  onOpenChange,
  editing,
}: {
  open: boolean;
  onOpenChange: (v: boolean) => void;
  editing: Template | null;
}) {
  const qc = useQueryClient();
  const clients = useQuery({ queryKey: ['clients'], queryFn: api.clients });
  const [serverError, setServerError] = React.useState('');

  const {
    register,
    handleSubmit,
    control,
    reset,
    formState: { errors },
  } = useForm<TemplateFormValues>({
    // templateFormSchema coerces max_retries, so its input type differs from its
    // output type; the form stores strings and the resolver returns parsed values.
    resolver: zodResolver(templateFormSchema) as unknown as Resolver<TemplateFormValues>,
    defaultValues: emptyTemplateForm,
  });

  React.useEffect(() => {
    if (open) {
      reset(editing ? formFromTemplate(editing) : emptyTemplateForm);
      setServerError('');
    }
  }, [open, editing, reset]);

  const watched = useWatch({ control });
  const values: TemplateFormValues = { ...emptyTemplateForm, ...watched };
  const cronPreview = cronFromForm(values);
  const schedule = values.schedule;

  const save = useMutation({
    mutationFn: (v: TemplateFormValues) => {
      const input = {
        name: v.name.trim(),
        description: (v.description ?? '').trim(),
        client_id: v.client_id || undefined,
        spec: specFromForm(v),
      };
      if (editing) return api.updateTemplate(editing.id, input);
      return api.createTemplate(input);
    },
    onSuccess: () => {
      toast.success(editing ? 'Template updated' : 'Template created');
      void qc.invalidateQueries({ queryKey: ['templates'] });
      onOpenChange(false);
    },
    onError: (e) => setServerError(errMessage(e, 'Failed to save template')),
  });

  const errText = (msg?: string) => (msg ? <p className="mt-1 text-xs text-danger">{msg}</p> : null);

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        title={editing ? 'Edit template' : 'New template'}
        description="Templates define a Backuply job. Assign them to a group, server, or canary rollout."
      >
        {serverError && (
          <Notice tone="err" className="mb-3">
            {serverError}
          </Notice>
        )}
        <form onSubmit={handleSubmit((v) => save.mutate(v))} noValidate className="space-y-4">
          <div className="grid gap-3 sm:grid-cols-2">
            <div>
              <Label htmlFor="tpl-name">Name</Label>
              <Input id="tpl-name" {...register('name')} />
              {errText(errors.name?.message)}
            </div>
            <div>
              <Label htmlFor="tpl-scope">Scope</Label>
              <Select id="tpl-scope" {...register('client_id')}>
                <option value="">Global</option>
                {(clients.data?.clients ?? []).map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name}
                  </option>
                ))}
              </Select>
            </div>
          </div>
          <div>
            <Label htmlFor="tpl-desc">Description</Label>
            <Textarea id="tpl-desc" rows={2} {...register('description')} />
            {errText(errors.description?.message)}
          </div>

          <fieldset className="space-y-3 rounded-[8px] border border-border p-3">
            <legend className="px-1 text-xs font-medium text-muted-foreground">Job spec</legend>
            <div className="grid gap-3 sm:grid-cols-2">
              <div>
                <Label htmlFor="tpl-job-name">Job name (blank = template name)</Label>
                <Input id="tpl-job-name" {...register('job_name')} />
                {errText(errors.job_name?.message)}
              </div>
              <div>
                <Label htmlFor="tpl-method">Backup method</Label>
                <Select id="tpl-method" {...register('backup_method')}>
                  {METHODS.map((m) => (
                    <option key={m} value={m}>
                      {m}
                    </option>
                  ))}
                </Select>
              </div>
              <div>
                <Label htmlFor="tpl-type">Backup type</Label>
                <Select id="tpl-type" {...register('backup_type')}>
                  {TYPES.map((t) => (
                    <option key={t} value={t}>
                      {t}
                    </option>
                  ))}
                </Select>
              </div>
              <div>
                <Label htmlFor="tpl-server">Backup server (optional)</Label>
                <Input id="tpl-server" {...register('backup_server')} placeholder="local" />
                {errText(errors.backup_server?.message)}
              </div>
              <div>
                <Label htmlFor="tpl-path">Backup path (optional)</Label>
                <Input id="tpl-path" {...register('backup_path')} placeholder="/backup" />
                {errText(errors.backup_path?.message)}
              </div>
              <div>
                <Label htmlFor="tpl-retries">Max retries</Label>
                <Input id="tpl-retries" type="number" min={0} max={100} {...register('max_retries')} />
                {errText(errors.max_retries?.message)}
              </div>
            </div>
          </fieldset>

          <fieldset className="space-y-3 rounded-[8px] border border-border p-3">
            <legend className="px-1 text-xs font-medium text-muted-foreground">Schedule</legend>
            <div className="grid gap-3 sm:grid-cols-2">
              <div>
                <Label htmlFor="tpl-schedule">Schedule</Label>
                <Select id="tpl-schedule" {...register('schedule')}>
                  {SCHEDULES.map((s) => (
                    <option key={s} value={s}>
                      {s}
                    </option>
                  ))}
                </Select>
              </div>
              {schedule !== 'custom' && (
                <div>
                  <Label htmlFor="tpl-minute">Minute (0-59)</Label>
                  <Input id="tpl-minute" {...register('minute')} />
                  {errText(errors.minute?.message)}
                </div>
              )}
            </div>
            {schedule === 'daily' || schedule === 'weekly' || schedule === 'monthly' ? (
              <div>
                <Label htmlFor="tpl-hour">Hour (0-23)</Label>
                <Input id="tpl-hour" {...register('hour')} />
                {errText(errors.hour?.message)}
              </div>
            ) : null}
            {schedule === 'monthly' ? (
              <div>
                <Label htmlFor="tpl-day">Day of month (1-31)</Label>
                <Input id="tpl-day" {...register('day')} />
                {errText(errors.day?.message)}
              </div>
            ) : null}
            {schedule === 'weekly' ? (
              <div>
                <Label htmlFor="tpl-weekday">Weekday (0=Sunday … 6=Saturday)</Label>
                <Input id="tpl-weekday" {...register('weekday')} />
                {errText(errors.weekday?.message)}
              </div>
            ) : null}
            {schedule === 'hourly' ? (
              <p className="text-xs text-muted-foreground">Runs every hour as selected by minute.</p>
            ) : null}
            {schedule === 'custom' ? (
              <div>
                <Label htmlFor="tpl-cron">Cron expression (5 fields: minute hour day month weekday)</Label>
                <Input id="tpl-cron" {...register('cron')} placeholder="0 2 * * *" className="font-mono" />
                {errText(errors.cron?.message)}
              </div>
            ) : null}
            <Notice tone="info">
              <span className="font-mono">{cronPreview || '—'}</span> — {describeCron(cronPreview)}
            </Notice>
          </fieldset>

          <div className="grid gap-3 sm:grid-cols-2">
            <div>
              <Label htmlFor="tpl-users">Users (comma separated, blank = all)</Label>
              <Input id="tpl-users" {...register('users')} placeholder="sample1, sample2" />
              <p className="mt-1 text-[11px] text-muted-foreground">
                Backuply 1.3.8&apos;s CLI ignores per-user selection for scheduled jobs (it always stores
                &quot;all&quot;). The hub reports the apply as failed in that case; use <strong>Backup now</strong> for a
                single user or a Backuply Account Filter instead.
              </p>
              {errText(errors.users?.message)}
            </div>
            <div>
              <Label htmlFor="tpl-excludes">Exclude paths (comma separated)</Label>
              <Input id="tpl-excludes" {...register('exclude_paths')} placeholder="/var/cache, /tmp" />
              {errText(errors.exclude_paths?.message)}
            </div>
          </div>

          <div className="flex justify-end gap-2 pt-1">
            <Button variant="outline" onClick={() => onOpenChange(false)} disabled={save.isPending}>
              Cancel
            </Button>
            <Button type="submit" disabled={save.isPending}>
              {save.isPending && <Spinner />}
              {editing ? 'Save changes' : 'Create template'}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}

// ---------- Assign template dialog ----------

function AssignDialog({
  open,
  onOpenChange,
}: {
  open: boolean;
  onOpenChange: (v: boolean) => void;
}) {
  const qc = useQueryClient();
  const [templateId, setTemplateId] = React.useState('');
  const [targetKind, setTargetKind] = React.useState<'group' | 'server'>('group');
  const [groupId, setGroupId] = React.useState('');
  const [serverId, setServerId] = React.useState('');
  const [canaryId, setCanaryId] = React.useState('');
  const [error, setError] = React.useState('');

  const templates = useQuery({ queryKey: ['templates'], queryFn: () => api.templates(), enabled: open });
  const groups = useQuery({ queryKey: ['groups'], queryFn: () => api.groups(), enabled: open });
  const servers = useQuery({ queryKey: ['servers'], queryFn: () => api.servers(), enabled: open });

  React.useEffect(() => {
    if (open) {
      setTemplateId('');
      setTargetKind('group');
      setGroupId('');
      setServerId('');
      setCanaryId('');
      setError('');
    }
  }, [open]);

  const create = useMutation({
    mutationFn: () => {
      if (!templateId) throw new ApiError(400, 'validation', 'Template is required');
      if (targetKind === 'group' && !groupId) throw new ApiError(400, 'validation', 'Group is required');
      if (targetKind === 'server' && !serverId) throw new ApiError(400, 'validation', 'Server is required');
      return api.createAssignment({
        template_id: templateId,
        group_id: targetKind === 'group' ? groupId : undefined,
        server_id: targetKind === 'server' ? serverId : undefined,
        canary_server_id: targetKind === 'group' && canaryId ? canaryId : undefined,
      });
    },
    onSuccess: () => {
      toast.success('Template assigned');
      void qc.invalidateQueries({ queryKey: ['assignments'] });
      void qc.invalidateQueries({ queryKey: ['servers'] });
      onOpenChange(false);
    },
    onError: (e) => setError(errMessage(e, 'Failed to assign template')),
  });

  const canaryCandidates = React.useMemo(() => {
    if (targetKind !== 'group' || !groupId) return [];
    return (servers.data?.servers ?? []).filter((s) => s.group_id === groupId);
  }, [servers.data, targetKind, groupId]);

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title="Assign template" description="Target a group (optionally with a canary rollout) or a single server.">
        {error && (
          <Notice tone="err" className="mb-3">
            {error}
          </Notice>
        )}
        <div className="space-y-3">
          <div>
            <Label htmlFor="as-template">Template</Label>
            <Select id="as-template" value={templateId} onChange={(e) => setTemplateId(e.target.value)}>
              <option value="">— select template —</option>
              {(templates.data?.templates ?? []).map((t) => (
                <option key={t.id} value={t.id}>
                  {t.name}
                  {t.client_name ? ` (${t.client_name})` : ' (Global)'}
                </option>
              ))}
            </Select>
          </div>

          <fieldset className="rounded-[8px] border border-border p-3">
            <legend className="px-1 text-xs font-medium text-muted-foreground">Target</legend>
            <div className="mb-3 flex gap-4 text-sm">
              <label className="flex items-center gap-1.5">
                <input
                  type="radio"
                  name="target-kind"
                  value="group"
                  checked={targetKind === 'group'}
                  onChange={() => {
                    setTargetKind('group');
                    setServerId('');
                  }}
                />
                Group
              </label>
              <label className="flex items-center gap-1.5">
                <input
                  type="radio"
                  name="target-kind"
                  value="server"
                  checked={targetKind === 'server'}
                  onChange={() => {
                    setTargetKind('server');
                    setGroupId('');
                    setCanaryId('');
                  }}
                />
                Server
              </label>
            </div>
            {targetKind === 'group' ? (
              <div>
                <Label htmlFor="as-group">Group</Label>
                <Select id="as-group" value={groupId} onChange={(e) => { setGroupId(e.target.value); setCanaryId(''); }}>
                  <option value="">— select group —</option>
                  {(groups.data?.groups ?? []).map((g) => (
                    <option key={g.id} value={g.id}>
                      {g.client_name} · {g.name}
                    </option>
                  ))}
                </Select>
              </div>
            ) : (
              <div>
                <Label htmlFor="as-server">Server</Label>
                <Select id="as-server" value={serverId} onChange={(e) => setServerId(e.target.value)}>
                  <option value="">— select server —</option>
                  {(servers.data?.servers ?? []).map((s) => (
                    <option key={s.id} value={s.id}>
                      {s.name} ({s.client_name})
                    </option>
                  ))}
                </Select>
              </div>
            )}
          </fieldset>

          {targetKind === 'group' && (
            <div>
              <Label htmlFor="as-canary">Canary server (optional)</Label>
              <Select id="as-canary" value={canaryId} onChange={(e) => setCanaryId(e.target.value)} disabled={!groupId}>
                <option value="">No canary — roll out to the whole group</option>
                {canaryCandidates.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.name}
                  </option>
                ))}
              </Select>
              <p className="mt-1 text-xs text-muted-foreground">
                The rollout stays gated to the canary until you promote it fleet-wide.
              </p>
            </div>
          )}

          <div className="flex justify-end gap-2 pt-1">
            <Button variant="outline" onClick={() => onOpenChange(false)} disabled={create.isPending}>
              Cancel
            </Button>
            <Button onClick={() => create.mutate()} disabled={create.isPending}>
              {create.isPending && <Spinner />}
              Assign
            </Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}

// ---------- Page ----------

export default function JobsPage() {
  const { me } = useAuth();
  const qc = useQueryClient();
  const isAdmin = hasRole(me?.user.role, 'admin');
  const [tab, setTab] = React.useState<'templates' | 'assignments'>('templates');
  const [tplDialog, setTplDialog] = React.useState(false);
  const [editing, setEditing] = React.useState<Template | null>(null);
  const [assignDialog, setAssignDialog] = React.useState(false);
  const [deleteTpl, setDeleteTpl] = React.useState<Template | null>(null);
  const [deleteAs, setDeleteAs] = React.useState<Assignment | null>(null);

  const templates = useQuery({ queryKey: ['templates'], queryFn: () => api.templates() });
  const assignments = useQuery({ queryKey: ['assignments'], queryFn: () => api.assignments() });

  const removeTemplate = useMutation({
    mutationFn: (id: string) => api.deleteTemplate(id),
    onSuccess: () => {
      toast.success('Template deleted');
      void qc.invalidateQueries({ queryKey: ['templates'] });
      void qc.invalidateQueries({ queryKey: ['assignments'] });
    },
    onError: (e) => toast.error(errMessage(e, 'Failed to delete template')),
  });

  const toggleAssignment = useMutation({
    mutationFn: (a: Assignment) => api.updateAssignment(a.id, { enabled: !a.enabled }),
    onSuccess: (_, a) => {
      toast.success(a.enabled ? 'Assignment disabled' : 'Assignment enabled');
      void qc.invalidateQueries({ queryKey: ['assignments'] });
    },
    onError: (e) => toast.error(errMessage(e, 'Failed to update assignment')),
  });

  const promote = useMutation({
    mutationFn: (id: string) => api.promoteAssignment(id),
    onSuccess: () => {
      toast.success('Rollout promoted fleet-wide');
      void qc.invalidateQueries({ queryKey: ['assignments'] });
    },
    onError: (e) => toast.error(errMessage(e, 'Failed to promote assignment')),
  });

  const removeAssignment = useMutation({
    mutationFn: (id: string) => api.deleteAssignment(id),
    onSuccess: () => {
      toast.success('Assignment removed');
      void qc.invalidateQueries({ queryKey: ['assignments'] });
    },
    onError: (e) => toast.error(errMessage(e, 'Failed to remove assignment')),
  });

  const openNewTemplate = () => {
    setEditing(null);
    setTplDialog(true);
  };
  const openEditTemplate = (t: Template) => {
    setEditing(t);
    setTplDialog(true);
  };

  const templateList = templates.data?.templates ?? [];
  const assignmentList = assignments.data?.assignments ?? [];

  return (
    <>
      <PageHeader
        title="Jobs"
        description="Reusable Backuply templates and their assignments"
        actions={
          isAdmin ? (
            <>
              <Button variant="outline" onClick={() => setAssignDialog(true)}>
                <Rocket className="h-4 w-4" aria-hidden /> Assign template
              </Button>
              <Button onClick={openNewTemplate}>
                <Plus className="h-4 w-4" aria-hidden /> New template
              </Button>
            </>
          ) : (
            <Badge tone="muted">Read-only — admin role required to edit templates or assignments</Badge>
          )
        }
      />

      <div role="tablist" aria-label="Jobs sections" className="mb-4 flex gap-1 border-b border-border">
        {(
          [
            ['templates', `Templates (${templateList.length})`],
            ['assignments', `Assignments (${assignmentList.length})`],
          ] as const
        ).map(([key, label]) => (
          <button
            key={key}
            role="tab"
            type="button"
            aria-selected={tab === key}
            onClick={() => setTab(key)}
            className={
              tab === key
                ? '-mb-px border-b-2 border-primary px-3 py-2 text-sm font-medium text-foreground'
                : '-mb-px border-b-2 border-transparent px-3 py-2 text-sm text-muted-foreground hover:text-foreground'
            }
          >
            {label}
          </button>
        ))}
      </div>

      {tab === 'templates' ? (
        <Card>
          <CardHeader>
            <div>
              <CardTitle>Templates</CardTitle>
              <CardDescription>Job definitions applied to servers through assignments</CardDescription>
            </div>
          </CardHeader>
          <CardContent className="p-0">
            {templates.isLoading ? (
              <LoadingBlock label="Loading templates" />
            ) : templates.isError ? (
              <div className="p-4">
                <ErrorState
                  message={templates.error instanceof Error ? templates.error.message : 'Failed to load templates'}
                  onRetry={() => void templates.refetch()}
                />
              </div>
            ) : templateList.length === 0 ? (
              <EmptyState
                title="No templates yet"
                description={isAdmin ? 'Create a template to describe a Backuply job.' : 'An admin can create templates.'}
                action={
                  isAdmin ? (
                    <Button size="sm" onClick={openNewTemplate}>
                      <Plus className="h-4 w-4" aria-hidden /> New template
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
                      <th className="px-3 py-2.5 font-medium">Scope</th>
                      <th className="px-3 py-2.5 font-medium">Description</th>
                      <th className="px-3 py-2.5 font-medium">Schedule</th>
                      <th className="px-3 py-2.5 font-medium">Methods / types</th>
                      {isAdmin && <th className="px-3 py-2.5 text-right font-medium">Actions</th>}
                    </tr>
                  </thead>
                  <tbody>
                    {templateList.map((t) => (
                      <tr key={t.id} className="border-b border-border last:border-0 hover:bg-surface-muted/50">
                        <td className="px-4 py-2.5">
                          <p className="font-medium">{t.name}</p>
                          <p className="whitespace-nowrap text-[11px] text-muted-foreground">Updated {fmtDate(t.updated_at)}</p>
                        </td>
                        <td className="px-3 py-2.5">
                          {t.client_id ? (
                            <Badge tone="info">{t.client_name || 'Client'}</Badge>
                          ) : (
                            <Badge tone="muted">Global</Badge>
                          )}
                        </td>
                        <td className="max-w-[260px] px-3 py-2.5 text-muted-foreground">
                          <span className="line-clamp-2" title={t.description || undefined}>
                            {t.description || '—'}
                          </span>
                        </td>
                        <td className="px-3 py-2.5" title={String(t.spec?.cron ?? '')}>
                          {scheduleSummary(t)}
                        </td>
                        <td className="px-3 py-2.5">{methodsSummary(t)}</td>
                        {isAdmin && (
                          <td className="px-3 py-2.5">
                            <div className="flex justify-end gap-1.5">
                              <Button variant="ghost" size="sm" onClick={() => openEditTemplate(t)}>
                                <Pencil className="h-3.5 w-3.5" aria-hidden /> Edit
                              </Button>
                              <Button variant="destructive" size="sm" onClick={() => setDeleteTpl(t)}>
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
      ) : (
        <Card>
          <CardHeader>
            <div>
              <CardTitle>Assignments</CardTitle>
              <CardDescription>Which template applies to which group or server</CardDescription>
            </div>
          </CardHeader>
          <CardContent className="p-0">
            {assignments.isLoading ? (
              <LoadingBlock label="Loading assignments" />
            ) : assignments.isError ? (
              <div className="p-4">
                <ErrorState
                  message={assignments.error instanceof Error ? assignments.error.message : 'Failed to load assignments'}
                  onRetry={() => void assignments.refetch()}
                />
              </div>
            ) : assignmentList.length === 0 ? (
              <EmptyState
                title="No assignments yet"
                description={isAdmin ? 'Assign a template to a group or server.' : 'An admin can assign templates.'}
                action={
                  isAdmin ? (
                    <Button size="sm" onClick={() => setAssignDialog(true)}>
                      <Rocket className="h-4 w-4" aria-hidden /> Assign template
                    </Button>
                  ) : undefined
                }
              />
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-sm">
                  <thead>
                    <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                      <th className="px-4 py-2.5 font-medium">Template</th>
                      <th className="px-3 py-2.5 font-medium">Target</th>
                      <th className="px-3 py-2.5 font-medium">Canary</th>
                      <th className="px-3 py-2.5 font-medium">State</th>
                      {isAdmin && <th className="px-3 py-2.5 text-right font-medium">Actions</th>}
                    </tr>
                  </thead>
                  <tbody>
                    {assignmentList.map((a) => {
                      const st = assignmentState(a);
                      return (
                        <tr key={a.id} className="border-b border-border last:border-0 hover:bg-surface-muted/50">
                          <td className="px-4 py-2.5">
                            <p className="font-medium">{a.template_name}</p>
                            <p className="font-mono text-[10px] text-muted-foreground">{a.id}</p>
                          </td>
                          <td className="px-3 py-2.5">
                            {a.server_id ? (
                              <span>
                                Server: <span className="font-medium">{a.server_name || a.server_id}</span>
                              </span>
                            ) : (
                              <span>
                                Group: <span className="font-medium">{a.group_name || a.group_id}</span>
                              </span>
                            )}
                          </td>
                          <td className="px-3 py-2.5 text-muted-foreground">{a.canary_name || '—'}</td>
                          <td className="px-3 py-2.5">
                            <Badge tone={st.tone}>{st.label}</Badge>
                          </td>
                          {isAdmin && (
                            <td className="px-3 py-2.5">
                              <div className="flex flex-wrap justify-end gap-1.5">
                                {a.rollout_canary && !a.promoted && (
                                  <Button
                                    variant="outline"
                                    size="sm"
                                    disabled={promote.isPending || !a.enabled}
                                    onClick={() => promote.mutate(a.id)}
                                  >
                                    <Rocket className="h-3.5 w-3.5" aria-hidden /> Promote fleet-wide
                                  </Button>
                                )}
                                <Button
                                  variant="outline"
                                  size="sm"
                                  disabled={toggleAssignment.isPending}
                                  onClick={() => toggleAssignment.mutate(a)}
                                >
                                  {a.enabled ? 'Disable' : 'Enable'}
                                </Button>
                                <Button variant="destructive" size="sm" onClick={() => setDeleteAs(a)}>
                                  Remove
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
      )}

      <TemplateDialog open={tplDialog} onOpenChange={setTplDialog} editing={editing} />
      <AssignDialog open={assignDialog} onOpenChange={setAssignDialog} />

      <ConfirmActionDialog
        open={deleteTpl !== null}
        onOpenChange={(v) => {
          if (!v) setDeleteTpl(null);
        }}
        title="Delete template"
        description={
          <p>
            Delete template <strong>{deleteTpl?.name}</strong>? Assignments that use this template are removed too.
          </p>
        }
        confirmLabel="Delete template"
        requireText={deleteTpl?.name}
        onConfirm={async () => {
          if (deleteTpl) await removeTemplate.mutateAsync(deleteTpl.id);
        }}
      />

      <ConfirmActionDialog
        open={deleteAs !== null}
        onOpenChange={(v) => {
          if (!v) setDeleteAs(null);
        }}
        title="Remove assignment"
        description={
          <p>
            Remove assignment of <strong>{deleteAs?.template_name}</strong> from{' '}
            <strong>{deleteAs?.server_id ? deleteAs.server_name : deleteAs?.group_name}</strong>?
          </p>
        }
        confirmLabel="Remove assignment"
        onConfirm={async () => {
          if (deleteAs) await removeAssignment.mutateAsync(deleteAs.id);
        }}
      />
    </>
  );
}
