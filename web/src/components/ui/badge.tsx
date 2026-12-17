import * as React from 'react';
import { cn } from '@/lib/utils';

type Tone = 'ok' | 'warn' | 'bad' | 'muted' | 'info';

// "Stamps": small, square-cornered mono labels rather than rounded pills.
const tones: Record<Tone, string> = {
  ok: 'border-ok/30 text-ok bg-ok-soft',
  warn: 'border-warning/30 text-warning bg-warning-soft',
  bad: 'border-danger/30 text-danger bg-danger-soft',
  muted: 'border-border text-muted-foreground bg-surface-muted',
  info: 'border-border text-foreground bg-surface-muted',
};

export function Badge({
  tone = 'muted',
  className,
  ...props
}: React.HTMLAttributes<HTMLSpanElement> & { tone?: Tone }) {
  return (
    <span
      className={cn(
        'inline-flex items-center gap-1 rounded-[4px] border px-1.5 py-[1px] font-mono text-[10.5px] font-medium whitespace-nowrap',
        tones[tone],
        className,
      )}
      {...props}
    />
  );
}

export function statusTone(status: string): Tone {
  const s = status.toLowerCase();
  if (['completed', 'success', 'ok', 'active', 'succeeded', 'healthy', 'enabled', 'triggered'].includes(s)) return 'ok';
  if (['failed', 'error', 'rejected', 'cancelled', 'disabled', 'offline', 'unsupported', 'unverified'].includes(s)) return 'bad';
  if (['running', 'pending', 'dispatched', 'awaiting_confirm', 'warning', 'warn'].includes(s)) return 'warn';
  return 'muted';
}
