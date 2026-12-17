import { cn } from '@/lib/utils';

// The GBackup mark: a ruled register page with a seal in the corner.
// Used in the sidebar, the login cover and the 404 page.
export function BrandMark({
  className,
  variant = 'default',
}: {
  className?: string;
  variant?: 'default' | 'inverse';
}) {
  const tile = variant === 'inverse' ? '#ffffff' : 'var(--primary)';
  const cut = variant === 'inverse' ? '#0d1830' : 'var(--on-primary)';
  return (
    <svg viewBox="0 0 32 32" fill="none" aria-hidden="true" className={cn('shrink-0', className)}>
      <rect x="3" y="2" width="26" height="28" rx="5" fill={tile} />
      <path d="M9 11h14M9 16h14M9 21h7.5" stroke={cut} strokeWidth="2.2" strokeLinecap="round" />
      <rect x="19.5" y="18.6" width="5.6" height="5.6" rx="1.3" fill={cut} />
    </svg>
  );
}
