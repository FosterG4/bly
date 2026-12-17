'use client';

import * as React from 'react';
import { AlertTriangle, CheckCircle2, Info, Loader2, RefreshCw, XCircle } from 'lucide-react';
import { cn } from '@/lib/utils';
import { Button } from './button';

export function Skeleton({ className }: { className?: string }) {
  return <div className={cn('skeleton h-4 w-full', className)} aria-hidden />;
}

export function LoadingBlock({ label = 'Loading…' }: { label?: string }) {
  return (
    <div role="status" aria-live="polite" className="space-y-3 p-4">
      <span className="sr-only">{label}</span>
      <Skeleton className="h-7 w-1/3" />
      <Skeleton className="h-4 w-full" />
      <Skeleton className="h-4 w-5/6" />
      <Skeleton className="h-4 w-2/3" />
    </div>
  );
}

export function EmptyState({
  title,
  description,
  action,
}: {
  title: string;
  description?: string;
  action?: React.ReactNode;
}) {
  return (
    <div className="flex flex-col items-center justify-center gap-2 px-4 py-10 text-center">
      <Info className="h-5 w-5 text-muted-foreground" aria-hidden />
      <p className="text-sm font-medium">{title}</p>
      {description && <p className="max-w-md text-xs text-muted-foreground">{description}</p>}
      {action}
    </div>
  );
}

export function ErrorState({
  message,
  onRetry,
}: {
  message: string;
  onRetry?: () => void;
}) {
  return (
    <div role="alert" className="flex flex-col items-center gap-2 rounded-[6px] border border-danger/30 bg-danger-soft px-4 py-6 text-center">
      <XCircle className="h-5 w-5 text-danger" aria-hidden />
      <p className="text-sm">{message}</p>
      {onRetry && (
        <Button variant="outline" size="sm" onClick={onRetry}>
          <RefreshCw className="h-3.5 w-3.5" /> Retry
        </Button>
      )}
    </div>
  );
}

export function Notice({
  tone = 'info',
  children,
  className,
}: {
  tone?: 'info' | 'ok' | 'warn' | 'err';
  children: React.ReactNode;
  className?: string;
}) {
  const cls = {
    info: 'border-border bg-surface-muted text-foreground',
    ok: 'border-ok/30 bg-ok-soft text-foreground',
    warn: 'border-warning/30 bg-warning-soft text-foreground',
    err: 'border-danger/30 bg-danger-soft text-foreground',
  }[tone];
  const Icon = tone === 'ok' ? CheckCircle2 : tone === 'err' || tone === 'warn' ? AlertTriangle : Info;
  const iconCls = {
    info: 'text-muted-foreground',
    ok: 'text-ok',
    warn: 'text-warning',
    err: 'text-danger',
  }[tone];
  return (
    <div
      role={tone === 'err' ? 'alert' : 'status'}
      className={cn('flex items-start gap-2 rounded-[6px] border px-3 py-2 text-xs', cls, className)}
    >
      <Icon className={cn('mt-0.5 h-4 w-4 shrink-0', iconCls)} aria-hidden />
      <div className="min-w-0">{children}</div>
    </div>
  );
}

export function Spinner({ className }: { className?: string }) {
  return <Loader2 className={cn('h-4 w-4 animate-spin', className)} aria-hidden />;
}
