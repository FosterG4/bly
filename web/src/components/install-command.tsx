'use client';

import * as React from 'react';
import { toast } from 'sonner';
import { Button } from './ui/button';

/**
 * Copyable one-line shell command block (used for the install command and the
 * uninstall command on the server pages).
 */
export function CopyCommand({ command, label }: { command: string; label?: string }) {
  const [copied, setCopied] = React.useState(false);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(command);
      setCopied(true);
      toast.success('Command copied');
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      toast.error('Copy failed — select the command text and copy it manually');
    }
  };
  return (
    <div className="rounded-[8px] border border-border bg-background">
      <div className="flex items-center justify-between gap-2 border-b border-border px-3 py-1.5 text-[11px] uppercase tracking-wide text-muted-foreground">
        <span>{label ?? 'Command'}</span>
        <Button type="button" size="sm" variant="outline" onClick={() => void copy()}>
          {copied ? 'Copied' : 'Copy'}
        </Button>
      </div>
      <pre className="max-h-40 overflow-auto whitespace-pre-wrap break-all p-3 font-mono text-[11px]">{command}</pre>
    </div>
  );
}
