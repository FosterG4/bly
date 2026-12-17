'use client';

import * as React from 'react';
import { useQuery } from '@tanstack/react-query';
import { ChevronDown, ChevronRight, Search } from 'lucide-react';
import { api } from '@/lib/api';
import type { AuditEntry } from '@/lib/types';
import { fmtDate } from '@/lib/utils';
import { PageHeader } from '@/components/page-header';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Input, Label, Select } from '@/components/ui/input';
import { EmptyState, ErrorState, LoadingBlock } from '@/components/ui/feedback';

function detailText(detail: AuditEntry['detail']): string {
  try {
    return JSON.stringify(detail ?? {}, null, 2);
  } catch {
    return String(detail);
  }
}

export default function AuditPage() {
  const audit = useQuery({ queryKey: ['audit', 200], queryFn: () => api.audit(200) });
  const [search, setSearch] = React.useState('');
  const [actionFilter, setActionFilter] = React.useState('');
  const [actorFilter, setActorFilter] = React.useState('');
  const [expanded, setExpanded] = React.useState<number | null>(null);

  const entries = React.useMemo(() => audit.data?.entries ?? [], [audit.data]);

  const actions = React.useMemo(
    () => Array.from(new Set(entries.map((e) => e.action).filter(Boolean))).sort(),
    [entries],
  );
  const actors = React.useMemo(
    () => Array.from(new Set(entries.map((e) => e.actor).filter(Boolean))).sort(),
    [entries],
  );

  const filtered = React.useMemo(() => {
    const q = search.trim().toLowerCase();
    return entries.filter((e) => {
      if (actionFilter && e.action !== actionFilter) return false;
      if (actorFilter && e.actor !== actorFilter) return false;
      if (!q) return true;
      return (
        e.actor.toLowerCase().includes(q) ||
        e.action.toLowerCase().includes(q) ||
        e.entity_type.toLowerCase().includes(q) ||
        (e.entity_id ?? '').toLowerCase().includes(q)
      );
    });
  }, [entries, search, actionFilter, actorFilter]);

  const hasFilters = Boolean(search.trim() || actionFilter || actorFilter);

  return (
    <>
      <PageHeader title="Audit" description="Append-only log of security-relevant actions (latest 200 entries)" />

      <Card className="mb-4">
        <CardContent className="flex flex-wrap items-end gap-3 p-4">
          <div className="min-w-[200px] flex-1">
            <Label htmlFor="audit-search">Search</Label>
            <div className="relative">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
              <Input
                id="audit-search"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="actor, action, entity type or id"
                className="pl-8"
              />
            </div>
          </div>
          <div className="min-w-[160px]">
            <Label htmlFor="audit-action">Action</Label>
            <Select id="audit-action" value={actionFilter} onChange={(e) => setActionFilter(e.target.value)}>
              <option value="">All actions</option>
              {actions.map((a) => (
                <option key={a} value={a}>
                  {a}
                </option>
              ))}
            </Select>
          </div>
          <div className="min-w-[160px]">
            <Label htmlFor="audit-actor">Actor</Label>
            <Select id="audit-actor" value={actorFilter} onChange={(e) => setActorFilter(e.target.value)}>
              <option value="">All actors</option>
              {actors.map((a) => (
                <option key={a} value={a}>
                  {a}
                </option>
              ))}
            </Select>
          </div>
          {hasFilters && (
            <Button
              variant="outline"
              size="sm"
              onClick={() => {
                setSearch('');
                setActionFilter('');
                setActorFilter('');
              }}
            >
              Clear filters
            </Button>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardContent className="p-0">
          {audit.isLoading ? (
            <LoadingBlock label="Loading audit entries" />
          ) : audit.isError ? (
            <div className="p-4">
              <ErrorState
                message={audit.error instanceof Error ? audit.error.message : 'Failed to load audit entries'}
                onRetry={() => void audit.refetch()}
              />
            </div>
          ) : entries.length === 0 ? (
            <EmptyState title="No audit entries yet" description="Actions such as logins, template edits and command confirmations are recorded here." />
          ) : filtered.length === 0 ? (
            <EmptyState title="No entries match the filters" description="Clear filters or search for a different term." />
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-sm">
                <thead>
                  <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                    <th className="w-8 px-3 py-2.5" aria-label="Expand" />
                    <th className="px-2 py-2.5 font-medium">ID</th>
                    <th className="px-2 py-2.5 font-medium">At</th>
                    <th className="px-2 py-2.5 font-medium">Actor</th>
                    <th className="px-2 py-2.5 font-medium">Action</th>
                    <th className="px-2 py-2.5 font-medium">Entity type</th>
                    <th className="px-2 py-2.5 font-medium">Entity ID</th>
                    <th className="px-4 py-2.5 font-medium">Detail</th>
                  </tr>
                </thead>
                <tbody>
                  {filtered.map((e) => {
                    const isOpen = expanded === e.id;
                    const text = detailText(e.detail);
                    const compact = text.replace(/\s+/g, ' ');
                    return (
                      <React.Fragment key={e.id}>
                        <tr className="border-b border-border last:border-0 hover:bg-surface-muted/50">
                          <td className="px-3 py-2.5 align-top">
                            <button
                              type="button"
                              aria-expanded={isOpen}
                              aria-label={isOpen ? `Collapse detail for entry ${e.id}` : `Expand detail for entry ${e.id}`}
                              onClick={() => setExpanded(isOpen ? null : e.id)}
                              className="rounded p-0.5 text-muted-foreground hover:bg-surface-muted hover:text-foreground"
                            >
                              {isOpen ? <ChevronDown className="h-4 w-4" aria-hidden /> : <ChevronRight className="h-4 w-4" aria-hidden />}
                            </button>
                          </td>
                          <td className="px-2 py-2.5 align-top tabular text-muted-foreground">{e.id}</td>
                          <td className="px-2 py-2.5 align-top tabular whitespace-nowrap">{fmtDate(e.at)}</td>
                          <td className="px-2 py-2.5 align-top">{e.actor || '—'}</td>
                          <td className="px-2 py-2.5 align-top font-medium">{e.action}</td>
                          <td className="px-2 py-2.5 align-top text-muted-foreground">{e.entity_type || '—'}</td>
                          <td className="px-2 py-2.5 align-top font-mono text-[11px] text-muted-foreground">
                            {e.entity_id ? (
                              <span className="break-all">{e.entity_id}</span>
                            ) : (
                              '—'
                            )}
                          </td>
                          <td className="max-w-[280px] px-4 py-2.5 align-top">
                            <span className="block truncate font-mono text-[11px] text-muted-foreground" title={compact}>
                              {compact === '{}' ? '—' : compact}
                            </span>
                          </td>
                        </tr>
                        {isOpen && (
                          <tr className="border-b border-border bg-surface-muted/40 last:border-0">
                            <td colSpan={8} className="px-4 py-3">
                              <p className="mb-1 text-[10px] uppercase tracking-wide text-muted-foreground">Detail</p>
                              {text === '{}' ? (
                                <p className="text-xs text-muted-foreground">No additional detail recorded.</p>
                              ) : (
                                <pre className="max-h-64 overflow-auto rounded-[8px] border border-border bg-background p-3 font-mono text-[11px] whitespace-pre-wrap break-all">
                                  {text}
                                </pre>
                              )}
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
        </CardContent>
      </Card>

      {!audit.isLoading && !audit.isError && entries.length > 0 && (
        <p className="mt-3 text-xs text-muted-foreground" aria-live="polite">
          Showing {filtered.length} of {entries.length} entries.
        </p>
      )}
    </>
  );
}
