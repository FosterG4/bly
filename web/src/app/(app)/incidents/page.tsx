'use client';

import * as React from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { api, ApiError } from '@/lib/api';
import { fmtAgo, fmtDate, hasRole } from '@/lib/utils';
import { useAuth } from '@/components/auth-provider';
import { PageHeader } from '@/components/page-header';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Select } from '@/components/ui/input';
import { EmptyState, ErrorState, LoadingBlock } from '@/components/ui/feedback';

export default function IncidentsPage() {
  const { me } = useAuth();
  const qc = useQueryClient();
  const [state, setState] = React.useState('open');
  const isAdmin = hasRole(me?.user.role, 'admin');
  const q = useQuery({ queryKey: ['incidents', state], queryFn: () => api.incidents({ state }), refetchInterval: 10000 });
  const ack = useMutation({
    mutationFn: (id: string) => api.ackIncident(id),
    onSuccess: () => {
      toast.success('Incident acknowledged');
      void qc.invalidateQueries({ queryKey: ['incidents'] });
      void qc.invalidateQueries({ queryKey: ['alerts'] });
    },
    onError: (e) => toast.error(e instanceof ApiError ? e.message : 'Could not acknowledge'),
  });
  const list = q.data?.incidents ?? [];
  return (
    <>
      <PageHeader
        title="Incidents"
        description="Service and server problems from monitoring: one incident per problem, kept as history after it resolves"
        actions={
          <div className="min-w-[160px]">
            <Select aria-label="Incident state" value={state} onChange={(e) => setState(e.target.value)}>
              <option value="open">Open</option>
              <option value="resolved">Resolved</option>
              <option value="all">All</option>
            </Select>
          </div>
        }
      />
      <Card>
        <CardContent className="p-0">
          {q.isLoading ? (
            <LoadingBlock />
          ) : q.isError ? (
            <div className="p-4"><ErrorState message={q.error instanceof Error ? q.error.message : 'Failed to load incidents'} onRetry={() => void q.refetch()} /></div>
          ) : list.length === 0 ? (
            <EmptyState title={state === 'open' ? 'No open incidents' : 'No incidents in this view'} description="Stopping a watched service opens an incident after 2 failed checks; starting it resolves the incident after 2 good checks." />
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-sm">
                <thead>
                  <tr className="border-b border-border text-left text-[11px] uppercase tracking-wide text-muted-foreground">
                    <th className="px-4 py-2 font-medium">Server</th>
                    <th className="px-3 py-2 font-medium">Problem</th>
                    <th className="px-3 py-2 font-medium">Severity</th>
                    <th className="px-3 py-2 font-medium">State</th>
                    <th className="px-3 py-2 font-medium">Reason</th>
                    <th className="px-3 py-2 font-medium">Started</th>
                    <th className="px-3 py-2 font-medium">Duration</th>
                    <th className="px-3 py-2 font-medium">Notes</th>
                    <th className="px-3 py-2 font-medium">Actions</th>
                  </tr>
                </thead>
                <tbody>
                  {list.map((i) => (
                    <tr key={i.id} className="border-b border-border last:border-0">
                      <td className="px-4 py-2 font-medium">{i.server || i.server_id.slice(0, 8)}</td>
                      <td className="px-3 py-2 font-mono text-[12px]">{i.kind}{i.service ? `:${i.service}` : ''}</td>
                      <td className="px-3 py-2"><Badge tone={i.severity === 'error' ? 'bad' : 'warn'}>{i.severity}</Badge></td>
                      <td className="px-3 py-2"><Badge tone={i.state === 'resolved' ? 'ok' : i.state === 'acknowledged' ? 'warn' : 'bad'}>{i.state}</Badge></td>
                      <td className="px-3 py-2 text-[12px]">{i.reason}</td>
                      <td className="px-3 py-2 whitespace-nowrap text-[12px]" title={fmtDate(i.started_at)}>{fmtAgo(i.started_at)}</td>
                      <td className="px-3 py-2 tabular text-[12px]">{i.duration_sec !== undefined ? `${i.duration_sec}s` : '—'}</td>
                      <td className="px-3 py-2 max-w-[180px] truncate text-[12px] text-muted-foreground" title={i.notes || ''}>{i.notes || '—'}</td>
                      <td className="px-3 py-2">
                        {isAdmin && !i.ended_at && i.state === 'open' ? (
                          <Button size="sm" variant="outline" disabled={ack.isPending} onClick={() => ack.mutate(i.id)}>Acknowledge</Button>
                        ) : i.acknowledged_by ? (
                          <span className="text-[11px] text-muted-foreground">by {i.acknowledged_by}</span>
                        ) : (
                          <span className="text-[11px] text-muted-foreground">—</span>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </CardContent>
      </Card>
    </>
  );
}
