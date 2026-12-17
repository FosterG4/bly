import { z } from 'zod';
import type { JobSpec } from './types';

export const SCHEDULES = ['daily', 'weekly', 'monthly', 'hourly', 'custom'] as const;
export const METHODS = ['compressed', 'incremental'] as const;
export const TYPES = ['full', 'home', 'data', 'mail', 'directory', 'custom'] as const;

export const templateFormSchema = z.object({
  name: z.string().trim().min(1, 'Name is required').max(120),
  description: z.string().max(500).optional().default(''),
  client_id: z.string().optional().default(''),
  job_name: z.string().max(120).optional().default(''),
  backup_method: z.enum(METHODS),
  backup_type: z.enum(TYPES),
  backup_server: z.string().max(40).optional().default(''),
  backup_path: z.string().max(300).optional().default(''),
  schedule: z.enum(SCHEDULES),
  minute: z.string().regex(/^(\*|[0-5]?\d(\/\d+)?)$/, 'Minute 0-59, *, or step').optional().default('0'),
  hour: z.string().regex(/^(\*|[01]?\d|2[0-3])(\/\d+)?$/, 'Hour 0-23, *, or step').optional().default('0'),
  day: z.string().regex(/^(\*|[1-9]|[12]\d|3[01])(\/\d+)?$/, 'Day 1-31, *, or step').optional().default('*'),
  month: z.string().regex(/^(\*|[1-9]|1[0-2])(\/\d+)?$/, 'Month 1-12, *, or step').optional().default('*'),
  weekday: z.string().regex(/^(\*|[0-6])$/, 'Weekday 0-6 or *').optional().default('0'),
  cron: z.string().optional().default(''),
  users: z.string().max(500).optional().default(''),
  exclude_paths: z.string().max(1000).optional().default(''),
  max_retries: z.coerce.number().int().min(0).max(100).optional(),
});

export type TemplateFormValues = z.infer<typeof templateFormSchema>;

export const emptyTemplateForm: TemplateFormValues = {
  name: '',
  description: '',
  client_id: '',
  job_name: '',
  backup_method: 'compressed',
  backup_type: 'full',
  backup_server: '',
  backup_path: '',
  schedule: 'daily',
  minute: '0',
  hour: '0',
  day: '*',
  month: '*',
  weekday: '0',
  cron: '',
  users: '',
  exclude_paths: '',
  max_retries: 3,
};

export function formFromTemplate(t: {
  name: string;
  description: string;
  client_id: string;
  spec: JobSpec;
}): TemplateFormValues {
  const s = t.spec ?? {};
  const cronFields = typeof s.cron === 'string' ? s.cron.trim().split(/\s+/) : [];
  const schedule = (SCHEDULES as readonly string[]).includes(String(s.schedule))
    ? (s.schedule as TemplateFormValues['schedule'])
    : 'daily';
  const ex = s.exclude_paths;
  return {
    name: t.name,
    description: t.description ?? '',
    client_id: t.client_id ?? '',
    job_name: String(s.job_name ?? ''),
    backup_method: (METHODS as readonly string[]).includes(String(s.backup_method))
      ? (s.backup_method as TemplateFormValues['backup_method'])
      : 'compressed',
    backup_type: (TYPES as readonly string[]).includes(String(s.backup_type))
      ? (s.backup_type as TemplateFormValues['backup_type'])
      : 'full',
    backup_server: String(s.backup_server ?? ''),
    backup_path: String(s.backup_path ?? ''),
    schedule,
    minute: String(s.minute ?? cronFields[0] ?? '0'),
    hour: String(s.hour ?? cronFields[1] ?? '0'),
    day: String(s.day ?? cronFields[2] ?? '*'),
    month: String(s.month ?? cronFields[3] ?? '*'),
    weekday: String(s.weekday ?? cronFields[4] ?? '0'),
    cron: schedule === 'custom' ? String(s.cron ?? '') : '',
    users: String(s.users ?? ''),
    exclude_paths: Array.isArray(ex) ? ex.join(', ') : String(ex ?? ''),
    max_retries: typeof s.max_retries === 'number' ? s.max_retries : 3,
  };
}

export function cronFromForm(v: TemplateFormValues): string {
  if (v.schedule === 'custom') return v.cron.trim().split(/\s+/).join(' ');
  if (v.schedule === 'hourly') return `${v.minute || '0'} * * * *`;
  if (v.schedule === 'weekly') return `${v.minute || '0'} ${v.hour || '0'} * * ${v.weekday || '0'}`;
  if (v.schedule === 'monthly') return `${v.minute || '0'} ${v.hour || '0'} ${v.day || '1'} * *`;
  return `${v.minute || '0'} ${v.hour || '0'} * * *`;
}

export function specFromForm(v: TemplateFormValues): JobSpec {
  const spec: JobSpec = {
    job_name: (v.job_name || v.name).trim(),
    backup_method: v.backup_method,
    backup_type: v.backup_type,
    schedule: v.schedule,
    enabled: true,
  };
  if (v.backup_server.trim()) spec.backup_server = v.backup_server.trim();
  if (v.backup_path.trim()) spec.backup_path = v.backup_path.trim();
  if (v.schedule === 'custom') {
    spec.cron = cronFromForm(v);
  } else {
    spec.minute = v.minute || undefined;
    if (v.schedule === 'daily' || v.schedule === 'weekly' || v.schedule === 'monthly') {
      spec.hour = v.hour || '0';
    }
    if (v.schedule === 'weekly') spec.weekday = v.weekday || '0';
    if (v.schedule === 'monthly') spec.day = v.day || '1';
  }
  if (v.users.trim()) spec.users = v.users.trim();
  const excludes = v.exclude_paths
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean);
  if (excludes.length) spec.exclude_paths = excludes;
  if (typeof v.max_retries === 'number') spec.max_retries = v.max_retries;
  return spec;
}

// Human-readable cron preview (no dependency).
export function describeCron(cron: string): string {
  const f = cron.trim().split(/\s+/);
  if (f.length !== 5) return 'Invalid cron (need 5 fields)';
  const [min, hr, dom, mon, dow] = f;
  const days = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];
  const isNum = (s: string) => /^\d+$/.test(s);
  const time =
    isNum(min) && isNum(hr)
      ? `${hr.padStart(2, '0')}:${min.padStart(2, '0')}`
      : isNum(min)
        ? `at minute ${min}`
        : `at ${min}`;
  if (hr === '*' && dom === '*' && mon === '*' && dow === '*') {
    return isNum(min) ? `Every hour at minute ${min.padStart(2, '0')}` : `Every hour (${min})`;
  }
  if (dom === '*' && mon === '*' && dow === '*') return `Daily at ${time}`;
  if (dom === '*' && mon === '*' && isNum(dow)) return `Every ${days[Number(dow) % 7] ?? `weekday ${dow}`} at ${time}`;
  if (isNum(dom) && mon === '*' && dow === '*') return `Monthly on day ${dom} at ${time}`;
  return `Cron ${cron}`;
}
