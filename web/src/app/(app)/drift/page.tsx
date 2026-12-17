'use client';

import * as React from 'react';
import Link from 'next/link';
import { GitCompareArrows, RefreshCw, Wand2 } from 'lucide-react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { api, ApiError } from '@/lib/api';
import type { Drift } from '@/lib/types';
import { hasRole } from '@/lib/utils';
import { useAuth } from '@/components/auth-provider';
import { PageHeader } from '@/components/page-header';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader } from '@/components/ui/card';
import { Dialog, DialogContent } from '@/components/ui/dialog';
import { EmptyState, ErrorState, LoadingBlock, Notice, Spinner } from '@/components/ui/feedback';

interface ServerDriftGroup {
  serverId: string;
  serverName: string;
  entries: Drift[];
}

function kindTone(kind: string): 'ok' | 'warn' | 'bad' | 'muted' | 'info' {
  switch (kind) {
    case 'missing':
    case 'unsupported':
      return 'bad';
    case 'disabled':
    case 'spec_mismatch':
      return 'warn';
    case 'extra':
      return 'muted';
    default:
      return 'muted';
  }
}

function DetailView({ detail }: { detail: Record<string, unknown> | null | undefined }) {
  const d = detail ?? {};
  const diffs = Array.isArray(d.diffs) ? d.diffs : null;
  const reason = typeof d.reason === 'string' ? d.reason : '';
  const note = typeof d.note === 'string' ? d.note : '';
  const template = typeof d.template === 'string' ? d.template : '';

  return (
    <div className="space-y-1 text-xs">
      {diffs && diffs.length > 0 && (
        <ul className="space-y-1 font-mono text-[11px]">
          {diffs.map((line, i) => (
            <li key={i} className="break-words rounded-[6px] border border-border bg-background px-2 py-1">
              {typeof line === 'string' ? line : JSON.stringify(line)}
            </li>
          ))}
        </ul>
      )}
      {reason && <p className="break-words">{reason}</p>}
      {!diffs?.length && !reason && note && <p className="break-words">{note}</p>}
      {!diffs?.length && !reason && !note && (
        <pre className="max-h-48 overflow-auto rounded-[6px] border border-border bg-background p-2 font-mono text-[11px] whitespace-pre-wrap break-words">
          {JSON.stringify(d, null, 2)}
        </pre>
      )}
      {template && <p className="text-[11px] text-muted-foreground">Template: {template}</p>}
    </div>
  );
}

interface ApplyTarget {
  serverId: string;
  serverName: string;
  jobName: string;
  templateId: string;
}

export default function DriftPage() {
  const { me } = useAuth();
  const qc = useQueryClient();
  const [target, setTarget] = React.useState<ApplyTarget | null>(null);

  const driftQuery = useQuery({ queryKey: ['drift'], queryFn: () => api.drift() });
  const serversQuery = useQuery({ queryKey: ['servers', 'all'], queryFn: () => api.servers() });

  const canWrite = hasRole(me?.user.role, 'operator');

  const serverNames = React.useMemo(() => {
    const map: Record<string, string> = {};
    for (const s of serversQuery.data?.servers ?? []) map[s.id] = s.name;
    return map;
  }, [serversQuery.data]);

  const groups = React.useMemo<ServerDriftGroup[]>(() => {
    const map = new Map<string, ServerDriftGroup>();
    for (const d of driftQuery.data?.drift ?? []) {
      const existing = map.get(d.server_id);
      if (existing) {
        existing.entries.push(d);
      } else {
        map.set(d.server_id, {
          serverId: d.server_id,
          serverName: d.server_name || serverNames[d.server_id] || d.server_id,
          entries: [d],
        });
      }
    }
    return Array.from(map.values());
  }, [driftQuery.data, serverNames]);

  const totalEntries = driftQuery.data?.drift.length ?? 0;

  const refreshMutation = useMutation({
    mutationFn: () => api.refreshDrift(),
    onSuccess: () => {
      toast.success('Drift recomputed');
      void qc.invalidateQueries({ queryKey: ['drift'] });
      void qc.invalidateQueries({ queryKey: ['overview'] });
    },
    onError: (e) => toast.error(e instanceof ApiError ? e.message : 'Could not recompute drift'),
  });

  const applyMutation = useMutation({
    mutationFn: (t: ApplyTarget) => api.createCommand(t.serverId, { type: 'apply_template', template_id: t.templateId }),
    onSuccess: () => {
      const t = target;
      setTarget(null);
      void qc.invalidateQueries({ queryKey: ['commands'] });
      toast.success('Template apply command created — waiting for confirmation', {
        duration: 10_000,
        description: (
          <span>
            Confirm it on the{' '}
            <Link href="/commands" className="font-medium text-primary underline">
              Commands page
            </Link>{' '}
            to send it to {t?.serverName ?? 'the server'}.
          </span>
        ),
      });
    },
    onError: (e) => {
      toast.error(e instanceof ApiError ? e.message : 'Could not create apply template command');
    },
  });

  const applyPending = applyMutation.isPending;

  return (
    <>
      <PageHeader
        title="Drift"
        description="Differences between desired templates and actual Backuply jobs"
        actions={
          canWrite && (
            <Button
              variant="outline"
              size="sm"
              onClick={() => refreshMutation.mutate()}
              disabled={refreshMutation.isPending}
            >
              <RefreshCw className={refreshMutation.isPending ? 'h-3.5 w-3.5 animate-spin' : 'h-3.5 w-3.5'} aria-hidden />
              Recompute drift
            </Button>
          )
        }
      />

      {driftQuery.isLoading ? (
        <Card>
          <LoadingBlock label="Loading drift" />
        </Card>
      ) : driftQuery.isError ? (
        <Card>
          <CardContent className="p-4">
            <ErrorState
              message={driftQuery.error instanceof Error ? driftQuery.error.message : 'Failed to load drift'}
              onRetry={() => void driftQuery.refetch()}
            />
          </CardContent>
        </Card>
      ) : totalEntries === 0 ? (
        <Card>
          <EmptyState
            title="All desired jobs match"
            description="No missing, disabled, mismatched or extra jobs were reported by agents."
            action={<GitCompareArrows className="mt-1 h-6 w-6 text-muted-foreground" aria-hidden />}
          />
        </Card>
      ) : (
        <div className="space-y-4">
          <p className="text-xs text-muted-foreground tabular">
            {totalEntries} drift{totalEntries === 1 ? '' : 's'} across {groups.length} server{groups.length === 1 ? '' : 's'}
          </p>
          {groups.map((g) => (
            <Card key={g.serverId}>
              <CardHeader>
                <div className="min-w-0">
                  <Link
                    href={`/servers/${encodeURIComponent(g.serverId)}`}
                    className="text-[15px] font-semibold hover:underline"
                  >
                    {g.serverName}
                  </Link>
                </div>
                <Badge tone="warn" className="tabular">
                  {g.entries.length} drift{g.entries.length === 1 ? '' : 's'}
                </Badge>
              </CardHeader>
              <CardContent className="p-0">
                <div className="overflow-x-auto">
                  <table className="w-full text-sm">
                    <thead>
                      <tr className="border-y border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                        <th className="px-5 py-2.5 font-medium">Job name</th>
                        <th className="px-3 py-2.5 font-medium">Kind</th>
                        <th className="px-3 py-2.5 font-medium">Detail</th>
                        <th className="px-5 py-2.5 text-right font-medium">Actions</th>
                      </tr>
                    </thead>
                    <tbody>
                      {g.entries.map((d) => (
                        <tr
                          key={`${d.server_id}:${d.job_name}:${d.kind}:${d.template_id}`}
                          className="border-b border-border last:border-0 hover:bg-surface-muted/50"
                        >
                          <td className="px-5 py-3 align-top font-medium break-words">{d.job_name || '—'}</td>
                          <td className="px-3 py-3 align-top">
                            <Badge tone={kindTone(d.kind)}>{d.kind.replace(/_/g, ' ')}</Badge>
                          </td>
                          <td className="px-3 py-3 align-top">
                            <DetailView detail={d.detail} />
                          </td>
                          <td className="px-5 py-3 align-top text-right">
                            {d.template_id ? (
                              <Button
                                variant="destructive"
                                size="sm"
                                onClick={() =>
                                  setTarget({
                                    serverId: g.serverId,
                                    serverName: g.serverName,
                                    jobName: d.job_name,
                                    templateId: d.template_id,
                                  })
                                }
                              >
                                <Wand2 className="h-3.5 w-3.5" aria-hidden /> Apply template
                              </Button>
                            ) : (
                              <span className="text-xs text-muted-foreground">—</span>
                            )}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </CardContent>
            </Card>
          ))}
        </div>
      )}

      <Dialog
        open={!!target}
        onOpenChange={(open) => {
          if (!open && !applyPending) setTarget(null);
        }}
      >
        <DialogContent
          title="Apply template to drifted job?"
          description="This queues a destructive apply_template command. It will wait for a separate confirmation before the agent runs it."
        >
          {target && (
            <div className="space-y-4">
              <div className="rounded-[8px] border border-border bg-background p-3 text-sm">
                <p>
                  <span className="text-muted-foreground">Server:</span>{' '}
                  <span className="font-medium">{target.serverName}</span>
                </p>
                <p className="mt-1">
                  <span className="text-muted-foreground">Job:</span>{' '}
                  <span className="font-medium">{target.jobName || '—'}</span>
                </p>
              </div>
              <Notice tone="warn">
                The template spec will overwrite the job configuration on this server. The command is created as{' '}
                <strong>awaiting confirmation</strong>; you must confirm it on the Commands page.
              </Notice>
              <div className="flex justify-end gap-2">
                <Button variant="outline" disabled={applyPending} onClick={() => setTarget(null)}>
                  Cancel
                </Button>
                <Button
                  variant="danger"
                  disabled={applyPending}
                  onClick={() => applyMutation.mutate(target)}
                >
                  {applyPending ? <Spinner /> : <Wand2 className="h-4 w-4" aria-hidden />} Create apply command
                </Button>
              </div>
            </div>
          )}
        </DialogContent>
      </Dialog>
    </>
  );
}
