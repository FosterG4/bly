'use client';

import * as React from 'react';
import { useRouter } from 'next/navigation';
import { useForm } from 'react-hook-form';
import { zodResolver } from '@hookform/resolvers/zod';
import { z } from 'zod';
import { LogIn } from 'lucide-react';
import { useAuth } from '@/components/auth-provider';
import { BrandMark } from '@/components/brand';
import { Button } from '@/components/ui/button';
import { Input, Label } from '@/components/ui/input';
import { Notice, Spinner } from '@/components/ui/feedback';
import { ApiError } from '@/lib/api';

const schema = z.object({
  username: z.string().min(1, 'Username is required'),
  password: z.string().min(1, 'Password is required'),
});
type Values = z.infer<typeof schema>;

export default function LoginPage() {
  const { login, me } = useAuth();
  const router = useRouter();
  const [error, setError] = React.useState('');
  const [totpRequired, setTotpRequired] = React.useState(false);
  const [useRecovery, setUseRecovery] = React.useState(false);
  const [totpCode, setTotpCode] = React.useState('');
  const [recoveryCode, setRecoveryCode] = React.useState('');
  const [expired] = React.useState(
    () => typeof window !== 'undefined' && new URLSearchParams(window.location.search).get('expired') === '1',
  );
  const {
    register,
    handleSubmit,
    formState: { errors, isSubmitting },
  } = useForm<Values>({ resolver: zodResolver(schema), defaultValues: { username: '', password: '' } });

  React.useEffect(() => {
    if (me) router.replace('/');
  }, [me, router]);

  const onSubmit = async (v: Values) => {
    setError('');
    try {
      const extra = totpRequired
        ? useRecovery
          ? { recovery_code: recoveryCode.trim() }
          : { totp_code: totpCode.trim() }
        : undefined;
      await login(v.username, v.password, extra);
      const next = new URLSearchParams(window.location.search).get('next');
      const safeNext = next && /^\/(?!\/)[A-Za-z0-9/_\-.?=&]*$/.test(next) && !next.includes('\\');
      router.replace(safeNext ? next : '/');
    } catch (e) {
      if (e instanceof ApiError && e.code === 'totp_required') {
        setTotpRequired(true);
        setError('');
      } else {
        setError(e instanceof Error ? e.message : 'Sign in failed');
      }
    }
  };

  return (
    <main className="grid min-h-screen lg:grid-cols-[minmax(0,1.05fr)_minmax(0,1fr)]">
      {/* Blueprint cover: the plan before the build. Decorative on wide screens
          only; small screens get the wordmark row inside the form column. */}
      <section className="bp-grid relative hidden flex-col justify-between overflow-hidden p-10 text-white xl:p-14 lg:flex">
        <div className="flex items-center gap-2.5">
          <BrandMark variant="inverse" className="h-8 w-8" />
          <div>
            <p className="font-display text-[17px] font-semibold leading-none tracking-[-0.02em]">GBackup</p>
            <p className="mt-1 font-mono text-[10px] uppercase tracking-[0.16em] text-white/60">Fleet register</p>
          </div>
        </div>

        <div className="max-w-[460px]">
          <p className="font-mono text-[11px] uppercase tracking-[0.18em] text-white/65">
            Desired state · Observed state · Signed action
          </p>
          <p className="mt-5 font-display text-[42px] font-medium leading-[1.03] tracking-[-0.025em] xl:text-[50px]">
            Every server&apos;s backup, accounted for.
          </p>
          <p className="mt-5 max-w-[400px] text-sm leading-relaxed text-white/70">
            GBackup keeps one live register of every Backuply host: the jobs you expect, the jobs that
            exist, and the gap between them.
          </p>
        </div>

        <ul className="grid gap-2 border-t border-white/15 pt-4 font-mono text-[11px] uppercase tracking-[0.14em] text-white/65">
          <li>Pull-only agents over mTLS</li>
          <li>ed25519-signed commands</li>
          <li>Append-only audit log</li>
        </ul>
      </section>

      <section className="flex items-center justify-center p-6 sm:p-10">
        <div className="w-full max-w-[360px]">
          <div className="mb-8 flex items-center gap-2.5 lg:hidden">
            <BrandMark className="h-9 w-9" />
            <div>
              <p className="font-display text-[18px] font-semibold leading-none tracking-[-0.02em]">GBackup</p>
              <p className="mt-1 font-mono text-[10px] uppercase tracking-[0.16em] text-muted-foreground">Fleet register</p>
            </div>
          </div>

          <h1 className="font-display text-[28px] font-semibold leading-none tracking-[-0.02em]">Sign in</h1>
          <p className="mt-2 text-[13px] text-muted-foreground">Use your GBackup account to open the register.</p>

          {error && (
            <Notice tone="err" className="mt-5">
              {error}
            </Notice>
          )}
          {!error && expired && (
            <Notice tone="warn" className="mt-5">
              Your session expired or was revoked. Sign in again to continue.
            </Notice>
          )}

          <form onSubmit={handleSubmit(onSubmit)} noValidate className="mt-6 space-y-4">
            <div>
              <Label htmlFor="username">Username</Label>
              <Input id="username" autoComplete="username" autoFocus className="h-10" {...register('username')} />
              {errors.username && <p className="mt-1 text-xs text-danger">{errors.username.message}</p>}
            </div>
            <div>
              <Label htmlFor="password">Password</Label>
              <Input id="password" type="password" autoComplete="current-password" className="h-10" {...register('password')} />
              {errors.password && <p className="mt-1 text-xs text-danger">{errors.password.message}</p>}
            </div>
            {totpRequired && (
              <div>
                <Label htmlFor="totp">{useRecovery ? 'Recovery code' : 'Two-factor code (6 digits)'}</Label>
                {useRecovery ? (
                  <Input
                    id="totp"
                    autoComplete="one-time-code"
                    placeholder="XXXX-XXXX"
                    className="h-10"
                    value={recoveryCode}
                    onChange={(e) => setRecoveryCode(e.target.value)}
                  />
                ) : (
                  <Input
                    id="totp"
                    inputMode="numeric"
                    autoComplete="one-time-code"
                    placeholder="000000"
                    className="h-10"
                    value={totpCode}
                    onChange={(e) => setTotpCode(e.target.value)}
                  />
                )}
                <button
                  type="button"
                  className="mt-1 text-xs text-muted-foreground underline"
                  onClick={() => setUseRecovery((v) => !v)}
                >
                  {useRecovery ? 'Use authenticator code instead' : 'Use a recovery code instead'}
                </button>
              </div>
            )}
            <Button type="submit" size="lg" className="w-full" disabled={isSubmitting}>
              {isSubmitting ? <Spinner /> : <LogIn className="h-4 w-4" aria-hidden />}
              Sign in
            </Button>
          </form>

          <p className="mt-8 font-mono text-[10.5px] uppercase tracking-[0.12em] text-muted-foreground">
            Backuply fleet console · sessions expire when idle
          </p>
        </div>
      </section>
    </main>
  );
}
