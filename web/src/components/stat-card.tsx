import * as React from 'react';
import type { LucideIcon } from 'lucide-react';
import { cn } from '@/lib/utils';

// A "vital sign" cell: ruled bar metrics on the overview, not a boxed card.
// The parent supplies the hairline grid (gap-px on a border-coloured wrapper).
const markers = {
  ok: 'bg-ok',
  warn: 'bg-warning',
  bad: 'bg-danger',
  default: 'bg-muted-foreground/40',
} as const;

export function StatCard({
  label,
  value,
  hint,
  icon: Icon,
  tone = 'default',
  href,
}: {
  label: string;
  value: React.ReactNode;
  hint?: string;
  icon?: LucideIcon;
  tone?: 'ok' | 'warn' | 'bad' | 'default';
  href?: string;
}) {
  const body = (
    <>
      <div className="min-w-0">
        <p className="flex items-center gap-1.5 font-mono text-[10.5px] font-medium uppercase tracking-[0.1em] text-muted-foreground">
          <span className={cn('inline-block h-[7px] w-[7px] rounded-[1px]', markers[tone])} aria-hidden />
          {label}
        </p>
        <p className="tabular mt-1.5 font-display text-[26px] font-semibold leading-none tracking-[-0.02em]">{value}</p>
        {hint && <p className="mt-1.5 truncate text-[11.5px] text-muted-foreground">{hint}</p>}
      </div>
      {Icon && <Icon className="mt-0.5 h-4 w-4 shrink-0 text-muted-foreground/60" aria-hidden />}
    </>
  );
  const cls = 'flex h-full items-start justify-between gap-3 px-4 py-3.5';
  return href ? (
    <a href={href} className={cn(cls, 'bg-surface transition-colors hover:bg-surface-muted')}>
      {body}
    </a>
  ) : (
    <div className={cn(cls, 'bg-surface')}>{body}</div>
  );
}
