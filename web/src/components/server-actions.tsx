'use client';

import * as React from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { api, ApiError } from '@/lib/api';
import type { AgentBundle, Server } from '@/lib/types';
import { downloadText } from '@/lib/utils';
import { Button } from './ui/button';
import { Dialog, DialogContent } from './ui/dialog';
import { Input, Label } from './ui/input';
import { Notice } from './ui/feedback';

export function BundleDialog({
  open,
  onOpenChange,
  server,
}: {
  open: boolean;
  onOpenChange: (v: boolean) => void;
  server: Server;
}) {
  const qc = useQueryClient();
  const [hubUrl, setHubUrl] = React.useState('');
  const [bundle, setBundle] = React.useState<AgentBundle | null>(null);
  const [error, setError] = React.useState('');
  const issue = useMutation({
    mutationFn: () => api.issueBundle(server.id, hubUrl.trim() || undefined),
    onSuccess: (b) => {
      setBundle(b);
      setError('');
      void qc.invalidateQueries({ queryKey: ['server', server.id] });
    },
    onError: (e) => setError(e instanceof ApiError ? e.message : 'Failed to issue bundle'),
  });
  React.useEffect(() => {
    if (!open) {
      setBundle(null);
      setError('');
    }
  }, [open]);

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title="Issue agent bundle" description="One-time onboarding material. Re-issuing revokes the previous token and certificate.">
        {error && <Notice tone="err" className="mb-3">{error}</Notice>}
        {!bundle ? (
          <div className="space-y-3">
            <div>
              <Label htmlFor="bundle-hub">Hub URL for the agent (blank = hub default)</Label>
              <Input id="bundle-hub" value={hubUrl} onChange={(e) => setHubUrl(e.target.value)} placeholder="https://hub.example.com:8443" />
            </div>
            <Notice tone="warn">
              The bundle contains an enrollment token and a private key. It is shown once and never stored. Download it and copy it to the server with file mode 0600.
            </Notice>
            <div className="flex justify-end gap-2">
              <Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
              <Button onClick={() => issue.mutate()} disabled={issue.isPending}>Issue bundle</Button>
            </div>
          </div>
        ) : (
          <div className="space-y-3">
            <Notice tone="ok">
              Bundle for <strong>{server.name}</strong> issued. Save it as <code>agent-{server.id}.json</code> on the server.
            </Notice>
            <pre className="max-h-56 overflow-auto rounded-[8px] border border-border bg-background p-3 font-mono text-[11px] whitespace-pre-wrap break-all">
              {JSON.stringify(bundle, null, 2)}
            </pre>
            <div className="flex justify-end gap-2">
              <Button
                variant="outline"
                onClick={() => downloadText(`agent-${server.id}.json`, JSON.stringify(bundle, null, 2), 'application/json')}
              >
                Download bundle
              </Button>
              <Button onClick={() => onOpenChange(false)}>Done</Button>
            </div>
          </div>
        )}
      </DialogContent>
    </Dialog>
  );
}

export function ConfirmActionDialog({
  open,
  onOpenChange,
  title,
  description,
  confirmLabel = 'Confirm',
  requireText,
  onConfirm,
  danger = true,
}: {
  open: boolean;
  onOpenChange: (v: boolean) => void;
  title: string;
  description: React.ReactNode;
  confirmLabel?: string;
  requireText?: string;
  onConfirm: () => Promise<void> | void;
  danger?: boolean;
}) {
  const [text, setText] = React.useState('');
  const [busy, setBusy] = React.useState(false);
  const [error, setError] = React.useState('');
  React.useEffect(() => {
    if (open) {
      setText('');
      setError('');
    }
  }, [open]);
  const ok = !requireText || text.trim() === requireText;
  const run = async () => {
    setBusy(true);
    setError('');
    try {
      await onConfirm();
      onOpenChange(false);
    } catch (e) {
      setError(e instanceof ApiError ? e.message : e instanceof Error ? e.message : 'Action failed');
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title={title}>
        <div className="space-y-3">
          <div className="text-sm text-muted-foreground">{description}</div>
          {requireText && (
            <div>
              <Label htmlFor="confirm-text">
                Type <strong className="font-mono text-foreground">{requireText}</strong> to confirm
              </Label>
              <Input id="confirm-text" value={text} onChange={(e) => setText(e.target.value)} autoComplete="off" />
            </div>
          )}
          {error && <Notice tone="err">{error}</Notice>}
          <div className="flex justify-end gap-2">
            <Button variant="outline" onClick={() => onOpenChange(false)} disabled={busy}>Cancel</Button>
            <Button variant={danger ? 'danger' : 'default'} onClick={() => void run()} disabled={busy || !ok}>
              {confirmLabel}
            </Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}

export function useServerMutation<T>(fn: (arg: T) => Promise<unknown>, serverId: string, successMsg: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: () => {
      toast.success(successMsg);
      void qc.invalidateQueries({ queryKey: ['server', serverId] });
      void qc.invalidateQueries({ queryKey: ['servers'] });
      void qc.invalidateQueries({ queryKey: ['commands'] });
    },
  });
}
