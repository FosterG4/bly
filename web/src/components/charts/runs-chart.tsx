'use client';

import { Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import type { RunDay } from '@/lib/types';

export function RunsChart({ series }: { series: RunDay[] }) {
  const data = series.map((d) => ({
    day: d.day.slice(5),
    success: d.success,
    failed: d.failed,
    running: d.running,
  }));
  return (
    <div className="h-[220px] w-full" role="img" aria-label="Backup results for the last 14 days">
      <ResponsiveContainer width="100%" height="100%">
        <BarChart data={data} margin={{ top: 8, right: 4, left: -22, bottom: 0 }} barCategoryGap="28%">
          <CartesianGrid vertical={false} stroke="var(--border)" strokeDasharray="2 4" />
          <XAxis
            dataKey="day"
            tick={{ fontSize: 10, fill: 'var(--text-muted)', fontFamily: 'var(--font-plex-mono), monospace' }}
            tickLine={false}
            axisLine={{ stroke: 'var(--border)' }}
            tickMargin={6}
          />
          <YAxis
            allowDecimals={false}
            width={44}
            tick={{ fontSize: 10, fill: 'var(--text-muted)', fontFamily: 'var(--font-plex-mono), monospace' }}
            tickLine={false}
            axisLine={false}
          />
          <Tooltip
            cursor={{ fill: 'var(--surface-muted)' }}
            contentStyle={{
              background: 'var(--surface)',
              border: '1px solid var(--border)',
              borderRadius: 6,
              fontSize: 12,
              color: 'var(--text)',
              boxShadow: '0 4px 12px rgba(15, 23, 40, 0.08)',
            }}
            labelStyle={{ fontFamily: 'var(--font-plex-mono), monospace', fontSize: 11, color: 'var(--text-muted)' }}
          />
          <Bar dataKey="success" name="Success" stackId="a" fill="var(--ok)" />
          <Bar dataKey="failed" name="Failed" stackId="a" fill="var(--danger)" />
          <Bar dataKey="running" name="Running" stackId="a" fill="var(--warning)" radius={[2, 2, 0, 0]} />
        </BarChart>
      </ResponsiveContainer>
    </div>
  );
}
