import * as React from 'react';
import { cn } from '@/lib/utils';

// Controls use --border-strong so the field boundary stays visible (not just
// decorative hairlines) on both themes.
const field =
  'w-full rounded-[6px] border border-border-strong bg-surface text-[13px] text-foreground placeholder:text-muted-foreground transition-colors hover:border-primary/60 focus-visible:border-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/20 disabled:opacity-50';

export const Input = React.forwardRef<HTMLInputElement, React.InputHTMLAttributes<HTMLInputElement>>(
  ({ className, ...props }, ref) => (
    <input ref={ref} className={cn(field, 'flex h-9 px-2.5 py-1.5', className)} {...props} />
  ),
);
Input.displayName = 'Input';

export const Textarea = React.forwardRef<
  HTMLTextAreaElement,
  React.TextareaHTMLAttributes<HTMLTextAreaElement>
>(({ className, ...props }, ref) => (
  <textarea ref={ref} className={cn(field, 'flex min-h-[72px] px-2.5 py-2 font-mono text-xs', className)} {...props} />
));
Textarea.displayName = 'Textarea';

export const Select = React.forwardRef<
  HTMLSelectElement,
  React.SelectHTMLAttributes<HTMLSelectElement>
>(({ className, children, ...props }, ref) => (
  <select ref={ref} className={cn(field, 'flex h-9 px-2 py-1.5', className)} {...props}>
    {children}
  </select>
));
Select.displayName = 'Select';

// Field labels speak the register's mono voice: small, quiet, always above.
export function Label({ className, ...props }: React.LabelHTMLAttributes<HTMLLabelElement>) {
  return (
    <label
      className={cn('mb-1.5 block font-mono text-[10.5px] font-medium uppercase tracking-[0.08em] text-muted-foreground', className)}
      {...props}
    />
  );
}
