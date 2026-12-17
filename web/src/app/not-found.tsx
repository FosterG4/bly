import Link from 'next/link';
import { Home, SearchX } from 'lucide-react';
import { BrandMark } from '@/components/brand';

export default function NotFound() {
  return (
    <main className="flex min-h-screen items-center justify-center p-4">
      <div className="w-full max-w-md rounded-[10px] border border-border bg-surface p-8 text-center shadow-[0_1px_2px_rgba(15,23,40,0.04)]">
        <BrandMark className="mx-auto mb-5 h-10 w-10" />
        <p className="font-mono text-[10.5px] font-medium uppercase tracking-[0.16em] text-primary">Error 404</p>
        <h1 className="mt-2 font-display text-[26px] font-semibold leading-none tracking-[-0.02em]">Page not found</h1>
        <p className="mx-auto mt-3 max-w-xs text-sm text-muted-foreground">
          The page you&apos;re looking for doesn&apos;t exist or may have been moved.
        </p>
        <Link
          href="/"
          className="mt-6 inline-flex h-9 items-center justify-center gap-2 rounded-[6px] bg-primary px-4 text-[13px] font-medium text-on-primary transition-colors hover:bg-primary-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
        >
          <Home className="h-4 w-4" aria-hidden /> Back to overview
        </Link>
        <p className="mt-6 flex items-center justify-center gap-1.5 font-mono text-[10px] uppercase tracking-[0.14em] text-muted-foreground/70">
          <SearchX className="h-3.5 w-3.5" aria-hidden /> GBackup fleet register
        </p>
      </div>
    </main>
  );
}
