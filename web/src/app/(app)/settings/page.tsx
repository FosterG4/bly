'use client';

import * as React from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useForm } from 'react-hook-form';
import { zodResolver } from '@hookform/resolvers/zod';
import { z } from 'zod';
import { useTheme } from 'next-themes';
import { KeyRound, Monitor, Moon, Plus, RefreshCw, Sun, Trash2, UserPlus } from 'lucide-react';
import { toast } from 'sonner';
import { api, ApiError } from '@/lib/api';
import type { Role, User } from '@/lib/types';
import { useAuth } from '@/components/auth-provider';
import { PageHeader } from '@/components/page-header';
import { ConfirmActionDialog } from '@/components/server-actions';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Dialog, DialogContent } from '@/components/ui/dialog';
import { Input, Label, Select } from '@/components/ui/input';
import { EmptyState, ErrorState, LoadingBlock, Notice, Spinner } from '@/components/ui/feedback';

const ROLES: Role[] = ['viewer', 'operator', 'admin'];

function errMessage(err: unknown, fallback: string): string {
  if (err instanceof ApiError) {
    if (err.fields && Object.keys(err.fields).length) {
      return `${err.message} (${Object.entries(err.fields).map(([k, v]) => `${k}: ${v}`).join('; ')})`;
    }
    return err.message;
  }
  return err instanceof Error ? err.message : fallback;
}

// ---------- Account ----------

const passwordSchema = z
  .object({
    current_password: z.string().min(1, 'Current password is required'),
    new_password: z.string().min(12, 'New password must be at least 12 characters'),
    confirm_password: z.string().min(1, 'Confirm the new password'),
  })
  .superRefine((v, ctx) => {
    if (v.new_password !== v.confirm_password) {
      ctx.addIssue({ code: 'custom', path: ['confirm_password'], message: 'Passwords do not match' });
    }
  });
type PasswordValues = z.infer<typeof passwordSchema>;

function ThemeSelector() {
  const { theme, setTheme } = useTheme();
  const [mounted, setMounted] = React.useState(false);
  React.useEffect(() => setMounted(true), []);
  const current = mounted ? (theme ?? 'system') : '';
  const options = [
    { value: 'light', label: 'Light', icon: Sun },
    { value: 'dark', label: 'Dark', icon: Moon },
    { value: 'system', label: 'System', icon: Monitor },
  ] as const;
  return (
    <div>
      <p className="mb-1.5 text-xs font-medium text-muted-foreground">Theme</p>
      <div role="group" aria-label="Theme" className="inline-flex rounded-[8px] border border-border bg-background p-0.5">
        {options.map((o) => {
          const Icon = o.icon;
          const active = current === o.value;
          return (
            <Button
              key={o.value}
              type="button"
              variant={active ? 'default' : 'ghost'}
              size="sm"
              aria-pressed={active}
              onClick={() => setTheme(o.value)}
            >
              <Icon className="h-3.5 w-3.5" aria-hidden /> {o.label}
            </Button>
          );
        })}
      </div>
    </div>
  );
}

function ChangePasswordCard() {
  const [serverError, setServerError] = React.useState('');
  const {
    register,
    handleSubmit,
    reset,
    formState: { errors },
  } = useForm<PasswordValues>({
    resolver: zodResolver(passwordSchema),
    defaultValues: { current_password: '', new_password: '', confirm_password: '' },
  });

  const change = useMutation({
    mutationFn: (v: PasswordValues) => api.changeOwnPassword(v.current_password, v.new_password),
    onSuccess: () => {
      toast.success('Password changed. Other sessions were signed out.');
      reset({ current_password: '', new_password: '', confirm_password: '' });
      setServerError('');
    },
    onError: (e) => setServerError(errMessage(e, 'Failed to change password')),
  });

  return (
    <Card>
      <CardHeader>
        <div>
          <CardTitle>Change password</CardTitle>
          <CardDescription>
            Your current session stays signed in. All other sessions for your account are revoked immediately.
          </CardDescription>
        </div>
        <KeyRound className="h-4 w-4 text-muted-foreground" aria-hidden />
      </CardHeader>
      <CardContent>
        {serverError && (
          <Notice tone="err" className="mb-3">
            {serverError}
          </Notice>
        )}
        <form onSubmit={handleSubmit((v) => change.mutate(v))} noValidate className="max-w-md space-y-3">
          <div>
            <Label htmlFor="pw-current">Current password</Label>
            <Input id="pw-current" type="password" autoComplete="current-password" {...register('current_password')} />
            {errors.current_password && <p className="mt-1 text-xs text-danger">{errors.current_password.message}</p>}
          </div>
          <div>
            <Label htmlFor="pw-new">New password (minimum 12 characters)</Label>
            <Input id="pw-new" type="password" autoComplete="new-password" {...register('new_password')} />
            {errors.new_password && <p className="mt-1 text-xs text-danger">{errors.new_password.message}</p>}
          </div>
          <div>
            <Label htmlFor="pw-confirm">Confirm new password</Label>
            <Input id="pw-confirm" type="password" autoComplete="new-password" {...register('confirm_password')} />
            {errors.confirm_password && <p className="mt-1 text-xs text-danger">{errors.confirm_password.message}</p>}
          </div>
          <div>
            <Button type="submit" disabled={change.isPending}>
              {change.isPending && <Spinner />}
              Change password
            </Button>
          </div>
        </form>
      </CardContent>
    </Card>
  );
}

function TotpCard() {
  const { me } = useAuth();
  const qc = useQueryClient();
  const isAdmin = me?.user.role === 'admin';
  const status = useQuery({ queryKey: ['totp-status'], queryFn: () => api.totpStatus(), enabled: isAdmin });
  const [setupData, setSetupData] = React.useState<{ secret: string; otpauth_url: string } | null>(null);
  const [code, setCode] = React.useState('');
  const [recovery, setRecovery] = React.useState<string[]>([]);
  const [pw, setPw] = React.useState('');
  const [disableCode, setDisableCode] = React.useState('');
  const [err, setErr] = React.useState('');
  const setup = useMutation({
    mutationFn: () => api.totpSetup(),
    onSuccess: (d) => {
      setSetupData({ secret: d.secret, otpauth_url: d.otpauth_url });
      setErr('');
      setRecovery([]);
    },
    onError: (e) => setErr(errMessage(e, 'Could not start two-factor setup')),
  });
  const enable = useMutation({
    mutationFn: () => api.totpEnable(code.trim()),
    onSuccess: (d) => {
      setRecovery(d.recovery_codes);
      setSetupData(null);
      setCode('');
      setErr('');
      void qc.invalidateQueries({ queryKey: ['totp-status'] });
      toast.success('Two-factor authentication enabled. Save the recovery codes now.');
    },
    onError: (e) => setErr(errMessage(e, 'Could not enable two-factor authentication')),
  });
  const disable = useMutation({
    mutationFn: () => api.totpDisable({ password: pw, code: disableCode.trim() }),
    onSuccess: () => {
      setPw('');
      setDisableCode('');
      setErr('');
      setRecovery([]);
      void qc.invalidateQueries({ queryKey: ['totp-status'] });
      toast.success('Two-factor authentication disabled');
    },
    onError: (e) => setErr(errMessage(e, 'Could not disable two-factor authentication')),
  });
  if (!isAdmin) return null;
  const enabled = status.data?.totp_enabled ?? false;
  return (
    <Card>
      <CardHeader>
        <div>
          <CardTitle>Two-factor authentication (TOTP)</CardTitle>
          <CardDescription>
            Admin accounts can require a 6-digit authenticator code at sign-in. Recovery codes are shown once.
          </CardDescription>
        </div>
        <KeyRound className="h-4 w-4 text-muted-foreground" aria-hidden />
      </CardHeader>
      <CardContent className="space-y-3">
        {err && <Notice tone="err">{err}</Notice>}
        {recovery.length > 0 && (
          <Notice tone="warn">
            <strong>Save these recovery codes now — they are shown only once.</strong>
            <div className="mt-2 grid grid-cols-2 gap-1 font-mono text-xs sm:grid-cols-4">
              {recovery.map((c) => (
                <span key={c}>{c}</span>
              ))}
            </div>
          </Notice>
        )}
        {status.isLoading && <LoadingBlock label="Checking two-factor status…" />}
        {!status.isLoading && enabled && (
          <>
            <p className="text-sm">
              Status: <Badge tone="ok">enabled</Badge>
            </p>
            <div className="grid max-w-md gap-2 sm:grid-cols-2">
              <div>
                <Label htmlFor="totp-disable-pw">Password</Label>
                <Input id="totp-disable-pw" type="password" value={pw} onChange={(e) => setPw(e.target.value)} autoComplete="current-password" />
              </div>
              <div>
                <Label htmlFor="totp-disable-code">Authenticator code</Label>
                <Input id="totp-disable-code" value={disableCode} onChange={(e) => setDisableCode(e.target.value)} placeholder="000000" inputMode="numeric" autoComplete="one-time-code" />
              </div>
            </div>
            <Button variant="destructive" onClick={() => disable.mutate()} disabled={disable.isPending || !pw || !disableCode}>
              {disable.isPending && <Spinner />} Disable two-factor
            </Button>
          </>
        )}
        {!status.isLoading && !enabled && (
          <>
            <p className="text-sm">
              Status: <Badge tone="muted">disabled</Badge>
            </p>
            {!setupData && (
              <Button onClick={() => setup.mutate()} disabled={setup.isPending}>
                {setup.isPending && <Spinner />} Set up two-factor
              </Button>
            )}
            {setupData && (
              <div className="space-y-2">
                <Notice tone="info">
                  Add this secret to your authenticator app (Google Authenticator, 1Password, Authy…), then enter the 6-digit code.
                  <div className="mt-2 break-all font-mono text-xs">{setupData.secret}</div>
                  <div className="mt-1 break-all font-mono text-[10px] text-muted-foreground">{setupData.otpauth_url}</div>
                </Notice>
                <div className="flex max-w-md items-end gap-2">
                  <div className="flex-1">
                    <Label htmlFor="totp-enable-code">Authenticator code</Label>
                    <Input id="totp-enable-code" value={code} onChange={(e) => setCode(e.target.value)} placeholder="000000" inputMode="numeric" autoComplete="one-time-code" />
                  </div>
                  <Button onClick={() => enable.mutate()} disabled={enable.isPending || code.trim().length !== 6}>
                    {enable.isPending && <Spinner />} Enable
                  </Button>
                </div>
              </div>
            )}
          </>
        )}
      </CardContent>
    </Card>
  );
}

function GlobalThresholdsCard() {
  const { me } = useAuth();
  const qc = useQueryClient();
  const isAdmin = me?.user.role === 'admin';
  const q = useQuery({ queryKey: ['global-alert-settings'], queryFn: () => api.globalAlertSettings(), enabled: isAdmin });
  const [vals, setVals] = React.useState<Record<string, string>>({});
  const [err, setErr] = React.useState('');
  React.useEffect(() => {
    if (!q.data) return;
    const e = q.data.effective as unknown as Record<string, number>;
    const next: Record<string, string> = {};
    for (const k of Object.keys(e)) next[k] = String(e[k]);
    setVals(next);
  }, [q.data]);
  const save = useMutation({
    mutationFn: () => {
      const out: Record<string, number> = {};
      for (const [k, v] of Object.entries(vals)) {
        const n = Number(v);
        if (!Number.isFinite(n)) throw new Error(`${k} must be a number`);
        out[k] = n;
      }
      return api.putGlobalAlertSettings(out);
    },
    onSuccess: () => {
      setErr('');
      toast.success('Saved global alert thresholds');
      void qc.invalidateQueries({ queryKey: ['global-alert-settings'] });
    },
    onError: (e) => setErr(errMessage(e, 'Could not save global thresholds')),
  });
  const reset = useMutation({
    mutationFn: () => api.putGlobalAlertSettings({}),
    onSuccess: () => {
      setErr('');
      toast.success('Reset global thresholds to defaults');
      void qc.invalidateQueries({ queryKey: ['global-alert-settings'] });
    },
    onError: (e) => setErr(errMessage(e, 'Could not reset thresholds')),
  });
  if (!isAdmin) return null;
  const labels: Record<string, string> = {
    cpu_warn_pct: 'CPU warn %', cpu_crit_pct: 'CPU critical %', cpu_for_sec: 'CPU for (s)',
    mem_warn_pct: 'Available RAM warn %', mem_crit_pct: 'Available RAM critical %', mem_for_sec: 'RAM for (s)',
    disk_warn_pct: 'Disk warn %', disk_crit_pct: 'Disk critical %', disk_for_sec: 'Disk for (s)',
    io_warn_pct: 'Disk busy warn %', io_crit_pct: 'Disk busy critical %', io_for_sec: 'I/O for (s)',
    load_warn: 'Load/thread warn', load_crit: 'Load/thread critical', load_for_sec: 'Load for (s)',
  };
  return (
    <Card>
      <CardHeader>
        <div>
          <CardTitle>Global alert thresholds</CardTitle>
          <CardDescription>
            Defaults for every server. Per-server values set in the Monitoring tab override these.
          </CardDescription>
        </div>
      </CardHeader>
      <CardContent className="space-y-3">
        {err && <Notice tone="err">{err}</Notice>}
        {q.isLoading && <LoadingBlock label="Loading thresholds…" />}
        {q.isError && <ErrorState message={errMessage(q.error, 'Could not load thresholds')} onRetry={() => void q.refetch()} />}
        {q.data && (
          <>
            <div className="grid gap-3 sm:grid-cols-3 lg:grid-cols-5">
              {Object.entries(labels).map(([k, label]) => (
                <div key={k}>
                  <Label htmlFor={`gt-${k}`}>{label}</Label>
                  <Input
                    id={`gt-${k}`}
                    type="number"
                    step="any"
                    value={vals[k] ?? ''}
                    onChange={(e) => setVals((v) => ({ ...v, [k]: e.target.value }))}
                  />
                </div>
              ))}
            </div>
            <div className="flex items-center gap-2">
              <Button onClick={() => save.mutate()} disabled={save.isPending}>
                {save.isPending && <Spinner />} Save global thresholds
              </Button>
              <Button
                variant="outline"
                onClick={() => reset.mutate()}
                disabled={reset.isPending}
              >
                Reset to defaults
              </Button>
            </div>
          </>
        )}
      </CardContent>
    </Card>
  );
}

function AccountSection() {
  const { me } = useAuth();
  const rows: [string, string][] = [
    ['Username', me?.user.username ?? '—'],
    ['Role', me?.user.role ?? '—'],
    ['Hub URL', me?.hub_url || '—'],
    ['Hub version', me?.hub_version ?? '—'],
    ['Protocol', me?.protocol ?? '—'],
  ];
  return (
    <div className="space-y-5">
      <Card>
        <CardHeader>
          <div>
            <CardTitle>Account</CardTitle>
            <CardDescription>Current session and hub details</CardDescription>
          </div>
        </CardHeader>
        <CardContent className="space-y-4">
          <dl className="grid gap-x-6 gap-y-2 text-sm sm:grid-cols-2">
            {rows.map(([label, value]) => (
              <div key={label} className="flex flex-col gap-0.5 border-b border-border pb-2 last:border-0">
                <dt className="text-[11px] uppercase tracking-wide text-muted-foreground">{label}</dt>
                <dd className="break-all font-medium">{value}</dd>
              </div>
            ))}
          </dl>
          <ThemeSelector />
        </CardContent>
      </Card>
      <ChangePasswordCard />
      <TotpCard />
      <GlobalThresholdsCard />
    </div>
  );
}

// ---------- Users ----------

const addUserSchema = z.object({
  username: z.string().trim().min(1, 'Username is required').max(120),
  password: z.string().min(12, 'Password must be at least 12 characters'),
  role: z.enum(ROLES),
});
type AddUserValues = z.infer<typeof addUserSchema>;

const resetPwSchema = z.object({
  new_password: z.string().min(12, 'Password must be at least 12 characters'),
});
type ResetPwValues = z.infer<typeof resetPwSchema>;

function AddUserDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (v: boolean) => void }) {
  const qc = useQueryClient();
  const [serverError, setServerError] = React.useState('');
  const {
    register,
    handleSubmit,
    reset,
    formState: { errors },
  } = useForm<AddUserValues>({
    resolver: zodResolver(addUserSchema),
    defaultValues: { username: '', password: '', role: 'viewer' },
  });

  React.useEffect(() => {
    if (open) {
      reset({ username: '', password: '', role: 'viewer' });
      setServerError('');
    }
  }, [open, reset]);

  const create = useMutation({
    mutationFn: (v: AddUserValues) => api.createUser(v.username.trim(), v.password, v.role),
    onSuccess: () => {
      toast.success('User created');
      void qc.invalidateQueries({ queryKey: ['users'] });
      onOpenChange(false);
    },
    onError: (e) => setServerError(errMessage(e, 'Failed to create user')),
  });

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title="Add user" description="Passwords must be at least 12 characters and are stored hashed.">
        {serverError && (
          <Notice tone="err" className="mb-3">
            {serverError}
          </Notice>
        )}
        <form onSubmit={handleSubmit((v) => create.mutate(v))} noValidate className="space-y-3">
          <div>
            <Label htmlFor="nu-username">Username</Label>
            <Input id="nu-username" autoComplete="off" {...register('username')} />
            {errors.username && <p className="mt-1 text-xs text-danger">{errors.username.message}</p>}
          </div>
          <div>
            <Label htmlFor="nu-password">Password (minimum 12 characters)</Label>
            <Input id="nu-password" type="password" autoComplete="new-password" {...register('password')} />
            {errors.password && <p className="mt-1 text-xs text-danger">{errors.password.message}</p>}
          </div>
          <div>
            <Label htmlFor="nu-role">Role</Label>
            <Select id="nu-role" {...register('role')}>
              {ROLES.map((r) => (
                <option key={r} value={r}>
                  {r}
                </option>
              ))}
            </Select>
          </div>
          <div className="flex justify-end gap-2 pt-1">
            <Button variant="outline" onClick={() => onOpenChange(false)} disabled={create.isPending}>
              Cancel
            </Button>
            <Button type="submit" disabled={create.isPending}>
              {create.isPending ? <Spinner /> : <UserPlus className="h-4 w-4" aria-hidden />}
              Create user
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function ResetPasswordDialog({
  user,
  onOpenChange,
}: {
  user: User | null;
  onOpenChange: (v: boolean) => void;
}) {
  const [serverError, setServerError] = React.useState('');
  const {
    register,
    handleSubmit,
    reset,
    formState: { errors },
  } = useForm<ResetPwValues>({
    resolver: zodResolver(resetPwSchema),
    defaultValues: { new_password: '' },
  });

  React.useEffect(() => {
    if (user) {
      reset({ new_password: '' });
      setServerError('');
    }
  }, [user, reset]);

  const change = useMutation({
    mutationFn: (v: ResetPwValues) => {
      if (!user) throw new ApiError(400, 'validation', 'No user selected');
      return api.resetUserPassword(user.id, v.new_password);
    },
    onSuccess: () => {
      toast.success(`Password reset for ${user?.username ?? 'user'}. Their sessions were revoked.`);
      onOpenChange(false);
    },
    onError: (e) => setServerError(errMessage(e, 'Failed to reset password')),
  });

  return (
    <Dialog
      open={user !== null}
      onOpenChange={(v) => {
        if (!v) onOpenChange(false);
      }}
    >
      <DialogContent
        title={`Reset password${user ? ` — ${user.username}` : ''}`}
        description="This revokes every active session for the user."
      >
        {serverError && (
          <Notice tone="err" className="mb-3">
            {serverError}
          </Notice>
        )}
        <form onSubmit={handleSubmit((v) => change.mutate(v))} noValidate className="space-y-3">
          <div>
            <Label htmlFor="rp-password">New password (minimum 12 characters)</Label>
            <Input id="rp-password" type="password" autoComplete="new-password" {...register('new_password')} />
            {errors.new_password && <p className="mt-1 text-xs text-danger">{errors.new_password.message}</p>}
          </div>
          <div className="flex justify-end gap-2 pt-1">
            <Button variant="outline" onClick={() => onOpenChange(false)} disabled={change.isPending}>
              Cancel
            </Button>
            <Button type="submit" disabled={change.isPending}>
              {change.isPending && <Spinner />}
              Reset password
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function UsersSection() {
  const { me } = useAuth();
  const isAdmin = me?.user.role === 'admin';
  const qc = useQueryClient();
  const [addOpen, setAddOpen] = React.useState(false);
  const [resetUser, setResetUser] = React.useState<User | null>(null);
  const [deleteUser, setDeleteUser] = React.useState<User | null>(null);

  const users = useQuery({ queryKey: ['users'], queryFn: api.users, enabled: isAdmin });

  const updateRole = useMutation({
    mutationFn: (v: { id: string; role: Role }) => api.updateUser(v.id, { role: v.role }),
    onSuccess: () => {
      toast.success('Role updated');
      void qc.invalidateQueries({ queryKey: ['users'] });
      void qc.invalidateQueries({ queryKey: ['audit'] });
    },
    onError: (e) => toast.error(errMessage(e, 'Failed to update role')),
  });

  const removeUser = useMutation({
    mutationFn: (id: string) => api.deleteUser(id),
    onSuccess: () => {
      toast.success('User deleted');
      void qc.invalidateQueries({ queryKey: ['users'] });
    },
    onError: (e) => toast.error(errMessage(e, 'Failed to delete user')),
  });

  if (!isAdmin) {
    return (
      <Notice tone="info">
        User management is available to administrators only. Your role is <strong>{me?.user.role ?? 'unknown'}</strong>.
      </Notice>
    );
  }

  const list = users.data?.users ?? [];

  return (
    <>
      <Card>
        <CardHeader>
          <div>
            <CardTitle>Users</CardTitle>
            <CardDescription>Dashboard accounts and their roles</CardDescription>
          </div>
          <div className="flex items-center gap-2">
            <Button
              variant="outline"
              size="sm"
              onClick={() => void users.refetch()}
              aria-label="Refresh users"
            >
              <RefreshCw className="h-3.5 w-3.5" aria-hidden /> Refresh
            </Button>
            <Button size="sm" onClick={() => setAddOpen(true)}>
              <Plus className="h-3.5 w-3.5" aria-hidden /> Add user
            </Button>
          </div>
        </CardHeader>
        <CardContent className="p-0">
          {users.isLoading ? (
            <LoadingBlock label="Loading users" />
          ) : users.isError ? (
            <div className="p-4">
              <ErrorState
                message={users.error instanceof Error ? users.error.message : 'Failed to load users'}
                onRetry={() => void users.refetch()}
              />
            </div>
          ) : list.length === 0 ? (
            <EmptyState title="No users" description="Add a dashboard account." />
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-sm">
                <thead>
                  <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                    <th className="px-4 py-2.5 font-medium">Username</th>
                    <th className="px-3 py-2.5 font-medium">Role</th>
                    <th className="px-3 py-2.5 text-right font-medium">Actions</th>
                  </tr>
                </thead>
                <tbody>
                  {list.map((u) => {
                    const isSelf = me?.user.id === u.id;
                    const busy = updateRole.isPending && updateRole.variables?.id === u.id;
                    return (
                      <tr key={u.id} className="border-b border-border last:border-0 hover:bg-surface-muted/50">
                        <td className="px-4 py-2.5">
                          <p className="font-medium">
                            {u.username} {isSelf && <Badge tone="info">you</Badge>}
                          </p>
                          <p className="font-mono text-[10px] text-muted-foreground">{u.id}</p>
                        </td>
                        <td className="px-3 py-2.5">
                          <Label htmlFor={`role-${u.id}`} className="sr-only">
                            Role for {u.username}
                          </Label>
                          <Select
                            id={`role-${u.id}`}
                            className="max-w-[140px]"
                            value={u.role}
                            disabled={busy}
                            onChange={(e) => updateRole.mutate({ id: u.id, role: e.target.value as Role })}
                          >
                            {ROLES.map((r) => (
                              <option key={r} value={r}>
                                {r}
                              </option>
                            ))}
                          </Select>
                        </td>
                        <td className="px-3 py-2.5">
                          <div className="flex flex-wrap justify-end gap-1.5">
                            <Button variant="outline" size="sm" onClick={() => setResetUser(u)}>
                              <KeyRound className="h-3.5 w-3.5" aria-hidden /> Reset password
                            </Button>
                            <Button
                              variant="destructive"
                              size="sm"
                              disabled={isSelf}
                              title={isSelf ? 'You cannot delete your own account' : undefined}
                              onClick={() => setDeleteUser(u)}
                            >
                              <Trash2 className="h-3.5 w-3.5" aria-hidden /> Delete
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

      <AddUserDialog open={addOpen} onOpenChange={setAddOpen} />
      <ResetPasswordDialog user={resetUser} onOpenChange={(v) => { if (!v) setResetUser(null); }} />
      <ConfirmActionDialog
        open={deleteUser !== null}
        onOpenChange={(v) => {
          if (!v) setDeleteUser(null);
        }}
        title="Delete user"
        description={
          <p>
            Delete user <strong>{deleteUser?.username}</strong>? Their sessions and dashboard access are removed.
          </p>
        }
        confirmLabel="Delete user"
        requireText={deleteUser?.username}
        onConfirm={async () => {
          if (deleteUser) await removeUser.mutateAsync(deleteUser.id);
        }}
      />
    </>
  );
}

// ---------- Page ----------

export default function SettingsPage() {
  const { me } = useAuth();
  const [tab, setTab] = React.useState<'account' | 'users'>('account');
  const isAdmin = me?.user.role === 'admin';

  return (
    <>
      <PageHeader title="Settings" description="Account security, appearance and user management" />

      <div role="tablist" aria-label="Settings sections" className="mb-4 flex gap-1 border-b border-border">
        {(
          [
            ['account', 'Account'],
            ['users', 'Users'],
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

      {tab === 'account' ? <AccountSection /> : <UsersSection />}

      {!isAdmin && tab === 'account' && (
        <p className="mt-4 text-xs text-muted-foreground">
          Signed in as <span className="font-medium text-foreground">{me?.user.username}</span> ({me?.user.role}).
        </p>
      )}
    </>
  );
}
