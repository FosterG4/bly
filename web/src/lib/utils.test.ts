import { describe, expect, it } from 'vitest';
import { csvCell, fmtAgo, fmtBytes, fmtPct, hasRole, toCsv } from './utils';

describe('fmt helpers', () => {
  it('formats bytes', () => {
    expect(fmtBytes(0)).toBe('0 B');
    expect(fmtBytes(1024)).toBe('1.0 KiB');
    expect(fmtBytes(1536)).toBe('1.5 KiB');
    expect(fmtBytes(undefined)).toBe('—');
  });
  it('formats percent', () => {
    expect(fmtPct(25, 100)).toBe('25.0%');
    expect(fmtPct(1, 0)).toBe('—');
  });
  it('formats relative time', () => {
    expect(fmtAgo(null)).toBe('never');
    expect(fmtAgo(new Date(Date.now() - 5 * 60_000).toISOString())).toMatch(/^5m ago$/);
  });
});

describe('CSV export', () => {
  it('neutralizes formula injection', () => {
    for (const prefix of ['=', '+', '-', '@']) {
      expect(csvCell(prefix + 'cmd()')).toBe("'" + prefix + 'cmd()');
    }
    expect(csvCell('\t=1')).toBe("'\t=1");
  });
  it('quotes commas, quotes and newlines', () => {
    expect(csvCell('a,b')).toBe('"a,b"');
    expect(csvCell('say "hi"')).toBe('"say ""hi"""');
    expect(csvCell('a\nb')).toBe('"a\nb"');
  });
  it('builds a header and rows', () => {
    const csv = toCsv(
      [{ name: '=evil', job: 'daily' }],
      [
        { key: 'name', label: 'Name' },
        { key: 'job', label: 'Job' },
      ],
    );
    expect(csv).toBe("Name,Job\r\n'=evil,daily");
  });
});

describe('roles', () => {
  it('orders roles', () => {
    expect(hasRole('admin', 'admin')).toBe(true);
    expect(hasRole('operator', 'admin')).toBe(false);
    expect(hasRole('operator', 'operator')).toBe(true);
    expect(hasRole('viewer', 'operator')).toBe(false);
    expect(hasRole(undefined, 'viewer')).toBe(false);
  });
});
