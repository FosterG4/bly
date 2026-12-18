'use client';

import * as React from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { api, ApiError } from '@/lib/api';
import type { CommandInput } from '@/lib/types';
import { useAuth } from './auth-provider';
import { Button } from './ui/button';
import { Dialog, DialogContent } from './ui/dialog';
import { Input, Label, Select } from './ui/input';
import { Notice } from './ui/feedback';

const DESTRUCTIVE = new Set(['update', 'apply_template', 'delete_job', 'restore', 'restart_service', 'delete_destination']);
const RESTARTABLE = ['httpd', 'apache2', 'nginx', 'lsws', 'mysqld', 'mariadb', 'postgresql', 'dovecot', 'exim', 'postfix', 'crond', 'cron', 'named', 'pure-ftpd', 'proftpd'];

const COMMAND_LABELS: Record<string, string> = {
  backup_now: 'Backup now',
  restore_check: 'Restore check (verify newest archive)',
  restore: 'Restore backup (destructive)',
  download_backup: 'Download backup',
  test_destination: 'Test backup server connection',
  delete_destination: 'Delete backup server (destructive)',
  add_destination: 'Add backup server (use the Destinations card form)',
  oauth_start: 'Connect cloud destination (use Add backup server dialog)',
  collect_state: 'Collect state',
  refresh_license: 'Refresh license',
  enable_job: 'Enable job',
  disable_job: 'Disable job',
  apply_template: 'Apply template',
  delete_job: 'Delete job (destructive)',
  run_job: 'Run job now',
  settings_update: 'Update settings',
  update: 'Update Backuply (destructive)',
  save_job: 'Save job (use the Jobs tab New / Edit / Clone form)',
  restart_service: 'Restart service (destructive, admin allowlist)',
  service_logs: 'Read last 50 service log lines (read-only)',
};

export function CommandDialog({
  open,
  onOpenChange,
  serverId,
  serverName,
  defaultType,
  defaultUser,
  defaultFilename,
  defaultJobName,
  defaultDestinationId,
}: {
  open: boolean;
  onOpenChange: (v: boolean) => void;
  serverId: string;
  serverName: string;
  defaultType?: string;
  defaultUser?: string;
  defaultFilename?: string;
  defaultJobName?: string;
  defaultDestinationId?: string;
}) {
  const { me } = useAuth();
  const qc = useQueryClient();
  const role = me?.user.role ?? 'viewer';
  const available = React.useMemo(
    () => (role === 'admin' ? me?.command_types ?? [] : role === 'operator' ? me?.operator_commands ?? [] : []),
    [role, me],
  );
  const [type, setType] = React.useState(defaultType && available.includes(defaultType) ? defaultType : available[0] ?? 'backup_now');
  const [user, setUser] = React.useState(defaultUser ?? '');
  const [filename, setFilename] = React.useState(defaultFilename ?? '');
  const [jobName, setJobName] = React.useState(defaultJobName ?? '');
  const [destId, setDestId] = React.useState(defaultDestinationId ?? '');
  const [service, setService] = React.useState('httpd');
  const [templateId, setTemplateId] = React.useState('');
  const [softEmail, setSoftEmail] = React.useState('');
  const [backupPath, setBackupPath] = React.useState('');
  const [error, setError] = React.useState('');

  React.useEffect(() => {
    if (open) {
      setType(defaultType && available.includes(defaultType) ? defaultType : available[0] ?? 'backup_now');
      setUser(defaultUser ?? '');
      setFilename(defaultFilename ?? '');
      setJobName(defaultJobName ?? '');
      setDestId(defaultDestinationId ?? '');
      setError('');
    }
  }, [open, defaultType, defaultUser, defaultFilename, defaultJobName, defaultDestinationId, available]);

  const templates = useQuery({ queryKey: ['templates'], queryFn: () => api.templates(), enabled: open && type === 'apply_template' });

  const create = useMutation({
    mutationFn: (input: CommandInput) => api.createCommand(serverId, input),
    onSuccess: (res) => {
      const c = res.command;
      const msg =
        c.status === 'awaiting_confirm'
          ? `Queued "${COMMAND_LABELS[c.type] ?? c.type}" — confirm it on the Commands page or in the Commands tab.`
          : `Queued "${COMMAND_LABELS[c.type] ?? c.type}" for ${serverName}.`;
      toast.success(msg);
      void qc.invalidateQueries({ queryKey: ['server', serverId] });
      void qc.invalidateQueries({ queryKey: ['commands'] });
      onOpenChange(false);
    },
    onError: (e) => setError(e instanceof ApiError ? e.message : 'Failed to queue command'),
  });

  const submit = () => {
    setError('');
    if (type === 'add_destination') return setError('Use the Add backup server button on the Inventory tab.');
    if (type === 'oauth_start') return setError('Use Add backup server on the Inventory tab and choose Google Drive / Dropbox / OneDrive.');
    if (type === 'save_job') return setError('Use the Jobs tab → New job / Edit / Clone.');
    const input: CommandInput = { type };
    if (type === 'backup_now' || type === 'restore_check' || type === 'restore' || type === 'download_backup') {
      if (!user.trim()) return setError('User is required');
      input.user = user.trim();
      if (type === 'download_backup') {
        if (!filename.trim()) return setError('Archive filename is required');
        input.filename = filename.trim();
      } else if ((type === 'restore_check' || type === 'restore') && filename.trim()) input.filename = filename.trim();
    } else if (type === 'enable_job' || type === 'disable_job' || type === 'delete_job' || type === 'run_job') {
      if (!jobName.trim()) return setError('Job name is required');
      input.job_name = jobName.trim();
    } else if (type === 'apply_template') {
      if (!templateId) return setError('Template is required');
      input.template_id = templateId;
    } else if (type === 'restart_service' || type === 'service_logs') {
      if (!RESTARTABLE.includes(service)) return setError('Choose an allowlisted service');
      input.service = service;
    } else if (type === 'test_destination' || type === 'delete_destination') {
      if (!/^[1-9][0-9]{0,9}$/.test(destId.trim())) return setError('Destination ID must be a positive integer');
      input.destination_id = destId.trim();
    } else if (type === 'settings_update') {
      if (!softEmail.trim()) return setError('Admin email is required');
      input.soft_email = softEmail.trim();
      input.backup_data_path = backupPath.trim();
    }
    create.mutate(input);
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title="Queue a command" description={`Signed with the hub key and executed by the agent on ${serverName}.`}>
        {available.length === 0 ? (
          <Notice tone="warn">Your role ({role}) cannot run commands.</Notice>
        ) : (
          <div className="space-y-3">
            {error && <Notice tone="err">{error}</Notice>}
            {type === 'add_destination' && (
              <Notice tone="info">Use the <strong>Add backup server</strong> button on the Inventory tab (Destinations card) — it has the protocol, host, port, credentials and path fields.</Notice>
            )}
            {type === 'save_job' && (
              <Notice tone="info">Use the <strong>Jobs</strong> tab → <strong>New job</strong> / <strong>Edit</strong> / <strong>Clone</strong> — the job form carries the full validated job spec.</Notice>
            )}
            {(type === 'restart_service' || type === 'service_logs') && (
              <div>
                <Label htmlFor="cmd-svc">Service</Label>
                <Select id="cmd-svc" value={service} onChange={(e) => setService(e.target.value)}>
                  {RESTARTABLE.map((svc) => (
                    <option key={svc} value={svc}>{svc}</option>
                  ))}
                </Select>
                <p className="mt-1 text-[11px] text-muted-foreground">
                  {type === 'restart_service'
                    ? 'Admin-only allowlist. Restart is queued as awaiting confirm, run with systemctl restart <service> and audited.'
                    : 'Read-only: runs journalctl -u <service> -n 50 on the server. No changes are made.'}
                </p>
              </div>
            )}
            <div>
              <Label htmlFor="cmd-type">Command</Label>
              <Select id="cmd-type" value={type} onChange={(e) => setType(e.target.value)}>
                {available.map((t) => (
                  <option key={t} value={t}>{COMMAND_LABELS[t] ?? t}</option>
                ))}
              </Select>
            </div>
            {(type === 'backup_now' || type === 'restore_check' || type === 'restore' || type === 'download_backup') && (
              <>
                <div>
                  <Label htmlFor="cmd-user">Panel username</Label>
                  <Input id="cmd-user" value={user} onChange={(e) => setUser(e.target.value)} placeholder="sample1" />
                </div>
                {(type === 'restore_check' || type === 'restore' || type === 'download_backup') && (
                  <div>
                    <Label htmlFor="cmd-file">
                      {type === 'download_backup'
                        ? 'Archive filename'
                        : type === 'restore'
                          ? 'Archive filename (optional — blank restores newest)'
                          : 'Archive filename (optional — blank checks newest)'}
                    </Label>
                    <Input id="cmd-file" value={filename} onChange={(e) => setFilename(e.target.value)} placeholder="user_backup_full_....tar.gz" />
                  </div>
                )}
              </>
            )}
            {(type === 'enable_job' || type === 'disable_job' || type === 'delete_job' || type === 'run_job') && (
              <div>
                <Label htmlFor="cmd-job">Job name</Label>
                <Input id="cmd-job" value={jobName} onChange={(e) => setJobName(e.target.value)} placeholder="daily-full" />
              </div>
            )}
            {type === 'apply_template' && (
              <div>
                <Label htmlFor="cmd-tpl">Template</Label>
                <Select id="cmd-tpl" value={templateId} onChange={(e) => setTemplateId(e.target.value)}>
                  <option value="">— select template —</option>
                  {(templates.data?.templates ?? []).map((t) => (
                    <option key={t.id} value={t.id}>{t.name}</option>
                  ))}
                </Select>
              </div>
            )}
            {(type === 'test_destination' || type === 'delete_destination') && (
              <div>
                <Label htmlFor="cmd-dest">Backup server ID</Label>
                <Input id="cmd-dest" value={destId} onChange={(e) => setDestId(e.target.value)} placeholder="2" />
                <p className="mt-1 text-[11px] text-muted-foreground">
                  Remote destination id from the Destinations card (local is -1). Deletion asks for confirmation and removes backups stored on that destination.
                </p>
              </div>
            )}
            {type === 'settings_update' && (
              <div className="grid gap-3 sm:grid-cols-2">
                <div>
                  <Label htmlFor="cmd-email">Admin email</Label>
                  <Input id="cmd-email" type="email" value={softEmail} onChange={(e) => setSoftEmail(e.target.value)} placeholder="admin@example.com" />
                </div>
                <div>
                  <Label htmlFor="cmd-path">Backup data path (optional)</Label>
                  <Input id="cmd-path" value={backupPath} onChange={(e) => setBackupPath(e.target.value)} placeholder="/backup" />
                </div>
              </div>
            )}
            {DESTRUCTIVE.has(type) && (
              <Notice tone="warn">
                This command is destructive. It will be created as <strong>awaiting confirmation</strong> and will not run until a separate Confirm request is made.
              </Notice>
            )}
            <div className="flex justify-end gap-2 pt-1">
              <Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
              <Button onClick={submit} disabled={create.isPending}>Queue command</Button>
            </div>
          </div>
        )}
      </DialogContent>
    </Dialog>
  );
}
