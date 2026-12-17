'use client';

import * as React from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { api, ApiError } from '@/lib/api';
import type { ActualJob, Server } from '@/lib/types';
import { Button } from './ui/button';
import { Dialog, DialogContent } from './ui/dialog';
import { Input, Label, Select } from './ui/input';
import { Notice } from './ui/feedback';

export type JobDialogMode = 'create' | 'edit' | 'clone';

type FormState = {
  name: string;
  method: string;
  type: string;
  dest: string;
  path: string;
  usersMode: 'all' | 'selected';
  usersText: string;
  schedule: string;
  minute: string;
  hour: string;
  weekday: string;
  day: string;
  cron: string;
  rotation: string;
  retries: string;
  exclude: string;
  accountFilter: string;
  enabled: boolean;
};

const BLANK: FormState = {
  name: '',
  method: 'compressed',
  type: 'full',
  dest: '-1',
  path: '/backup',
  usersMode: 'all',
  usersText: '',
  schedule: 'weekly',
  minute: '0',
  hour: '0',
  weekday: '0',
  day: '1',
  cron: '',
  rotation: '2',
  retries: '3',
  exclude: '',
  accountFilter: '',
  enabled: true,
};

function specStr(spec: Record<string, unknown>, ...keys: string[]): string {
  for (const k of keys) {
    const v = spec[k];
    if (v === undefined || v === null) continue;
    if (typeof v === 'string' || typeof v === 'number') {
      const s = String(v).trim();
      if (s) return s;
    }
  }
  return '';
}

function formFromJob(job: ActualJob | undefined, mode: JobDialogMode): FormState {
  if (!job || mode === 'create') return { ...BLANK };
  const spec = job.spec ?? {};
  let users = specStr(spec, 'users', 'selected_users');
  if (typeof spec.selected_users !== 'string' && Array.isArray(spec.selected_users)) {
    users = (spec.selected_users as unknown[]).map(String).join(',');
  }
  const cron = specStr(spec, 'cron');
  const name = mode === 'clone' ? `${job.name} copy`.slice(0, 128) : job.name;
  return {
    name,
    method: specStr(spec, 'backup_method') || 'compressed',
    type: specStr(spec, 'backup_type', 'type') || 'full',
    dest: specStr(spec, 'backup_server') || '-1',
    path: specStr(spec, 'backup_path', 'local_path', 'local_backup_path') || '/backup',
    usersMode: users && users !== 'all' ? 'selected' : 'all',
    usersText: users && users !== 'all' ? users : '',
    schedule: cron ? 'custom' : specStr(spec, 'schedule') || 'weekly',
    minute: specStr(spec, 'minute') || '0',
    hour: specStr(spec, 'hour') || '0',
    weekday: specStr(spec, 'weekday') || '0',
    day: specStr(spec, 'day') || '1',
    cron,
    rotation: specStr(spec, 'rotation_limit', 'auto_backup_limit') || '2',
    retries: specStr(spec, 'max_retries', 'retry_limit') || '3',
    exclude: specStr(spec, 'exclude_paths', 'exclude_files'),
    accountFilter: specStr(spec, 'account_filter', 'account_filters'),
    enabled: job.enabled !== false,
  };
}

export function JobDialog({
  open,
  onOpenChange,
  server,
  job,
  mode = 'create',
}: {
  open: boolean;
  onOpenChange: (v: boolean) => void;
  server: Server;
  job?: ActualJob;
  mode?: JobDialogMode;
}) {
  const qc = useQueryClient();
  const [form, setForm] = React.useState<FormState>(BLANK);
  const [error, setError] = React.useState('');

  React.useEffect(() => {
    if (open) {
      setForm(formFromJob(job, mode));
      setError('');
    }
  }, [open, job, mode]);

  const set = <K extends keyof FormState>(k: K, v: FormState[K]) => setForm((f) => ({ ...f, [k]: v }));

  const save = useMutation({
    mutationFn: (spec: Record<string, unknown>) => api.createCommand(server.id, { type: 'save_job', spec }),
    onSuccess: () => {
      toast.success(`Queued save_job for ${server.name} — the job list updates after the agent runs it.`);
      void qc.invalidateQueries({ queryKey: ['server', server.id] });
      void qc.invalidateQueries({ queryKey: ['commands'] });
      onOpenChange(false);
    },
    onError: (e) => setError(e instanceof ApiError ? e.message : 'Could not queue save_job'),
  });

  const submit = () => {
    setError('');
    const name = form.name.trim();
    if (!name) return setError('Job name is required');
    if (!/^[A-Za-z0-9][A-Za-z0-9 _().-]{0,127}$/.test(name)) {
      return setError('Job name may use letters, digits, spaces, _ - . ( ) only (max 128, no leading symbol)');
    }
    if (!form.path.trim().startsWith('/')) return setError('Backup path must start with /');
    if (form.usersMode === 'selected' && !form.usersText.trim()) return setError('Enter at least one username or choose All accounts');
    const spec: Record<string, unknown> = {
      job_name: name,
      backup_method: form.method,
      backup_type: form.type,
      backup_server: form.dest,
      backup_path: form.path.trim(),
      users: form.usersMode === 'all' ? 'all' : form.usersText.trim(),
      enabled: form.enabled,
    };
    if (form.schedule === 'custom') {
      if (form.cron.trim().split(/\s+/).length !== 5) return setError('Custom cron must have 5 fields (minute hour day month weekday)');
      spec.schedule = 'custom';
      spec.cron = form.cron.trim();
    } else {
      spec.schedule = form.schedule;
      spec.minute = form.minute.trim() || '0';
      spec.hour = form.schedule === 'hourly' ? '*' : form.hour.trim() || '0';
      spec.weekday = form.schedule === 'weekly' ? form.weekday.trim() || '0' : '*';
      spec.day = form.schedule === 'monthly' ? form.day.trim() || '1' : '*';
      spec.month = '*';
    }
    for (const [key, label, max] of [
      ['rotation', 'Rotation limit', 365],
      ['retries', 'Retries', 100],
    ] as const) {
      const raw = form[key].trim();
      if (!raw) continue;
      if (!/^\d+$/.test(raw)) return setError(`${label} must be a whole number`);
      const n = Number(raw);
      if (n > max) return setError(`${label} must be 0..${max}`);
      spec[key === 'rotation' ? 'rotation_limit' : 'max_retries'] = n;
    }
    if (form.exclude.trim()) spec.exclude_paths = form.exclude.trim();
    if (form.accountFilter.trim()) spec.account_filter = form.accountFilter.trim();
    save.mutate(spec);
  };

  const offline = !server.last_seen_at;
  const editName = mode === 'edit';

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        title={mode === 'edit' ? 'Edit job' : mode === 'clone' ? 'Clone job' : 'New job'}
        description={`Saved through backuply --api act=add_backup on ${server.name}.`}
      >
        <div className="space-y-3">
          {error && <Notice tone="err">{error}</Notice>}
          {offline && <Notice tone="warn">Server is offline — saved jobs will not apply until the agent reports again.</Notice>}
          {editName && (
            <Notice tone="info">
              The job name is fixed here. Backuply edits by name; to rename, clone the job and delete the old one.
            </Notice>
          )}
          <div className="grid gap-3 sm:grid-cols-2">
            <div>
              <Label htmlFor="job-name">Job name</Label>
              <Input
                id="job-name"
                value={form.name}
                onChange={(e) => set('name', e.target.value)}
                readOnly={editName}
                placeholder="Nightly full"
              />
            </div>
            <div>
              <Label htmlFor="job-dest">Destination</Label>
              <Select id="job-dest" value={form.dest} onChange={(e) => set('dest', e.target.value)}>
                <option value="-1">Local — /backup</option>
                {server.destinations.map((d) => (
                  <option key={d.id} value={d.id}>
                    {d.name} ({d.type ?? 'remote'}{d.location ? ` — ${d.location}` : ''})
                  </option>
                ))}
              </Select>
            </div>
            <div>
              <Label htmlFor="job-path">Backup path</Label>
              <Input id="job-path" value={form.path} onChange={(e) => set('path', e.target.value)} placeholder="/backup" />
            </div>
            <div>
              <Label htmlFor="job-type">What to back up</Label>
              <Select id="job-type" value={form.type} onChange={(e) => set('type', e.target.value)}>
                <option value="full">Full account</option>
                <option value="home">Home directory</option>
                <option value="data">Data / databases</option>
                <option value="mail">Mail</option>
              </Select>
            </div>
            <div>
              <Label htmlFor="job-method">Method</Label>
              <Select id="job-method" value={form.method} onChange={(e) => set('method', e.target.value)}>
                <option value="compressed">Compressed (tar.gz)</option>
                <option value="incremental">Incremental</option>
              </Select>
            </div>
            <div>
              <Label htmlFor="job-users">Users</Label>
              <Select
                id="job-users"
                value={form.usersMode}
                onChange={(e) => set('usersMode', e.target.value as FormState['usersMode'])}
              >
                <option value="all">All accounts</option>
                <option value="selected">Selected accounts…</option>
              </Select>
            </div>
            {form.usersMode === 'selected' && (
              <div className="sm:col-span-2">
                <Label htmlFor="job-users-list">Usernames (comma-separated)</Label>
                <Input
                  id="job-users-list"
                  value={form.usersText}
                  onChange={(e) => set('usersText', e.target.value)}
                  placeholder="betatestgdev, otheruser"
                />
                <Notice tone="warn" className="mt-2">
                  Backuply 1.3.8 ignores per-user selection for scheduled jobs. Choosing specific accounts will make this
                  command fail with an explanation. Use Users → Backup now for a single account, or an Account Filter.
                </Notice>
              </div>
            )}
            <div>
              <Label htmlFor="job-schedule">Schedule</Label>
              <Select id="job-schedule" value={form.schedule} onChange={(e) => set('schedule', e.target.value)}>
                <option value="hourly">Hourly</option>
                <option value="daily">Daily</option>
                <option value="weekly">Weekly</option>
                <option value="monthly">Monthly</option>
                <option value="custom">Custom cron…</option>
              </Select>
            </div>
            {form.schedule === 'custom' ? (
              <div>
                <Label htmlFor="job-cron">Cron (minute hour day month weekday)</Label>
                <Input id="job-cron" value={form.cron} onChange={(e) => set('cron', e.target.value)} placeholder="0 2 * * *" />
              </div>
            ) : (
              <>
                <div>
                  <Label htmlFor="job-hour">Hour (0–23)</Label>
                  <Input id="job-hour" value={form.hour} onChange={(e) => set('hour', e.target.value)} disabled={form.schedule === 'hourly'} />
                </div>
                <div>
                  <Label htmlFor="job-minute">Minute (0–59)</Label>
                  <Input id="job-minute" value={form.minute} onChange={(e) => set('minute', e.target.value)} />
                </div>
                {form.schedule === 'weekly' && (
                  <div>
                    <Label htmlFor="job-weekday">Day of week (0 = Sunday)</Label>
                    <Input id="job-weekday" value={form.weekday} onChange={(e) => set('weekday', e.target.value)} />
                  </div>
                )}
                {form.schedule === 'monthly' && (
                  <div>
                    <Label htmlFor="job-day">Day of month (1–31)</Label>
                    <Input id="job-day" value={form.day} onChange={(e) => set('day', e.target.value)} />
                  </div>
                )}
              </>
            )}
            <div>
              <Label htmlFor="job-rotation">Keep this many backups</Label>
              <Input id="job-rotation" value={form.rotation} onChange={(e) => set('rotation', e.target.value)} placeholder="2" />
            </div>
            <div>
              <Label htmlFor="job-retries">Retries</Label>
              <Input id="job-retries" value={form.retries} onChange={(e) => set('retries', e.target.value)} placeholder="3" />
            </div>
            <div className="sm:col-span-2">
              <Label htmlFor="job-exclude">Exclude paths (comma-separated, optional)</Label>
              <Input id="job-exclude" value={form.exclude} onChange={(e) => set('exclude', e.target.value)} placeholder="/public_html/cache" />
            </div>
            <div className="sm:col-span-2">
              <Label htmlFor="job-filter">Account filter (optional)</Label>
              <Input id="job-filter" value={form.accountFilter} onChange={(e) => set('accountFilter', e.target.value)} placeholder="filter name" />
            </div>
          </div>
          <label className="flex items-center gap-2 text-sm">
            <input type="checkbox" checked={form.enabled} onChange={(e) => set('enabled', e.target.checked)} />
            Enabled
          </label>
          <div className="flex justify-end gap-2 pt-1">
            <Button variant="outline" onClick={() => onOpenChange(false)}>
              Cancel
            </Button>
            <Button onClick={submit} disabled={save.isPending || offline}>
              {save.isPending ? 'Queuing…' : 'Queue job save'}
            </Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}
