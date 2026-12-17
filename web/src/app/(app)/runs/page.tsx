'use client';

import * as React from 'react';
import Link from 'next/link';
import { ChevronDown, ChevronRight, Download } from 'lucide-react';
import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { downloadText, fmtDate, toCsv } from '@/lib/utils';
import type { Run } from '@/lib/types';
import { PageHeader } from '@/components/page-header';
import { StatusPill } from '@/components/status-pill';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Input, Label, Select } from '@/components/ui/input';
import { EmptyState, ErrorState, LoadingBlock } from '@/components/ui/feedback';

const KNOWN_STATUSES = [
  'completed',
  'failed',
  'running',
  'triggered',
  'unsupported',
  'unverified',
  'pending',
  'cancelled',
  'success',
  'error',
];

const KNOWN_KINDS = ['backup', 'backup_now', 'restore_check', 'restore'];

const EMPTY_RUNS: Run[] = [];

const CSV_COLUMNS = [
  { key: 'id', label: 'ID' },
  { key: 'server_id', label: 'Server ID' },
  { key: 'server_name', label: 'Server' },
  { key: 'kind', label: 'Kind' },
  { key: 'user_name', label: 'User' },
  { key: 'job_name', label: 'Job' },
  { key: 'backup_type', label: 'Type' },
  { key: 'status', label: 'Status' },
  { key: 'started_at', label: 'Started' },
  { key: 'finished_at', label: 'Finished' },
  { key: 'size', label: 'Size' },
  { key: 'message', label: 'Message' },
];

function hasDetails(details: Record<string, unknown> | null | undefined): boolean {
  return !!details && Object.keys(details).length > 0;
}

export default function RunsPage() {
  const [serverId, setServerId] = React.useState('');
  const [status, setStatus] = React.useState('');
  const [kind, setKind] = React.useState('');
  const [search, setSearch] = React.useState('');
  const [expanded, setExpanded] = React.useState<Record<string, boolean>>({});

  // Debounce the free-text search so typing does not spam the hub.
  const [debouncedSearch, setDebouncedSearch] = React.useState('');
  React.useEffect(() => {
    const t = setTimeout(() => setDebouncedSearch(search.trim()), 300);
    return () => clearTimeout(t);
  }, [search]);

  const runsQuery = useInfiniteQuery({
    queryKey: ['runs', 'page', { serverId, status, kind, q: debouncedSearch }],
    queryFn: ({ pageParam }) =>
      api.runs({
        limit: 100,
        cursor: pageParam,
        server_id: serverId || undefined,
        status: status || undefined,
        kind: kind || undefined,
        q: debouncedSearch || undefined,
      }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next_cursor,
  });
  const serversQuery = useQuery({
    queryKey: ['servers', 'all'],
    queryFn: () => api.servers(),
  });

  const allRuns = React.useMemo(
    () => runsQuery.data?.pages.flatMap((p) => p.runs) ?? EMPTY_RUNS,
    [runsQuery.data],
  );

  const statusOptions = React.useMemo(() => {
    const set = new Set<string>(KNOWN_STATUSES);
    for (const r of allRuns) if (r.status) set.add(r.status);
    return Array.from(set).sort();
  }, [allRuns]);

  const kindOptions = React.useMemo(() => {
    const set = new Set<string>(KNOWN_KINDS);
    for (const r of allRuns) if (r.kind) set.add(r.kind);
    return Array.from(set).sort();
  }, [allRuns]);

  // Filtering happens server-side; the returned page already matches.
  const filtered = allRuns;

  const activeFilter = !!(serverId || status || kind || search.trim());

  const exportCsv = () => {
    if (filtered.length === 0) return;
    const rows = filtered.map((r) => ({ ...r })) as unknown as Record<string, unknown>[];
    const csv = toCsv(rows, CSV_COLUMNS);
    downloadText('runs.csv', csv);
  };

  const toggleRow = (id: string) => setExpanded((prev) => ({ ...prev, [id]: !prev[id] }));

  return (
    <>
      <PageHeader
        title="Runs"
        description="Backup run history reported by agents and queued commands"
        actions={
          <Button variant="outline" size="sm" onClick={exportCsv} disabled={filtered.length === 0}>
            <Download className="h-3.5 w-3.5" aria-hidden /> Export CSV
          </Button>
        }
      />

      <Card className="mb-4">
        <CardContent className="flex flex-wrap items-end gap-3 p-4">
          <div className="min-w-[140px]">
            <Label htmlFor="f-server">Server</Label>
            <Select id="f-server" value={serverId} onChange={(e) => setServerId(e.target.value)}>
              <option value="">All servers</option>
              {(serversQuery.data?.servers ?? []).map((s) => (
                <option key={s.id} value={s.id}>{s.name}</option>
              ))}
            </Select>
          </div>
          <div className="min-w-[130px]">
            <Label htmlFor="f-status">Status</Label>
            <Select id="f-status" value={status} onChange={(e) => setStatus(e.target.value)}>
              <option value="">Any status</option>
              {statusOptions.map((s) => (
                <option key={s} value={s}>{s.replace(/_/g, ' ')}</option>
              ))}
            </Select>
          </div>
          <div className="min-w-[130px]">
            <Label htmlFor="f-kind">Kind</Label>
            <Select id="f-kind" value={kind} onChange={(e) => setKind(e.target.value)}>
              <option value="">Any kind</option>
              {kindOptions.map((k) => (
                <option key={k} value={k}>{k.replace(/_/g, ' ')}</option>
              ))}
            </Select>
          </div>
          <div className="min-w-[180px] flex-1">
            <Label htmlFor="f-search">Search</Label>
            <Input
              id="f-search"
              placeholder="User, job, server or message"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          </div>
          <div className="ml-auto flex items-center gap-2 pb-1 text-xs text-muted-foreground">
            {activeFilter && (
              <Button
                variant="ghost"
                size="sm"
                onClick={() => {
                  setServerId('');
                  setStatus('');
                  setKind('');
                  setSearch('');
                }}
              >
                Clear filters
              </Button>
            )}
            <span className="tabular">
              {filtered.length} run{filtered.length === 1 ? '' : 's'}
              {runsQuery.hasNextPage ? '+' : ''}
            </span>
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardContent className="p-0">
          {runsQuery.isLoading ? (
            <LoadingBlock label="Loading runs" />
          ) : runsQuery.isError ? (
            <div className="p-4">
              <ErrorState
                message={runsQuery.error instanceof Error ? runsQuery.error.message : 'Failed to load runs'}
                onRetry={() => void runsQuery.refetch()}
              />
            </div>
          ) : allRuns.length === 0 && !activeFilter ? (
            <EmptyState
              title="No runs recorded yet"
              description="Runs appear after agents report backup status or backup commands execute."
            />
          ) : filtered.length === 0 ? (
            <EmptyState
              title="No runs match the filters"
              description="Try clearing the search or widening the server, status or kind filter."
            />
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-sm">
                <thead>
                  <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                    <th className="w-8 px-2 py-2.5 font-medium" aria-label="Expand" />
                    <th className="px-3 py-2.5 font-medium">Started</th>
                    <th className="px-3 py-2.5 font-medium">Server</th>
                    <th className="px-3 py-2.5 font-medium">Kind</th>
                    <th className="px-3 py-2.5 font-medium">User</th>
                    <th className="px-3 py-2.5 font-medium">Job</th>
                    <th className="px-3 py-2.5 font-medium">Type</th>
                    <th className="px-3 py-2.5 font-medium">Status</th>
                    <th className="px-3 py-2.5 font-medium">Size</th>
                    <th className="px-3 py-2.5 font-medium">Message</th>
                  </tr>
                </thead>
                <tbody>
                  {filtered.map((r) => {
                    const canExpand = hasDetails(r.details);
                    const isOpen = !!expanded[r.id];
                    return (
                      <React.Fragment key={r.id}>
                        <tr
                          className="border-b border-border last:border-0 hover:bg-surface-muted/50"
                          onClick={() => canExpand && toggleRow(r.id)}
                        >
                          <td className="px-2 py-2.5 align-top">
                            {canExpand && (
                              <button
                                type="button"
                                aria-label={isOpen ? 'Hide run details' : 'Show run details'}
                                aria-expanded={isOpen}
                                className="rounded p-1 text-muted-foreground hover:bg-surface-muted hover:text-foreground"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  toggleRow(r.id);
                                }}
                              >
                                {isOpen ? <ChevronDown className="h-4 w-4" aria-hidden /> : <ChevronRight className="h-4 w-4" aria-hidden />}
                              </button>
                            )}
                          </td>
                          <td className="px-3 py-2.5 whitespace-nowrap tabular" title={fmtDate(r.started_at)}>
                            {fmtDate(r.started_at)}
                          </td>
                          <td className="px-3 py-2.5">
                            <Link
                              href={`/servers/${encodeURIComponent(r.server_id)}`}
                              className="hover:underline"
                              onClick={(e) => e.stopPropagation()}
                            >
                              {r.server_name || r.server_id}
                            </Link>
                          </td>
                          <td className="px-3 py-2.5 whitespace-nowrap">{r.kind.replace(/_/g, ' ') || '—'}</td>
                          <td className="px-3 py-2.5">{r.user_name || '—'}</td>
                          <td className="px-3 py-2.5">{r.job_name || '—'}</td>
                          <td className="px-3 py-2.5 whitespace-nowrap">{r.backup_type || '—'}</td>
                          <td className="px-3 py-2.5">
                            <StatusPill status={r.status || 'unknown'} />
                          </td>
                          <td className="px-3 py-2.5 whitespace-nowrap tabular">{r.size || '—'}</td>
                          <td className="max-w-[280px] truncate px-3 py-2.5 text-muted-foreground" title={r.message}>
                            {r.message || '—'}
                          </td>
                        </tr>
                        {canExpand && isOpen && (
                          <tr className="border-b border-border last:border-0 bg-surface-muted/30">
                            <td />
                            <td colSpan={9} className="px-3 py-3">
                              <RunDetails run={r} />
                            </td>
                          </tr>
                        )}
                      </React.Fragment>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
          {runsQuery.hasNextPage && (
            <div className="flex justify-center border-t border-border p-3">
              <Button
                variant="outline"
                size="sm"
                disabled={runsQuery.isFetchingNextPage}
                onClick={() => void runsQuery.fetchNextPage()}
              >
                {runsQuery.isFetchingNextPage ? 'Loading…' : 'Load more runs'}
              </Button>
            </div>
          )}
        </CardContent>
      </Card>
    </>
  );
}

function RunDetails({ run }: { run: Run }) {
  return (
    <div className="space-y-2 text-xs">
      {run.external_key && (
        <p className="text-muted-foreground">
          External key: <span className="font-mono text-foreground">{run.external_key}</span>
        </p>
      )}
      <div>
        <p className="mb-1 font-medium text-muted-foreground">Details</p>
        <pre className="max-h-64 overflow-auto rounded-[8px] border border-border bg-background p-2.5 font-mono text-[11px] whitespace-pre-wrap break-words">
          {JSON.stringify(run.details, null, 2)}
        </pre>
      </div>
    </div>
  );
}
